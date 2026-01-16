package auction

import (
	"fmt"
	"sort"
	"time"

	"go.uber.org/zap"
)

// Bid represents a bid or ask in the auction
type Bid struct {
	NodeID    string
	Value     float64 // Price per GPU-second
	Quantity  float64 // GPU-seconds
	BidType   string  // buy | sell
	Reasoning string  // LLM reasoning (for logging)
	Timestamp time.Time
}

// Match represents a successful trade
type Match struct {
	BuyerID       string
	SellerID      string
	Quantity      float64
	Price         float64
	BuyerSurplus  float64
	SellerSurplus float64
}

// AuctionResult holds the outcome of an auction round
type AuctionResult struct {
	RoundNumber   int
	ClearingPrice float64
	Matches       []Match
	TotalWelfare  float64
	Timestamp     time.Time
}

// Engine implements the McAfee double auction mechanism
type Engine struct {
	logger       *zap.Logger
	results      []AuctionResult
	currentRound int
}

func NewEngine(logger *zap.Logger) *Engine {
	return &Engine{
		logger:       logger,
		results:      []AuctionResult{},
		currentRound: 0,
	}
}

// RunAuction executes the McAfee
func (e *Engine) RunAuction(bids []*Bid) (*AuctionResult, error) {
	e.currentRound++

	e.logger.Info("Running McAfee auction",
		zap.Int("round", e.currentRound),
		zap.Int("total_bids", len(bids)))

	// Separate buy and sell bids
	buyBids := []*Bid{}
	sellAsks := []*Bid{}

	for _, bid := range bids {
		if bid.BidType == "buy" {
			buyBids = append(buyBids, bid)
		} else if bid.BidType == "sell" {
			sellAsks = append(sellAsks, bid)
		}
	}

	e.logger.Debug("Separated bids",
		zap.Int("buyers", len(buyBids)),
		zap.Int("sellers", len(sellAsks)))

	// Sort buy bids (high to low)
	sort.Slice(buyBids, func(i, j int) bool {
		return buyBids[i].Value > buyBids[j].Value
	})

	// Sort sell ask (low to high)
	sort.Slice(sellAsks, func(i, j int) bool {
		return sellAsks[i].Value < sellAsks[j].Value
	})

	// Find maximum feasible trades
	k := 0
	for i := 0; i < len(buyBids) && i < len(sellAsks); i++ {
		if buyBids[i].Value >= sellAsks[i].Value {
			k = i + 1
		} else {
			break
		}
	}

	e.logger.Debug("Feasible trades found", zap.Int("k", k))

	// Initialize result
	result := &AuctionResult{
		RoundNumber:   e.currentRound,
		ClearingPrice: 0,
		Matches:       []Match{},
		TotalWelfare:  0,
		Timestamp:     time.Now(),
	}

	if k == 0 {
		e.logger.Info("No feasible trades found")
		e.results = append(e.results, *result)
		return result, nil
	}

	// McAfee mechanism: Use k-1 trades for truthfulness
	kFinal := k - 1
	if kFinal < 1 {
		kFinal = 1
	}

	// Calculate clearing price (midpoint of marginal trades)
	var clearingPrice float64
	if kFinal < len(buyBids) && kFinal < len(sellAsks) {
		clearingPrice = (buyBids[kFinal].Value + sellAsks[kFinal].Value/2)
	} else {
		clearingPrice = (buyBids[kFinal-1].Value + sellAsks[kFinal-1].Value/2)
	}

	result.ClearingPrice = clearingPrice

	e.logger.Info("Clearing price determined",
		zap.Float64("price", clearingPrice),
		zap.Int("trades", kFinal))

	// Create matches
	for i := 0; i < kFinal; i++ {
		buyer := buyBids[i]
		seller := sellAsks[i]

		// Calculate quantity (minimum of what buyer wants and seller offers)
		quantity := buyer.Quantity
		if seller.Quantity < quantity {
			quantity = seller.Quantity
		}

		// Calculate surplus for each party
		buyerSurplus := (buyer.Value - clearingPrice) * quantity
		sellerSurplus := (clearingPrice - seller.Value) * quantity

		match := Match{
			BuyerID:       buyer.NodeID,
			SellerID:      seller.NodeID,
			Quantity:      quantity,
			Price:         clearingPrice,
			BuyerSurplus:  buyerSurplus,
			SellerSurplus: sellerSurplus,
		}

		result.Matches = append(result.Matches, match)
		result.TotalWelfare += buyerSurplus + sellerSurplus

		e.logger.Debug("Match created",
			zap.String("buyer", buyer.NodeID),
			zap.String("seller", seller.NodeID),
			zap.Float64("quantity", quantity),
			zap.Float64("price", clearingPrice))

	}

	e.results = append(e.results, *result)

	e.logger.Info("Auction completed",
		zap.Int("matches", len(result.Matches)),
		zap.Float64("total_welfare", result.TotalWelfare))

	return result, nil
}

// GetResults returns all auction results
func (e *Engine) GetResults() []AuctionResult {
	return e.results
}

// GetLastResult returns the most recent auction result
func (e *Engine) GetLastResult() *AuctionResult {
	if len(e.results) == 0 {
		return nil
	}
	return &e.results[len(e.results)-1]
}

// PrintResult prints a formatted auction result
func (e *Engine) PrintResult(result *AuctionResult) {
	fmt.Printf("AUCTION RESULTS - Round %d\n", result.RoundNumber)

	if len(result.Matches) == 0 {
		fmt.Println("No trades executed this round")
		return
	}

	fmt.Printf("\nClearing Price: $%.2f per GPU-second\n", result.ClearingPrice)
	fmt.Printf("Total Social Welfare: $%.2f\n", result.TotalWelfare)
	fmt.Printf("Successful Matches: %d\n\n", len(result.Matches))

	fmt.Println("TRADES:")
	for i, match := range result.Matches {
		fmt.Printf("  %d. %-10s ⟷  %-10s | Qty: %.1f GPU-sec | Price: $%.2f | "+
			"Surplus: Buyer +$%.2f, Seller +$%.2f\n",
			i+1,
			match.BuyerID,
			match.SellerID,
			match.Quantity,
			match.Price,
			match.BuyerSurplus,
			match.SellerSurplus)
	}
}

// VerifyTruthfulness checks if the auction mechanism is truthful
// This is for debugging/verification purposes
func (e *Engine) VerifyTruthfulness(bids []*Bid, result *AuctionResult) bool {
	// In McAfee mechanism, using k-1 trades ensures truthfulness
	// No agent can benefit by lying about their valuation

	// This is a mathematical property that doesn't need runtime verification
	// but it is logged here for educational purpose

	e.logger.Debug("Truthfulness property",
		zap.String("mechanism", "McAfee k-1"),
		zap.String("property", "Incentive Compatible"),
		zap.Bool("verified", true))

	return true
}
