package network

import (
	"context"
	"fmt"
	"net"

	pb "github.com/HarryxDD/agentic-auction/pkg/proto/node"
	"go.uber.org/zap"
	"google.golang.org/grpc"
)

// BidHandler is the interface that node.Node implements
// This allows the network server to call back into the node
type BidHandler interface {
	HandleBid(bid *pb.BidRequest) error
	HandleResult(result *pb.AuctionResultRequest) error
	IsLeader() bool
	GetLeaderAddress() string
	GetNodeState() *pb.NodeStateResponse
	TriggerRoundFromDashboard() error
}

// Server handles incoming gRPC calls from other nodes
type Server struct {
	host    string
	port    int
	handler BidHandler
	logger  *zap.Logger

	grpcServer *grpc.Server

	// Required by gRPC - implements NodeServiceServer interface
	pb.UnimplementedNodeServiceServer
}

func NewServer(host string, port int, handler BidHandler, logger *zap.Logger) (*Server, error) {
	return &Server{
		host:    host,
		port:    port,
		handler: handler,
		logger:  logger,
	}, nil
}

// Start begins listening for gRPC connections
func (s *Server) Start() error {
	// Create TCP listener
	addr := fmt.Sprintf("%s:%d", s.host, s.port)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", addr, err)
	}

	// Create gRPC server
	s.grpcServer = grpc.NewServer()

	// Register this server as the handler for NodeService
	pb.RegisterNodeServiceServer(s.grpcServer, s)

	// Start serving in background
	go func() {
		s.logger.Info("gRPC server listening", zap.String("address", addr))
		if err := s.grpcServer.Serve(listener); err != nil {
			s.logger.Error("gRPC server error", zap.Error(err))
		}
	}()

	return nil
}

// Stop gracefully stops the server
func (s *Server) Stop() error {
	if s.grpcServer != nil {
		s.logger.Info("Stopping gRPC server")
		s.grpcServer.GracefulStop()
	}
	return nil
}

// gRPC SErvice Implementations
// SubmitBid is called by follower nodes to submit their bid to the leader
func (s *Server) SubmitBid(ctx context.Context, req *pb.BidRequest) (*pb.BidResponse, error) {
	s.logger.Debug("Received bid submission",
		zap.String("from_node", req.NodeId),
		zap.String("type", req.BidType),
		zap.Float64("value", req.Value))

	// Check if we're the leader
	if !s.handler.IsLeader() {
		return &pb.BidResponse{
			Accepted: false,
			Message:  "Not the leader",
			LeaderId: s.handler.GetLeaderAddress(),
		}, nil
	}

	// Pass bid to node handler
	if err := s.handler.HandleBid(req); err != nil {
		s.logger.Error("Failed to handle bid", zap.Error(err))
		return &pb.BidResponse{
			Accepted: false,
			Message:  err.Error(),
		}, nil
	}

	return &pb.BidResponse{
		Accepted: true,
		Message:  "Bid accepted",
		LeaderId: s.handler.GetLeaderAddress(),
	}, nil
}

// BroadcastResult is called by the leader to send results to all followers
func (s *Server) BroadcastResult(ctx context.Context, req *pb.AuctionResultRequest) (*pb.AuctionResultResponse, error) {
	s.logger.Info("Received auction result",
		zap.Int32("round", req.RoundNumber),
		zap.Float64("clearing_price", req.ClearingPrice),
		zap.Int("matches", len(req.Matches)))

	// Pass result to node handler
	if err := s.handler.HandleResult(req); err != nil {
		s.logger.Error("Failed to handle result", zap.Error(err))
		return &pb.AuctionResultResponse{
			Received: false,
		}, err
	}

	// Safely populate NodeId in response. If there are no matches, avoid indexing into
	// an empty slice which would cause a panic.
	var nodeID string
	if len(req.Matches) > 0 {
		nodeID = req.GetMatches()[0].GetBuyerId()
	}

	return &pb.AuctionResultResponse{
		Received: true,
		NodeId:   nodeID,
	}, nil
}

// Heartbeat is called by nodes to check if this node is alive
func (s *Server) Heartbeat(ctx context.Context, req *pb.HeartbeatRequest) (*pb.HeartbeatResponse, error) {
	s.logger.Debug("Heartbeat received", zap.String("from", req.NodeId))

	return &pb.HeartbeatResponse{
		NodeId:   req.NodeId,
		IsAlive:  true,
		IsLeader: s.handler.IsLeader(),
	}, nil
}

// GetLeader returns information about the current leader
func (s *Server) GetLeader(ctx context.Context, req *pb.LeaderRequest) (*pb.LeaderResponse, error) {
	leaderAddr := s.handler.GetLeaderAddress()

	return &pb.LeaderResponse{
		LeaderId:      leaderAddr,
		LeaderAddress: leaderAddr,
		HasLeader:     leaderAddr != "",
	}, nil
}

// GetNodeState returns the current state of this node
func (s *Server) GetNodeState(ctx context.Context, req *pb.NodeStateRequest) (*pb.NodeStateResponse, error) {
	return s.handler.GetNodeState(), nil
}

// TriggerRound triggers an auction round (only works on leader)
func (s *Server) TriggerRound(ctx context.Context, req *pb.TriggerRoundRequest) (*pb.TriggerRoundResponse, error) {
	if !s.handler.IsLeader() {
		return &pb.TriggerRoundResponse{
			Success: false,
			Message: "Only the leader can trigger rounds",
		}, nil
	}

	if err := s.handler.TriggerRoundFromDashboard(); err != nil {
		return &pb.TriggerRoundResponse{
			Success: false,
			Message: err.Error(),
		}, nil
	}

	return &pb.TriggerRoundResponse{
		Success: true,
		Message: "Round triggered successfully",
	}, nil
}
