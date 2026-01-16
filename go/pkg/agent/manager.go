package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"

	pb "github.com/HarryxDD/agentic-auction/pkg/proto/agent"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Manager handles the Python agent process
type Manager struct {
	agentType    string
	pythonPath   string
	grpcPort     int
	logger       *zap.Logger
	backend      string // python | gemini
	geminiClient *GeminiClient

	// Python process
	cmd    *exec.Cmd
	client pb.AgentServiceClient
	conn   *grpc.ClientConn
}

// BidContext contains information for agent to make decision
type BidContext struct {
	NodeID        string
	Resources     ResourceState
	Tasks         []Task
	MarketHistory []float64
	RoundNumber   int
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

// BidDecision is the agent's decision
type BidDecision struct {
	Value     float64
	Quantity  float64
	BidType   string
	Reasoning string
	ShouldBid bool
}

func NewManager(agentType, pythonPath string, grpcPort int, backend string, logger *zap.Logger) (*Manager, error) {
	m := &Manager{
		agentType:  agentType,
		pythonPath: pythonPath,
		grpcPort:   grpcPort,
		backend:    backend,
		logger:     logger,
	}

	// Default backend to python if empty
	if m.backend == "" {
		m.backend = "python"
	}

	// Initialize Gemini client eagerly if selected
	if m.backend == "gemini" {
		client, err := NewGeminiClientFromEnv()
		if err != nil {
			return nil, err
		}
		m.geminiClient = client
	}

	return m, nil
}

// Start spawns the Python agent process
func (m *Manager) Start(ctx context.Context) error {
	if m.backend == "gemini" {
		// No subprocess needed; Gemini client is used directly from Go.
		m.logger.Info("Using Gemini backend for bidding")
		return nil
	}

	// Start Python agent as subprocess
	m.cmd = exec.CommandContext(
		ctx,
		"python3",
		m.pythonPath,
		"--type", m.agentType,
		"--port", fmt.Sprintf("%d", m.grpcPort),
	)

	// Capture output for debugging: pipe Python stdout/stderr to this process
	m.cmd.Stdout = os.Stdout
	m.cmd.Stderr = os.Stderr

	if err := m.cmd.Start(); err != nil {
		return fmt.Errorf("failed to start Python agent: %w", err)
	}

	m.logger.Info("Python agent process started",
		zap.String("type", m.agentType),
		zap.Int("pid", m.cmd.Process.Pid))

	// Wait for agent to be ready
	time.Sleep(2 * time.Second)

	// Coonect to agent via gRPC
	if err := m.connect(); err != nil {
		m.cmd.Process.Kill()
		return fmt.Errorf("failede to connect to agent: %w", err)
	}

	return nil
}

// connect establishes gRPC connection to Python agent
func (m *Manager) connect() error {
	// Use 127.0.0.1 explicitly for IPv4 instead of localhost which may resolve to IPv6
	addr := fmt.Sprintf("127.0.0.1:%d", m.grpcPort)

	var err error
	m.conn, err = grpc.Dial(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return fmt.Errorf("failed to dial: %w", err)
	}

	m.client = pb.NewAgentServiceClient(m.conn)

	m.logger.Info("Connected to Python agent", zap.String("addr", addr))
	return nil
}

// GenerateBid calls the Python agent to generate a bid
func (m *Manager) GenerateBid(ctx context.Context, bidCtx BidContext) (*BidDecision, error) {
	// If using Gemini, bypass Python and call Gemini API.
	if m.backend == "gemini" {
		if m.geminiClient == nil {
			return nil, fmt.Errorf("gemini backend selected but client is not initialized")
		}
		return m.geminiClient.GenerateBidDecision(ctx, bidCtx)
	}

	// Default: talk to Python agent over gRPC.
	// Conver to protobuf
	pbCtx := &pb.BidContext{
		NodeId:      bidCtx.NodeID,
		RoundNumber: int32(bidCtx.RoundNumber),
		Resources: &pb.ResourceState{
			CpuAvailable: bidCtx.Resources.CPUAvailable,
			GpuAvailable: bidCtx.Resources.GPUAvailable,
			BatteryLevel: bidCtx.Resources.BatteryLevel,
			EnergyCost:   bidCtx.Resources.EnergyCost,
			TokenBalance: bidCtx.Resources.TokenBalance,
		},
		MarketHistory: bidCtx.MarketHistory,
	}

	// Add tasks
	for _, task := range bidCtx.Tasks {
		pbCtx.Tasks = append(pbCtx.Tasks, &pb.Task{
			TaskId:    task.TaskID,
			GpuNeeded: task.GPUNeeded,
			Deadline:  task.Deadline,
			Priority:  task.Priority,
			MaxBudget: task.MaxBudget,
		})
	}

	// Call Python agent
	m.logger.Debug("Requesting bid from Python agent", zap.String("type", m.agentType))

	resp, err := m.client.GenerateBid(ctx, pbCtx)
	if err != nil {
		return nil, fmt.Errorf("agent RPC failed: %w", err)
	}

	// Print agent's reasoning
	if resp.Reasoning != "" {
		fmt.Printf("\n[%s] AGENT REASONING:\n", bidCtx.NodeID)
		fmt.Println(resp.Reasoning)
		if resp.ShouldBid {
			fmt.Printf("DECISION: %s @ $%.2f/GPU-sec\n\n",
				resp.BidType, resp.Value)
		} else {
			fmt.Println("DECISION: Not bidding this round\n")
		}
	}

	return &BidDecision{
		Value:     resp.Value,
		Quantity:  resp.Quantity,
		BidType:   resp.BidType,
		Reasoning: resp.Reasoning,
		ShouldBid: resp.ShouldBid,
	}, nil
}

// UpdateWithResult informs the agent of auction outcome
func (m *Manager) UpdateWithResult(ctx context.Context, outcome AuctionOutcome) error {
	if m.backend == "gemini" {
		// No-op for now; learning could be added later.
		return nil
	}

	pbOutcome := &pb.AuctionOutcome{
		ClearingPrice: outcome.ClearingPrice,
		WonAuction:    outcome.WonAuction,
		Surplus:       outcome.Surplus,
		MatchedWith:   outcome.MatchedWith,
	}

	_, err := m.client.UpdateWithResult(ctx, pbOutcome)
	return err
}

type AuctionOutcome struct {
	ClearingPrice float64
	WonAuction    bool
	Surplus       float64
	MatchedWith   string
}

// Stop shots down the Python agent
func (m *Manager) Stop() error {
	if m.conn != nil {
		m.conn.Close()
	}

	if m.cmd != nil && m.cmd.Process != nil {
		m.logger.Info("Stopping Python agent", zap.Int("pid", m.cmd.Process.Pid))
		if err := m.cmd.Process.Kill(); err != nil {
			return err
		}
		m.cmd.Wait()
	}

	return nil
}
