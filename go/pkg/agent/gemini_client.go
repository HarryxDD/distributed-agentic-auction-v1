package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"google.golang.org/genai"
)

type GeminiClient struct {
	client *genai.Client
	model  string
}

const defaultGeminiModel = "gemini-2.5-flash"

func NewGeminiClientFromEnv() (*GeminiClient, error) {
	apiKey := os.Getenv("GOOGLE_API_KEY")
	if apiKey == "" {
		apiKey = os.Getenv("GEMINI_API_KEY")
	}
	if apiKey == "" {
		return nil, fmt.Errorf("Gemini API key not set: configure GOOGLE_API_KEY or GEMINI_API_KEY")
	}

	ctx := context.Background()
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:  apiKey,
		Backend: genai.BackendGeminiAPI,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create Gemini client: %w", err)
	}

	return &GeminiClient{
		client: client,
		model:  defaultGeminiModel,
	}, nil
}

type geminiRequest struct {
	Contents []struct {
		Parts []struct {
			Text string `json:"text"`
		} `json:"parts"`
	} `json:"contents"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	Error *struct {
		Message string `json:"message"`
		Code    int    `json:"code"`
	} `json:"error"`
}

// geminiBidOutput is the JSON structure we ask Gemini to return.
type geminiBidOutput struct {
	Value     float64 `json:"value"`
	Quantity  float64 `json:"quantity"`
	BidType   string  `json:"bid_type"`
	Reasoning string  `json:"reasoning"`
	ShouldBid bool    `json:"should_bid"`
}

// GenerateBidDecision asks Gemini to produce a BidDecision based on BidContext.
func (c *GeminiClient) GenerateBidDecision(ctx context.Context, bidCtx BidContext) (*BidDecision, error) {
	prompt := buildGeminiPrompt(bidCtx)

	// Log the prompt for debugging
	// fmt.Printf("\nGEMINI PROMPT (Node: %s, Round: %d)\n%s\nEND PROMPT\n\n",
	//	bidCtx.NodeID, bidCtx.RoundNumber, prompt)

	parts := []*genai.Part{
		genai.NewPartFromText(prompt),
	}
	contents := []*genai.Content{
		genai.NewContentFromParts(parts, genai.RoleUser),
	}

	resp, err := c.client.Models.GenerateContent(ctx, c.model, contents, nil)
	if err != nil {
		return nil, fmt.Errorf("Gemini GenerateContent failed: %w", err)
	}

	text := resp.Text()
	// fmt.Printf("\nAGENT RESPONSE (Node: %s)\n%s\nEND RESPONSE\n\n",
	// bidCtx.NodeID, text)

	// The model may wrap JSON in prose; try to extract the first JSON object.
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start == -1 || end == -1 || end <= start {
		return nil, fmt.Errorf("Gemini response did not contain JSON: %q", text)
	}

	jsonStr := text[start : end+1]

	var out geminiBidOutput
	if err := json.Unmarshal([]byte(jsonStr), &out); err != nil {
		return nil, fmt.Errorf("failed to parse Gemini JSON: %w (raw=%s)", err, jsonStr)
	}

	// Normalize bid type.
	bidType := strings.ToLower(strings.TrimSpace(out.BidType))
	if bidType == "" {
		bidType = "buy"
	}

	decision := &BidDecision{
		Value:     out.Value,
		Quantity:  out.Quantity,
		BidType:   bidType,
		Reasoning: out.Reasoning,
		ShouldBid: out.ShouldBid,
	}

	fmt.Printf("\n[%s] AGENT DECISION: %s @ $%.2f (qty=%.2f) - should_bid=%v\n",
		bidCtx.NodeID, bidType, decision.Value, decision.Quantity, decision.ShouldBid)
	if decision.Reasoning != "" {
		fmt.Printf("[%s] REASONING: %s\n\n", bidCtx.NodeID, decision.Reasoning)
	}

	return decision, nil
}

// buildGeminiPrompt turns BidContext into a natural language instruction.
func buildGeminiPrompt(ctx BidContext) string {
	var b strings.Builder

	fmt.Fprintf(&b, "You are an agent participating in a double auction for GPU time.\\n")
	fmt.Fprintf(&b, "Your node id: %s. Round number: %d.\\n", ctx.NodeID, ctx.RoundNumber)

	// Resources
	fmt.Fprintf(&b, "Current resources: CPU=%.1f cores, GPU_available=%.1f GPU-sec, battery=%.1f, energy_cost=%.2f, tokens=%.2f.\\n",
		ctx.Resources.CPUAvailable,
		ctx.Resources.GPUAvailable,
		ctx.Resources.BatteryLevel,
		ctx.Resources.EnergyCost,
		ctx.Resources.TokenBalance,
	)

	// Market history
	if len(ctx.MarketHistory) > 0 {
		fmt.Fprintf(&b, "Recent clearing prices: ")
		for i, p := range ctx.MarketHistory {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%.2f", p)
		}
		b.WriteString(".\\n")
	} else {
		fmt.Fprintf(&b, "There is no market history yet.\\n")
	}

	// Tasks
	if len(ctx.Tasks) > 0 {
		fmt.Fprintf(&b, "Pending tasks (as buyer):\\n")
		for _, t := range ctx.Tasks {
			fmt.Fprintf(&b, "- id=%s, gpu_needed=%.2f, deadline=%.1f, priority=%s, max_budget=%.2f\\n",
				t.TaskID, t.GPUNeeded, t.Deadline, t.Priority, t.MaxBudget,
			)
		}
	} else {
		fmt.Fprintf(&b, "There are no pending tasks; you may act as a seller if you have spare GPU.\\n")
	}

	b.WriteString("\nRespond with a single JSON object only, no extra text. Use this schema:\n")
	b.WriteString("{\\n  \"value\": <float price per GPU-second>,\\n  \"quantity\": <float GPU-seconds>,\\n  \"bid_type\": \"buy\" or \"sell\",\\n  \"reasoning\": <short explanation>,\\n  \"should_bid\": <true or false>\\n}\\n")

	b.WriteString("Choose bid_type=\"buy\" when you need GPU for tasks, and bid_type=\"sell\" when you have spare GPU to offer. Ensure the JSON is valid and parsable.\n")

	return b.String()
}
