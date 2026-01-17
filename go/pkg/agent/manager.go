package agent

import (
	"context"
	"fmt"

	"go.uber.org/zap"
)

// Manager handles different agents, currently focusing on Gemini backend
type Manager struct {
	logger       *zap.Logger
	geminiClient *GeminiClient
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

func NewManager(logger *zap.Logger) (*Manager, error) {
	client, err := NewGeminiClientFromEnv()
	if err != nil {
		return nil, fmt.Errorf("failed to initialize manager: %w", err)
	}

	return &Manager{
		logger:       logger,
		geminiClient: client,
	}, nil
}

func (m *Manager) GenerateBid(ctx context.Context, bidCtx BidContext) (*BidDecision, error) {
	if m.geminiClient == nil {
		return nil, fmt.Errorf("gemini client is not initialized")
	}
	return m.geminiClient.GenerateBidDecision(ctx, bidCtx)
}
