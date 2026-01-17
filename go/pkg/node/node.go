package node

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/HarryxDD/agentic-auction/pkg/agent"
	"github.com/HarryxDD/agentic-auction/pkg/auction"
	"github.com/HarryxDD/agentic-auction/pkg/network"
	pb "github.com/HarryxDD/agentic-auction/pkg/proto/node"
	"github.com/HarryxDD/agentic-auction/pkg/raft"
	"github.com/HarryxDD/agentic-auction/pkg/web"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Configuration Types
type NodeConfig struct {
	NodeID           string
	Host             string
	Port             int
	WebPort          int
	RaftDataDir      string
	RaftBindAddr     string
	RaftPeers        []string
	AgentType        string
	PythonPath       string
	AgentPort        int
	AgentBackend     string
	AuctionMode      string
	AuctionInterval  time.Duration
	InitialResources ResourceState
	InitialTasks     []Task
}

type ResourceState struct {
	CPUAvailable float64
	GPUAvailable float64
	BatteryLevel float64
	EnergyCost   float64
	TokenBalance float64
}

type Task struct {
	TaskID    string
	GPUNeeded float64
	Deadline  float64
	Priority  string
	MaxBudget float64
}

// Node Structure
type Node struct {
	config *NodeConfig
	logger *zap.Logger

	// Components
	raftNode      *raft.RaftNode
	auctionEngine *auction.Engine
	agentManager  *agent.Manager
	networkServer *network.Server
	dashboard     *web.Dashboard

	// State
	resources ResourceState
	tasks     []Task
	mu        sync.RWMutex

	// Auction state
	marketHistory     []float64
	currentRound      int
	manualTrigger     chan struct{}
	roundDone         chan struct{}
	followerRoundReady chan struct{} // Signals follower can proceed to next round

	// Bid collection (for leader)
	currentBids []*auction.Bid
	bidsMu      sync.Mutex

	// Peer connections
	peerClients map[string]pb.NodeServiceClient
	peersMu     sync.Mutex
}

// Constructor
func NewNode(config *NodeConfig, logger *zap.Logger) (*Node, error) {
	n := &Node{
		config:        config,
		logger:        logger,
		resources:          config.InitialResources,
		tasks:              config.InitialTasks,
		marketHistory:      []float64{},
		currentRound:       0,
		manualTrigger:      make(chan struct{}, 1),
		roundDone:          make(chan struct{}, 1),
		followerRoundReady: make(chan struct{}, 1),
		peerClients:        make(map[string]pb.NodeServiceClient),
	}

	var err error

	// Initialize Raft consensus
	n.raftNode, err = raft.NewRaftNode(
		config.NodeID,
		config.RaftDataDir,
		config.RaftBindAddr,
		config.RaftPeers,
		logger,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create raft node: %w", err)
	}

	// Initialize network server (implements BidHandler interface)
	n.networkServer, err = network.NewServer(config.Host, config.Port, n, logger)
	if err != nil {
		return nil, fmt.Errorf("failed to create network server: %w", err)
	}

	// Initialize agent manager
	n.agentManager, err = agent.NewManager(
		config.AgentType,
		config.PythonPath,
		config.AgentPort,
		config.AgentBackend,
		logger,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create agent manager: %w", err)
	}

	// Initialize auction engine
	n.auctionEngine = auction.NewEngine(logger)

	// Initialize web dashboard
	n.dashboard = web.NewDashboard(logger, config.WebPort, config.NodeID, config.AgentType)
	n.dashboard.SetStartRoundCallback(func() {
		select {
		case n.manualTrigger <- struct{}{}:
		default:
		}
	})

	return n, nil
}

// Lifecycle Methods
func (n *Node) Start(ctx context.Context) error {
	// Start network server
	if err := n.networkServer.Start(); err != nil {
		return fmt.Errorf("failed to start network server: %w", err)
	}

	// Start Python agent
	if err := n.agentManager.Start(ctx); err != nil {
		return fmt.Errorf("failed to start agent: %w", err)
	}

	// Wait for Raft to elect leader
	n.logger.Info("Waiting for leader election...")
	time.Sleep(3 * time.Second)

	if err := n.raftNode.WaitForLeader(10 * time.Second); err != nil {
		n.logger.Warn("No leader elected yet", zap.Error(err))
	} else {
		n.logger.Info("Leader election complete",
			zap.String("leader", n.raftNode.GetLeader()),
			zap.String("my_state", n.raftNode.GetState()))
	}

	// Initialize peer connections
	n.initializePeerConnections()

	// Start web dashboard
	go func() {
		if err := n.dashboard.Start(); err != nil {
			n.logger.Error("Dashboard server failed", zap.Error(err))
		}
	}()

	// Start auction loop
	go n.auctionLoop(ctx)

	// Start manual trigger listener if in manual mode
	if n.config.AuctionMode == "manual" {
		go n.manualTriggerListener()
	}

	return nil
}

func (n *Node) Stop() error {
	n.logger.Info("Stopping node...")

	if err := n.agentManager.Stop(); err != nil {
		n.logger.Error("Error stopping agent", zap.Error(err))
	}

	if err := n.networkServer.Stop(); err != nil {
		n.logger.Error("Error stopping network", zap.Error(err))
	}

	if err := n.raftNode.Shutdown(); err != nil {
		n.logger.Error("Error stopping raft", zap.Error(err))
	}

	return nil
}

// Dashboard helper methods
func (n *Node) updateDashboardState() {
	n.mu.RLock()
	defer n.mu.RUnlock()

	n.dashboard.UpdateState(func(state *web.NodeState) {
		state.IsLeader = n.IsLeader()
		state.CurrentRound = n.currentRound
		state.Resources = map[string]interface{}{
			"tokens":       n.resources.TokenBalance,
			"gpu_available": n.resources.GPUAvailable,
			"battery":      n.resources.BatteryLevel,
			"energy_cost":  n.resources.EnergyCost,
		}
		state.MarketHistory = append([]float64{}, n.marketHistory...)
		state.ConnectedPeers = len(n.peerClients)
	})
}

// Auction Loop
func (n *Node) auctionLoop(ctx context.Context) {
	n.logger.Info("Auction loop started", zap.String("mode", n.config.AuctionMode))

	for {
		select {
		case <-ctx.Done():
			return
		default:
			// Wait for external trigger before starting next round
			// - Leader: waits for manual/timer trigger
			// - Follower: waits for previous auction result to arrive
			if !n.IsLeader() && n.currentRound > 0 {
				// Follower must wait for result from previous round before starting new one
				<-n.followerRoundReady
			}
			n.waitForNextRound(ctx)
			n.currentRound++
			n.runAuctionRound(ctx)

			// Mark round as done; non-blocking in case no listener is waiting
			select {
			case n.roundDone <- struct{}{}:
			default:
			}
		}
	}
}

func (n *Node) waitForNextRound(ctx context.Context) {
	// Only the leader controls round advancement timing
	if !n.IsLeader() {
		// Followers don't wait here - they wait for the leader's auction result
		// which signals that the round is complete and the next one can begin
		return
	}

	// Leader controls timing
	switch n.config.AuctionMode {
	case "manual":
		if n.currentRound == 0 {
			fmt.Printf("\n[LEADER] Press ENTER to start first round...\n")
		} else {
			fmt.Printf("\n[LEADER Round %d Complete] Press ENTER to start next round...\n", n.currentRound)
		}
		<-n.manualTrigger // Block until user presses ENTER

	case "time_based":
		time.Sleep(n.config.AuctionInterval)

	default:
		time.Sleep(10 * time.Second)
	}
}

func (n *Node) manualTriggerListener() {
	for {
		var input string
		fmt.Scanln(&input)
		select {
		case n.manualTrigger <- struct{}{}:
		default:
		}
	}
}

// Auction Round Execution
func (n *Node) runAuctionRound(ctx context.Context) {
	n.logger.Info("STARTING AUCTION ROUND",
		zap.Int("round", n.currentRound),
		zap.String("role", n.raftNode.GetState()))

	// Phase 1: Generate own bid from agent
	bid, err := n.generateBid(ctx)
	if err != nil {
		n.logger.Error("failed to generate bid", zap.Error(err))
		fmt.Printf("\n!!! BID GENERATION FAILED FOR %s !!!\nError: %v\n\n", n.config.NodeID, err)
		// Continue without a bid - this is now visible to the user
	} else if bid != nil {
		n.logger.Info("Generated bid successfully",
			zap.String("type", bid.BidType),
			zap.Float64("value", bid.Value),
			zap.Float64("quantity", bid.Quantity))
		fmt.Printf("[%s] Generated %s bid: $%.2f for %.2f GPU-sec\n",
			n.config.NodeID, bid.BidType, bid.Value, bid.Quantity)
	}

	// Add own bid to collection
	if bid != nil {
		n.bidsMu.Lock()
		n.currentBids = append(n.currentBids, bid)
		n.bidsMu.Unlock()

		// Update dashboard with bid
		n.dashboard.UpdateState(func(state *web.NodeState) {
			state.LastBid = bid
		})
	}

	// Phase 2: Leader or Follower behavior
	if n.IsLeader() {
		n.runAuctionAsLeader(ctx)
	} else {
		if bid != nil {
			n.submitBidToLeader(ctx, bid)
		}
	}
}

// Bid Generation
func (n *Node) generateBid(ctx context.Context) (*auction.Bid, error) {
	n.mu.RLock()
	defer n.mu.RUnlock()

	// Convert node types to agent types
	agentResources := agent.ResourceState{
		CPUAvailable: n.resources.CPUAvailable,
		GPUAvailable: n.resources.GPUAvailable,
		BatteryLevel: n.resources.BatteryLevel,
		EnergyCost:   n.resources.EnergyCost,
		TokenBalance: n.resources.TokenBalance,
	}

	agentTasks := make([]agent.Task, len(n.tasks))
	for i, t := range n.tasks {
		agentTasks[i] = agent.Task{
			TaskID:    t.TaskID,
			GPUNeeded: t.GPUNeeded,
			Deadline:  t.Deadline,
			Priority:  t.Priority,
			MaxBudget: t.MaxBudget,
		}
	}

	// Prepare context for Python agent
	bidCtx := agent.BidContext{
		NodeID:        n.config.NodeID,
		Resources:     agentResources,
		Tasks:         agentTasks,
		MarketHistory: n.marketHistory,
		RoundNumber:   n.currentRound,
	}

	// Call Python agent via gRPC
	decision, err := n.agentManager.GenerateBid(ctx, bidCtx)
	if err != nil {
		return nil, fmt.Errorf("agent failed to generate bid: %w", err)
	}

	if !decision.ShouldBid {
		n.logger.Info("Agent decided not to bid this round")
		return nil, nil
	}

	return &auction.Bid{
		NodeID:    n.config.NodeID,
		Value:     decision.Value,
		Quantity:  decision.Quantity,
		BidType:   decision.BidType,
		Reasoning: decision.Reasoning,
		Timestamp: time.Now(),
	}, nil
}

// Leader-Specific Methods
func (n *Node) runAuctionAsLeader(ctx context.Context) {
	n.logger.Info("Running auction as LEADER")

	// Wait for followers to submit their bids
	time.Sleep(3 * time.Second)

	// Collect all bids
	n.bidsMu.Lock()
	allBids := make([]*auction.Bid, len(n.currentBids))
	copy(allBids, n.currentBids)
	n.bidsMu.Unlock()

	n.logger.Info("Collected all bids", zap.Int("total", len(allBids)))

	// Run McAfee auction algorithm
	result, err := n.auctionEngine.RunAuction(allBids)
	if err != nil {
		n.logger.Error("Auction execution failed", zap.Error(err))
		return
	}

	// Print result to terminal
	n.auctionEngine.PrintResult(result)

	// Update own market history
	n.mu.Lock()
	n.marketHistory = append(n.marketHistory, result.ClearingPrice)
	if len(n.marketHistory) > 20 {
		n.marketHistory = n.marketHistory[1:]
	}
	n.mu.Unlock()

	// Update dashboard with auction results
	buyerBids, sellerBids := 0, 0
	totalVolume := 0.0
	for _, bid := range allBids {
		if bid.BidType == "buy" {
			buyerBids++
		} else {
			sellerBids++
		}
	}
	for _, match := range result.Matches {
		totalVolume += match.Quantity
	}

	n.dashboard.UpdateState(func(state *web.NodeState) {
		state.LastAuction = &web.AuctionSummary{
			RoundNumber:   result.RoundNumber,
			TotalBids:     len(allBids),
			BuyerBids:     buyerBids,
			SellerBids:    sellerBids,
			ClearingPrice: result.ClearingPrice,
			TradesCount:   len(result.Matches),
			TotalVolume:   totalVolume,
			Timestamp:     time.Now().Unix(),
		}
	})

	// Update general state
	n.updateDashboardState()

	// Broadcast results to all followers
	n.broadcastResult(ctx, result)

	// Update own agent with result
	n.updateAgentWithResult(ctx, result)

	// Update own resources based on result
	n.updateResourcesAfterAuction(result)

	// Clear bids after auction completes
	n.bidsMu.Lock()
	n.currentBids = []*auction.Bid{}
	n.bidsMu.Unlock()
}

func (n *Node) broadcastResult(ctx context.Context, result *auction.AuctionResult) {
	n.logger.Info("Broadcasting results to followers")

	// Convert to protobuf
	pbResult := &pb.AuctionResultRequest{
		RoundNumber:   int32(result.RoundNumber),
		ClearingPrice: result.ClearingPrice,
		TotalWelfare:  result.TotalWelfare,
		Timestamp:     time.Now().Unix(),
	}

	for _, match := range result.Matches {
		pbResult.Matches = append(pbResult.Matches, &pb.Match{
			BuyerId:       match.BuyerID,
			SellerId:      match.SellerID,
			Quantity:      match.Quantity,
			Price:         match.Price,
			BuyerSurplus:  match.BuyerSurplus,
			SellerSurplus: match.SellerSurplus,
		})
	}

	// Send to all peers
	n.peersMu.Lock()
	defer n.peersMu.Unlock()

	for peerAddr, client := range n.peerClients {
		go func(addr string, c pb.NodeServiceClient) {
			_, err := c.BroadcastResult(ctx, pbResult)
			if err != nil {
				n.logger.Error("Failed to broadcast to peer",
					zap.String("peer", addr),
					zap.Error(err))
			}
		}(peerAddr, client)
	}
}

// Follower-Specific Methods
func (n *Node) submitBidToLeader(ctx context.Context, bid *auction.Bid) {
	leader := n.raftNode.GetLeader()
	if leader == "" {
		n.logger.Warn("No leader available to submit bid")
		return
	}

	n.logger.Info("Submitting bid to leader", zap.String("leader", leader))

	client := n.getPeerClient(leader)
	if client == nil {
		n.logger.Error("Failed to get leader client")
		return
	}

	pbBid := &pb.BidRequest{
		NodeId:    bid.NodeID,
		Value:     bid.Value,
		Quantity:  bid.Quantity,
		BidType:   bid.BidType,
		Reasoning: bid.Reasoning,
		Timestamp: time.Now().Unix(),
	}

	resp, err := client.SubmitBid(ctx, pbBid)
	if err != nil {
		n.logger.Error("Failed to submit bid to leader", zap.Error(err))
		return
	}

	if !resp.Accepted {
		n.logger.Warn("Leader rejected bid", zap.String("reason", resp.Message))
	} else {
		n.logger.Info("Bid accepted by leader")
	}
}

// Network Handler Interface Implementation
func (n *Node) HandleBid(req *pb.BidRequest) error {
	n.logger.Debug("Handling incoming bid",
		zap.String("from", req.NodeId),
		zap.Float64("value", req.Value))

	n.bidsMu.Lock()
	defer n.bidsMu.Unlock()

	bid := &auction.Bid{
		NodeID:    req.NodeId,
		Value:     req.Value,
		Quantity:  req.Quantity,
		BidType:   req.BidType,
		Reasoning: req.Reasoning,
		Timestamp: time.Unix(req.Timestamp, 0),
	}

	n.currentBids = append(n.currentBids, bid)
	return nil
}

func (n *Node) HandleResult(req *pb.AuctionResultRequest) error {
	n.logger.Info("Received auction result from leader",
		zap.Int32("round", req.RoundNumber),
		zap.Float64("price", req.ClearingPrice))

	// Update market history
	n.mu.Lock()
	n.marketHistory = append(n.marketHistory, req.ClearingPrice)
	if len(n.marketHistory) > 20 {
		n.marketHistory = n.marketHistory[1:]
	}
	n.mu.Unlock()

	// Convert to auction.AuctionResult
	result := &auction.AuctionResult{
		RoundNumber:   int(req.RoundNumber),
		ClearingPrice: req.ClearingPrice,
		TotalWelfare:  req.TotalWelfare,
		Timestamp:     time.Unix(req.Timestamp, 0),
	}

	for _, m := range req.Matches {
		result.Matches = append(result.Matches, auction.Match{
			BuyerID:       m.BuyerId,
			SellerID:      m.SellerId,
			Quantity:      m.Quantity,
			Price:         m.Price,
			BuyerSurplus:  m.BuyerSurplus,
			SellerSurplus: m.SellerSurplus,
		})
	}

	// Update agent
	n.updateAgentWithResult(context.Background(), result)

	// Update resources
	n.updateResourcesAfterAuction(result)

	// Signal that this follower is ready for the next round
	// This synchronizes round progression across the cluster
	select {
	case n.followerRoundReady <- struct{}{}:
		n.logger.Debug("Signaled follower ready for next round", zap.Int("round", int(req.RoundNumber)))
	default:
		// Channel already has a signal, no need to add another
	}

	return nil
}

func (n *Node) IsLeader() bool {
	return n.raftNode.IsLeader()
}

func (n *Node) GetLeaderAddress() string {
	return n.raftNode.GetLeader()
}

// Agent Update
func (n *Node) updateAgentWithResult(ctx context.Context, result *auction.AuctionResult) {
	// Check if we participated
	var wonAuction bool
	var surplus float64
	var matchedWith string

	for _, match := range result.Matches {
		if match.BuyerID == n.config.NodeID {
			wonAuction = true
			surplus = match.BuyerSurplus
			matchedWith = match.SellerID
			break
		} else if match.SellerID == n.config.NodeID {
			wonAuction = true
			surplus = match.SellerSurplus
			matchedWith = match.BuyerID
			break
		}
	}

	outcome := agent.AuctionOutcome{
		ClearingPrice: result.ClearingPrice,
		WonAuction:    wonAuction,
		Surplus:       surplus,
		MatchedWith:   matchedWith,
	}

	if err := n.agentManager.UpdateWithResult(ctx, outcome); err != nil {
		n.logger.Error("Failed to update agent", zap.Error(err))
	}
}

// Resource Management
func (n *Node) updateResourcesAfterAuction(result *auction.AuctionResult) {
	n.mu.Lock()
	defer n.mu.Unlock()

	for _, match := range result.Matches {
		if match.BuyerID == n.config.NodeID {
			// We bought GPU
			n.resources.GPUAvailable += match.Quantity
			n.resources.TokenBalance -= match.Price * match.Quantity

			n.logger.Info("Bought GPU",
				zap.Float64("quantity", match.Quantity),
				zap.Float64("cost", match.Price*match.Quantity),
				zap.Float64("new_balance", n.resources.TokenBalance))

			// Remove completed task
			if len(n.tasks) > 0 {
				n.tasks = n.tasks[1:]
			}

		} else if match.SellerID == n.config.NodeID {
			// We sold GPU
			n.resources.GPUAvailable -= match.Quantity
			n.resources.TokenBalance += match.Price * match.Quantity

			n.logger.Info("Sold GPU",
				zap.Float64("quantity", match.Quantity),
				zap.Float64("revenue", match.Price*match.Quantity),
				zap.Float64("new_balance", n.resources.TokenBalance))
		}
	}
}

// Peer Connection Management
func (n *Node) initializePeerConnections() {
	n.peersMu.Lock()
	defer n.peersMu.Unlock()

	for _, peerAddr := range n.config.RaftPeers {
		if peerAddr == n.config.RaftBindAddr {
			continue // Skip self
		}

		// Convert Raft address to gRPC address.
		// Assumes a fixed mapping pattern between Raft and gRPC ports, e.g.:
		//   Raft: 127.0.0.1:7001 -> gRPC: 127.0.0.1:50051
		//   Raft: 127.0.0.1:7002 -> gRPC: 127.0.0.1:50052
		host, portStr, err := net.SplitHostPort(peerAddr)
		if err != nil {
			n.logger.Warn("Failed to parse peer address",
				zap.String("peer", peerAddr),
				zap.Error(err))
			continue
		}

		port, err := strconv.Atoi(portStr)
		if err != nil {
			n.logger.Warn("Invalid peer port",
				zap.String("peer", peerAddr),
				zap.Error(err))
			continue
		}

		// Map Raft port range 7001.. to gRPC port range 50051..
		grpcPort := 50050 + (port - 7000)
		grpcAddr := fmt.Sprintf("%s:%d", host, grpcPort)

		conn, err := grpc.Dial(
			grpcAddr,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
		)
		if err != nil {
			n.logger.Warn("Failed to connect to peer",
				zap.String("peer", peerAddr),
				zap.String("grpc_addr", grpcAddr),
				zap.Error(err))
			continue
		}

		n.peerClients[peerAddr] = pb.NewNodeServiceClient(conn)
		n.logger.Info("Connected to peer", zap.String("peer", peerAddr))
	}
}

func (n *Node) getPeerClient(addr string) pb.NodeServiceClient {
	n.peersMu.Lock()
	defer n.peersMu.Unlock()
	return n.peerClients[addr]
}
