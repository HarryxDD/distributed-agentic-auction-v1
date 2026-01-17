// ============================================================================
// go/cmd/node/main.go
// Main entry point for edge node
// ============================================================================

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/HarryxDD/agentic-auction/pkg/node"
	"go.uber.org/zap"
	"gopkg.in/yaml.v3"
)

type Config struct {
	Node struct {
		ID   string `yaml:"id"`
		Host string `yaml:"host"`
		Port int    `yaml:"port"`
		WebPort int `yaml:"web_port"`
	} `yaml:"node"`

	Raft struct {
		DataDir  string   `yaml:"data_dir"`
		BindAddr string   `yaml:"bind_addr"`
		Peers    []string `yaml:"peers"`
	} `yaml:"raft"`

	Agent struct {
		Type       string `yaml:"type"` // "buyer" or "seller"
		PythonPath string `yaml:"python_path"`
		GRPCPort   int    `yaml:"grpc_port"`
		Backend    string `yaml:"backend"` // "python" (default) or "gemini"
	} `yaml:"agent"`

	Resources struct {
		CPUCores     int     `yaml:"cpu_cores"`
		GPUSeconds   float64 `yaml:"gpu_seconds"`
		BatteryMAH   int     `yaml:"battery_mah"`
		EnergyCost   float64 `yaml:"energy_cost"`
		TokenBalance float64 `yaml:"token_balance"`
	} `yaml:"resources"`

	Tasks []struct {
		ID        string  `yaml:"id"`
		GPUNeeded float64 `yaml:"gpu_needed"`
		Deadline  float64 `yaml:"deadline"`
		Priority  string  `yaml:"priority"`
		MaxBudget float64 `yaml:"max_budget"`
	} `yaml:"tasks"`

	Auction struct {
		Mode            string `yaml:"mode"` // "manual", "time_based"
		IntervalSeconds int    `yaml:"interval_seconds"`
	} `yaml:"auction"`
}

func main() {
	// Parse command line flags
	configPath := flag.String("config", "", "Path to configuration file")
	flag.Parse()

	if *configPath == "" {
		fmt.Println("Usage: ./node -config <path-to-config.yaml>")
		os.Exit(1)
	}

	// Load configuration
	config, err := loadConfig(*configPath)
	if err != nil {
		fmt.Printf("Failed to load config: %v\n", err)
		os.Exit(1)
	}

	// Initialize logger
	logger, err := zap.NewDevelopment()
	if err != nil {
		fmt.Printf("Failed to initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer logger.Sync()

	printBanner(config.Node.ID, config.Agent.Type)

	// Create node configuration
	nodeConfig := &node.NodeConfig{
		NodeID:          config.Node.ID,
		Host:            config.Node.Host,
		Port:            config.Node.Port,
		WebPort:         config.Node.WebPort,
		RaftDataDir:     config.Raft.DataDir,
		RaftBindAddr:    config.Raft.BindAddr,
		RaftPeers:       config.Raft.Peers,
		AgentType:       config.Agent.Type,
		PythonPath:      config.Agent.PythonPath,
		AgentPort:       config.Agent.GRPCPort,
		AgentBackend:    config.Agent.Backend,
		AuctionMode:     config.Auction.Mode,
		AuctionInterval: time.Duration(config.Auction.IntervalSeconds) * time.Second,
	}

	// Initialize resources
	nodeConfig.InitialResources = node.ResourceState{
		CPUAvailable: float64(config.Resources.CPUCores * 100) / float64(config.Resources.CPUCores), // 100% available
		GPUAvailable: config.Resources.GPUSeconds,
		BatteryLevel: 100.0, // Start at 100%
		EnergyCost:   config.Resources.EnergyCost,
		TokenBalance: config.Resources.TokenBalance,
	}

	// Initialize tasks (for buyers)
	if config.Agent.Type == "buyer" {
		for _, t := range config.Tasks {
			nodeConfig.InitialTasks = append(nodeConfig.InitialTasks, node.Task{
				TaskID:    t.ID,
				GPUNeeded: t.GPUNeeded,
				Deadline:  t.Deadline,
				Priority:  t.Priority,
				MaxBudget: t.MaxBudget,
			})
		}
	}

	// Create and start node
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	edgeNode, err := node.NewNode(nodeConfig, logger)
	if err != nil {
		logger.Fatal("Failed to create node", zap.Error(err))
	}

	// Start node
	if err := edgeNode.Start(ctx); err != nil {
		logger.Fatal("Failed to start node", zap.Error(err))
	}

	logger.Info("Node started successfully",
		zap.String("node_id", config.Node.ID),
		zap.String("type", config.Agent.Type),
		zap.String("mode", config.Auction.Mode))

	// Wait for interrupt signal
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	<-sigChan

	logger.Info("Shutting down gracefully...")

	// Shutdown
	if err := edgeNode.Stop(); err != nil {
		logger.Error("Error during shutdown", zap.Error(err))
	}

	logger.Info("Node stopped")
}

func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var config Config
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, err
	}

	return &config, nil
}

func printBanner(nodeID, agentType string) {
	banner := `
AGENTIC EDGE INTELLIGENCE - AUCTION SYSTEM

Node ID:    %s
Agent Type: %s
Mode:       Distributed with Raft Consensus

Starting initialization...
`
	fmt.Printf(banner, nodeID, agentType)
}