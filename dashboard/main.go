package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	pb "github.com/HarryxDD/agentic-auction/pkg/proto/node"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
	"gopkg.in/yaml.v3"
)

type Config struct {
	Nodes []struct {
		ID      string `yaml:"id"`
		Address string `yaml:"address"`
	} `yaml:"nodes"`
	Server struct {
		Port int `yaml:"port"`
	} `yaml:"server"`
}

type NodeInfo struct {
	Address string
	Client  pb.NodeServiceClient
	Conn    *grpc.ClientConn
}

type Dashboard struct {
	nodes   map[string]*NodeInfo
	nodesMu sync.RWMutex
	port    int
}

type NodeStateData struct {
	NodeID        string   `json:"node_id"`
	IsLeader      bool     `json:"is_leader"`
	LeaderID      string   `json:"leader_id"`
	CurrentRound  int32    `json:"current_round"`
	CPUAvailable  float64  `json:"cpu_available"`
	GPUAvailable  float64  `json:"gpu_available"`
	BatteryLevel  float64  `json:"battery_level"`
	EnergyCost    float64  `json:"energy_cost"`
	TokenBalance  float64  `json:"token_balance"`
	TaskCount     int32    `json:"task_count"`
	MarketHistory []float64 `json:"market_history"`
	RaftState     string   `json:"raft_state"`
	Address       string   `json:"address"`
	Online        bool     `json:"online"`
}

func NewDashboard(port int) *Dashboard {
	return &Dashboard{
		nodes: make(map[string]*NodeInfo),
		port:  port,
	}
}

func (d *Dashboard) AddNode(nodeID, address string) error {
	// Configure keepalive parameters for stable connections
	kaParams := keepalive.ClientParameters{
		Time:                10 * time.Second, // Send keepalive pings every 10 seconds
		Timeout:             5 * time.Second,  // Wait 5 seconds for ping ack before considering connection dead
		PermitWithoutStream: true,             // Send pings even without active streams
	}
	
	// Use non-blocking dial - connection will be established lazily
	conn, err := grpc.Dial(address, 
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithKeepaliveParams(kaParams),
	)
	if err != nil {
		return fmt.Errorf("failed to create connection to node %s: %w", nodeID, err)
	}

	client := pb.NewNodeServiceClient(conn)

	d.nodesMu.Lock()
	d.nodes[nodeID] = &NodeInfo{
		Address: address,
		Client:  client,
		Conn:    conn,
	}
	d.nodesMu.Unlock()

	log.Printf("Added node %s at %s (will connect on first request)", nodeID, address)
	return nil
}

func (d *Dashboard) GetAllNodeStates(ctx context.Context) []NodeStateData {
	d.nodesMu.RLock()
	defer d.nodesMu.RUnlock()

	states := make([]NodeStateData, 0, len(d.nodes))

	for nodeID, node := range d.nodes {
		req := &pb.NodeStateRequest{
			RequestingNode: "dashboard",
		}

		// Increase timeout to 5 seconds for better reliability
		reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		resp, err := node.Client.GetNodeState(reqCtx, req)
		cancel()

		if err != nil {
			// Node is offline or slow to respond
			log.Printf("Node %s (%s) is offline or not responding: %v", nodeID, node.Address, err)
			states = append(states, NodeStateData{
				NodeID:  nodeID,
				Address: node.Address,
				Online:  false,
			})
			continue
		}

		states = append(states, NodeStateData{
			NodeID:        resp.NodeId,
			IsLeader:      resp.IsLeader,
			LeaderID:      resp.LeaderId,
			CurrentRound:  resp.CurrentRound,
			CPUAvailable:  resp.CpuAvailable,
			GPUAvailable:  resp.GpuAvailable,
			BatteryLevel:  resp.BatteryLevel,
			EnergyCost:    resp.EnergyCost,
			TokenBalance:  resp.TokenBalance,
			TaskCount:     resp.TaskCount,
			MarketHistory: resp.MarketHistory,
			RaftState:     resp.RaftState,
			Address:       node.Address,
			Online:        true,
		})
	}

	return states
}

func (d *Dashboard) TriggerRound(ctx context.Context, nodeID string) error {
	d.nodesMu.RLock()
	node, exists := d.nodes[nodeID]
	d.nodesMu.RUnlock()

	if !exists {
		return fmt.Errorf("node %s not found", nodeID)
	}

	req := &pb.TriggerRoundRequest{
		RequestingNode: "dashboard",
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	resp, err := node.Client.TriggerRound(ctx, req)
	if err != nil {
		return fmt.Errorf("failed to trigger round: %w", err)
	}

	if !resp.Success {
		return fmt.Errorf("trigger failed: %s", resp.Message)
	}

	return nil
}

func (d *Dashboard) handleGetStates(w http.ResponseWriter, r *http.Request) {
	states := d.GetAllNodeStates(r.Context())

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(states)
}

func (d *Dashboard) handleTriggerRound(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		NodeID string `json:"node_id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	if err := d.TriggerRound(r.Context(), req.NodeID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]bool{"success": true})
}

func (d *Dashboard) Start() error {
	mux := http.NewServeMux()

	// API endpoints
	mux.HandleFunc("/api/states", d.handleGetStates)
	mux.HandleFunc("/api/trigger-round", d.handleTriggerRound)

	// Static files
	mux.Handle("/", http.FileServer(http.Dir("./static")))

	addr := fmt.Sprintf(":%d", d.port)
	log.Printf("Dashboard starting on http://localhost%s", addr)

	return http.ListenAndServe(addr, mux)
}

func (d *Dashboard) Close() {
	d.nodesMu.Lock()
	defer d.nodesMu.Unlock()

	for _, node := range d.nodes {
		node.Conn.Close()
	}
}

func main() {
	// Parse command line flags
	configPath := flag.String("config", "", "Path to configuration file (optional)")
	flag.Parse()

	var config Config

	// Try to load config file
	if *configPath != "" {
		data, err := os.ReadFile(*configPath)
		if err != nil {
			log.Fatalf("Failed to read config file: %v", err)
		}
		if err := yaml.Unmarshal(data, &config); err != nil {
			log.Fatalf("Failed to parse config file: %v", err)
		}
	} else {
		// Default configuration for local development
		config.Nodes = []struct {
			ID      string `yaml:"id"`
			Address string `yaml:"address"`
		}{
			{ID: "node-1", Address: "localhost:50051"},
			{ID: "node-2", Address: "localhost:50052"},
			{ID: "node-3", Address: "localhost:50053"},
		}
		config.Server.Port = 8080
		log.Println("No config file specified, using default configuration")
	}

	dashboard := NewDashboard(config.Server.Port)

	// Add nodes from config
	for _, node := range config.Nodes {
		if err := dashboard.AddNode(node.ID, node.Address); err != nil {
			log.Printf("Warning: Could not connect to %s at %s: %v", node.ID, node.Address, err)
		}
	}

	defer dashboard.Close()

	log.Printf("Dashboard starting on port %d with %d nodes configured", config.Server.Port, len(config.Nodes))
	if err := dashboard.Start(); err != nil {
		log.Fatal(err)
	}
}
