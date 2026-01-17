package raft

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/hashicorp/raft"
	raftboltdb "github.com/hashicorp/raft-boltdb"
	"go.uber.org/zap"
)

// Finite State Machine (Required by Raft)
type auctionFSM struct {
	logger *zap.Logger
}

func (f *auctionFSM) Apply(log *raft.Log) interface{} {
	// For our use case, we mainly care about leader election
	// not state replication, so this is minimal
	f.logger.Debug("FSM Apply", zap.String("data", string(log.Data)))
	return nil
}

func (f *auctionFSM) Snapshot() (raft.FSMSnapshot, error) {
	return &fsmSnapshot{}, nil
}

func (f *auctionFSM) Restore(rc io.ReadCloser) error {
	return nil
}

type fsmSnapshot struct{}

func (f *fsmSnapshot) Persist(sink raft.SnapshotSink) error {
	return sink.Cancel()
}

func (f *fsmSnapshot) Release() {}

// RaftNode - Main Structure
type RaftNode struct {
	nodeID   string
	raft     *raft.Raft
	logger   *zap.Logger
	dataDir  string
	bindAddr string
}

// Constructor
func NewRaftNode(nodeID, dataDir, bindAddr string, peers []string, logger *zap.Logger) (*RaftNode, error) {
	rn := &RaftNode{
		nodeID:   nodeID,
		logger:   logger,
		dataDir:  dataDir,
		bindAddr: bindAddr,
	}

	// Create data directory
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create data dir: %w", err)
	}

	// Setup Raft configuration
	config := raft.DefaultConfig()
	config.LocalID = raft.ServerID(nodeID)
	config.HeartbeatTimeout = 1000 * time.Millisecond
	config.ElectionTimeout = 1000 * time.Millisecond
	config.LeaderLeaseTimeout = 500 * time.Millisecond
	config.CommitTimeout = 50 * time.Millisecond

	// Setup transport
	addr, err := net.ResolveTCPAddr("tcp", bindAddr)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve address: %w", err)
	}

	transport, err := raft.NewTCPTransport(bindAddr, addr, 3, 10*time.Second, io.Discard)
	if err != nil {
		return nil, fmt.Errorf("failed to create transport: %w", err)
	}

	// Create snapshot store
	snapshotStore, err := raft.NewFileSnapshotStore(dataDir, 2, io.Discard)
	if err != nil {
		return nil, fmt.Errorf("failed to create snapshot store: %w", err)
	}

	// Create log store
	logStore, err := raftboltdb.NewBoltStore(filepath.Join(dataDir, "raft-log.db"))
	if err != nil {
		return nil, fmt.Errorf("failed to create log store: %w", err)
	}

	// Create stable store
	stableStore, err := raftboltdb.NewBoltStore(filepath.Join(dataDir, "raft-stable.db"))
	if err != nil {
		return nil, fmt.Errorf("failed to create stable store: %w", err)
	}

	// Create FSM
	fsm := &auctionFSM{logger: logger}

	// Create Raft instance
	raftInstance, err := raft.NewRaft(config, fsm, logStore, stableStore, snapshotStore, transport)
	if err != nil {
		return nil, fmt.Errorf("failed to create raft: %w", err)
	}

	rn.raft = raftInstance

	// Bootstrap cluster if this is the first node
	configuration := raft.Configuration{
		Servers: []raft.Server{},
	}

	for i, peerAddr := range peers {
		server := raft.Server{
			ID:      raft.ServerID(fmt.Sprintf("node-%d", i+1)),
			Address: raft.ServerAddress(peerAddr),
		}
		configuration.Servers = append(configuration.Servers, server)
	}

	// Bootstrap only if needed (check if already bootstrapped)
	hasState, err := raft.HasExistingState(logStore, stableStore, snapshotStore)
	if err != nil {
		return nil, fmt.Errorf("failed to check raft state: %w", err)
	}

	if !hasState {
		logger.Info("Bootstrapping Raft cluster", zap.String("node", nodeID))
		future := raftInstance.BootstrapCluster(configuration)
		if err := future.Error(); err != nil {
			logger.Warn("Bootstrap failed (may already be bootstrapped)", zap.Error(err))
		}
	}

	logger.Info("Raft node created",
		zap.String("node_id", nodeID),
		zap.String("bind_addr", bindAddr))

	return rn, nil
}

// Public Methods - THESE WERE MISSING!
// IsLeader returns true if this node is the current leader
func (rn *RaftNode) IsLeader() bool {
	return rn.raft.State() == raft.Leader
}

// GetLeader returns the current leader's address
func (rn *RaftNode) GetLeader() string {
	addr, _ := rn.raft.LeaderWithID()
	return string(addr)
}

// GetState returns the current Raft state as a string
func (rn *RaftNode) GetState() string {
	switch rn.raft.State() {
	case raft.Leader:
		return "Leader"
	case raft.Candidate:
		return "Candidate"
	case raft.Follower:
		return "Follower"
	case raft.Shutdown:
		return "Shutdown"
	default:
		return "Unknown"
	}
}

// WaitForLeader blocks until a leader is elected
func (rn *RaftNode) WaitForLeader(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)

	for time.Now().Before(deadline) {
		if rn.GetLeader() != "" {
			rn.logger.Info("Leader elected",
				zap.String("leader", rn.GetLeader()),
				zap.String("my_state", rn.GetState()))
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}

	return fmt.Errorf("timeout waiting for leader election")
}

// Shutdown gracefully shuts down the Raft node
func (rn *RaftNode) Shutdown() error {
	rn.logger.Info("Shutting down Raft node")
	future := rn.raft.Shutdown()
	return future.Error()
}

// Optional Helper Methods
// GetStats returns Raft statistics for debugging
func (rn *RaftNode) GetStats() map[string]string {
	return rn.raft.Stats()
}

// GetPeers returns the list of peer servers
func (rn *RaftNode) GetPeers() ([]string, error) {
	configFuture := rn.raft.GetConfiguration()
	if err := configFuture.Error(); err != nil {
		return nil, err
	}

	var peers []string
	for _, server := range configFuture.Configuration().Servers {
		peers = append(peers, string(server.Address))
	}

	return peers, nil
}
