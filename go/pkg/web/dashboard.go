package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/HarryxDD/agentic-auction/pkg/auction"
	"go.uber.org/zap"
)

// NodeState represents the current state of a node for the dashboard
type NodeState struct {
	NodeID          string                 `json:"node_id"`
	AgentType       string                 `json:"agent_type"`
	IsLeader        bool                   `json:"is_leader"`
	CurrentRound    int                    `json:"current_round"`
	Resources       map[string]interface{} `json:"resources"`
	MarketHistory   []float64              `json:"market_history"`
	LastBid         *auction.Bid           `json:"last_bid,omitempty"`
	LastAuction     *AuctionSummary        `json:"last_auction,omitempty"`
	ConnectedPeers  int                    `json:"connected_peers"`
	LastUpdateTime  time.Time              `json:"last_update_time"`
}

// AuctionSummary provides a simplified view of auction results
type AuctionSummary struct {
	RoundNumber   int     `json:"round_number"`
	TotalBids     int     `json:"total_bids"`
	BuyerBids     int     `json:"buyer_bids"`
	SellerBids    int     `json:"seller_bids"`
	ClearingPrice float64 `json:"clearing_price"`
	TradesCount   int     `json:"trades_count"`
	TotalVolume   float64 `json:"total_volume"`
	Timestamp     int64   `json:"timestamp"`
}

// Dashboard provides a web interface for monitoring and controlling the auction
type Dashboard struct {
	logger       *zap.Logger
	port         int
	state        *NodeState
	stateMu      sync.RWMutex
	clients      map[chan string]bool
	clientsMu    sync.RWMutex
	onStartRound func() // Callback to start auction round
}

// NewDashboard creates a new web dashboard
func NewDashboard(logger *zap.Logger, port int, nodeID string, agentType string) *Dashboard {
	return &Dashboard{
		logger: logger,
		port:   port,
		state: &NodeState{
			NodeID:        nodeID,
			AgentType:     agentType,
			Resources:     make(map[string]interface{}),
			MarketHistory: []float64{},
		},
		clients: make(map[chan string]bool),
	}
}

// SetStartRoundCallback sets the callback function for starting rounds
func (d *Dashboard) SetStartRoundCallback(callback func()) {
	d.onStartRound = callback
}

// UpdateState updates the dashboard state
func (d *Dashboard) UpdateState(update func(*NodeState)) {
	d.stateMu.Lock()
	defer d.stateMu.Unlock()
	update(d.state)
	d.state.LastUpdateTime = time.Now()
	d.broadcastState()
}

// broadcastState sends current state to all connected SSE clients
func (d *Dashboard) broadcastState() {
	d.clientsMu.RLock()
	defer d.clientsMu.RUnlock()

	stateJSON, err := json.Marshal(d.state)
	if err != nil {
		d.logger.Error("Failed to marshal state", zap.Error(err))
		return
	}

	msg := fmt.Sprintf("data: %s\n\n", string(stateJSON))
	for client := range d.clients {
		select {
		case client <- msg:
		default:
			// Client buffer full, skip
		}
	}
}

// Start starts the web server
func (d *Dashboard) Start() error {
	mux := http.NewServeMux()

	// Serve the dashboard HTML
	mux.HandleFunc("/", d.handleIndex)

	// API endpoints
	mux.HandleFunc("/api/state", d.handleState)
	mux.HandleFunc("/api/start-round", d.handleStartRound)
	mux.HandleFunc("/api/events", d.handleSSE)

	addr := fmt.Sprintf("0.0.0.0:%d", d.port)
	d.logger.Info("Starting web dashboard", zap.String("address", addr))

	server := &http.Server{
		Addr:    addr,
		Handler: d.corsMiddleware(mux),
	}

	return server.ListenAndServe()
}

// corsMiddleware adds CORS headers
func (d *Dashboard) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// handleIndex serves the dashboard HTML
func (d *Dashboard) handleIndex(w http.ResponseWriter, r *http.Request) {
	html := d.getDashboardHTML()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(html))
}

// handleState returns current state as JSON
func (d *Dashboard) handleState(w http.ResponseWriter, r *http.Request) {
	d.stateMu.RLock()
	defer d.stateMu.RUnlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(d.state)
}

// handleStartRound handles the start round button
func (d *Dashboard) handleStartRound(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	d.stateMu.RLock()
	isLeader := d.state.IsLeader
	d.stateMu.RUnlock()

	if !isLeader {
		http.Error(w, "Only leader can start rounds", http.StatusForbidden)
		return
	}

	if d.onStartRound != nil {
		go d.onStartRound()
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"status": "round_started"})
	} else {
		http.Error(w, "Start round callback not set", http.StatusInternalServerError)
	}
}

// handleSSE handles Server-Sent Events for real-time updates
func (d *Dashboard) handleSSE(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	client := make(chan string, 10)
	d.clientsMu.Lock()
	d.clients[client] = true
	d.clientsMu.Unlock()

	defer func() {
		d.clientsMu.Lock()
		delete(d.clients, client)
		d.clientsMu.Unlock()
		close(client)
	}()

	// Send initial state
	d.stateMu.RLock()
	stateJSON, _ := json.Marshal(d.state)
	d.stateMu.RUnlock()
	fmt.Fprintf(w, "data: %s\n\n", string(stateJSON))
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}

	// Send updates
	for {
		select {
		case msg := <-client:
			fmt.Fprint(w, msg)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		case <-r.Context().Done():
			return
		}
	}
}

// getDashboardHTML returns the embedded HTML dashboard
func (d *Dashboard) getDashboardHTML() string {
	return `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>Agentic Auction Dashboard</title>
    <style>
        * { margin: 0; padding: 0; box-sizing: border-box; }
        body {
            font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, Oxygen, Ubuntu, Cantarell, sans-serif;
            background: linear-gradient(135deg, #667eea 0%, #764ba2 100%);
            color: #333;
            padding: 20px;
            min-height: 100vh;
        }
        .container {
            max-width: 1400px;
            margin: 0 auto;
        }
        .header {
            background: white;
            border-radius: 12px;
            padding: 30px;
            margin-bottom: 20px;
            box-shadow: 0 10px 30px rgba(0,0,0,0.1);
        }
        .header h1 {
            font-size: 2.5em;
            color: #667eea;
            margin-bottom: 10px;
        }
        .header .subtitle {
            color: #666;
            font-size: 1.1em;
        }
        .grid {
            display: grid;
            grid-template-columns: repeat(auto-fit, minmax(350px, 1fr));
            gap: 20px;
            margin-bottom: 20px;
        }
        .card {
            background: white;
            border-radius: 12px;
            padding: 25px;
            box-shadow: 0 10px 30px rgba(0,0,0,0.1);
        }
        .card h2 {
            color: #667eea;
            margin-bottom: 20px;
            font-size: 1.5em;
            border-bottom: 2px solid #f0f0f0;
            padding-bottom: 10px;
        }
        .status-badge {
            display: inline-block;
            padding: 8px 16px;
            border-radius: 20px;
            font-weight: 600;
            font-size: 0.9em;
            text-transform: uppercase;
        }
        .badge-leader {
            background: linear-gradient(135deg, #667eea 0%, #764ba2 100%);
            color: white;
        }
        .badge-follower {
            background: #e0e7ff;
            color: #667eea;
        }
        .badge-buyer { background: #d1fae5; color: #065f46; }
        .badge-seller { background: #fee2e2; color: #991b1b; }
        .metric {
            display: flex;
            justify-content: space-between;
            align-items: center;
            padding: 15px 0;
            border-bottom: 1px solid #f0f0f0;
        }
        .metric:last-child { border-bottom: none; }
        .metric-label {
            color: #666;
            font-weight: 500;
        }
        .metric-value {
            font-size: 1.3em;
            font-weight: 700;
            color: #333;
        }
        .control-btn {
            width: 100%;
            padding: 18px;
            font-size: 1.2em;
            font-weight: 700;
            border: none;
            border-radius: 12px;
            cursor: pointer;
            transition: all 0.3s ease;
            text-transform: uppercase;
            letter-spacing: 1px;
        }
        .btn-primary {
            background: linear-gradient(135deg, #667eea 0%, #764ba2 100%);
            color: white;
        }
        .btn-primary:hover:not(:disabled) {
            transform: translateY(-2px);
            box-shadow: 0 10px 25px rgba(102, 126, 234, 0.4);
        }
        .btn-primary:disabled {
            background: #d1d5db;
            cursor: not-allowed;
        }
        .bid-item {
            background: #f9fafb;
            padding: 15px;
            border-radius: 8px;
            margin-bottom: 10px;
            border-left: 4px solid #667eea;
        }
        .bid-type-buy { border-left-color: #10b981; }
        .bid-type-sell { border-left-color: #ef4444; }
        .price-display {
            font-size: 2.5em;
            font-weight: 700;
            color: #667eea;
            text-align: center;
            margin: 20px 0;
        }
        .trade-list {
            max-height: 300px;
            overflow-y: auto;
        }
        .trade-item {
            background: #f0fdf4;
            padding: 12px;
            border-radius: 8px;
            margin-bottom: 8px;
            border-left: 3px solid #10b981;
        }
        .connecting {
            text-align: center;
            padding: 60px;
            color: white;
            font-size: 1.2em;
        }
        .pulse {
            animation: pulse 2s infinite;
        }
        @keyframes pulse {
            0%, 100% { opacity: 1; }
            50% { opacity: 0.5; }
        }
        .market-history {
            display: flex;
            align-items: flex-end;
            height: 100px;
            gap: 4px;
            margin-top: 20px;
        }
        .bar {
            flex: 1;
            background: linear-gradient(to top, #667eea, #764ba2);
            border-radius: 4px 4px 0 0;
            min-height: 10px;
            transition: height 0.3s ease;
        }
    </style>
</head>
<body>
    <div class="container">
        <div class="header">
            <h1>🤖 Agentic Auction System</h1>
            <p class="subtitle">Distributed GPU Market with AI-Powered Bidding</p>
        </div>

        <div id="connecting" class="connecting pulse">
            Connecting to auction node...
        </div>

        <div id="dashboard" style="display: none;">
            <div class="grid">
                <div class="card">
                    <h2>Node Status</h2>
                    <div style="margin-bottom: 20px;">
                        <span id="node-id" class="status-badge">Node</span>
                        <span id="role-badge" class="status-badge">Agent</span>
                        <span id="leader-badge" class="status-badge">Status</span>
                    </div>
                    <div class="metric">
                        <span class="metric-label">Current Round</span>
                        <span class="metric-value" id="round-number">0</span>
                    </div>
                    <div class="metric">
                        <span class="metric-label">Connected Peers</span>
                        <span class="metric-value" id="peer-count">0</span>
                    </div>
                    <div class="metric">
                        <span class="metric-label">Last Update</span>
                        <span class="metric-value" id="last-update">-</span>
                    </div>
                </div>

                <div class="card">
                    <h2>Resources</h2>
                    <div class="metric">
                        <span class="metric-label">Token Balance</span>
                        <span class="metric-value" id="tokens">0</span>
                    </div>
                    <div class="metric">
                        <span class="metric-label">GPU Available</span>
                        <span class="metric-value" id="gpu">0</span>
                    </div>
                    <div class="metric">
                        <span class="metric-label">Battery</span>
                        <span class="metric-value" id="battery">0</span>
                    </div>
                    <div class="metric">
                        <span class="metric-label">Energy Cost</span>
                        <span class="metric-value" id="energy-cost">$0</span>
                    </div>
                </div>

                <div class="card">
                    <h2>Last Bid</h2>
                    <div id="no-bid" style="text-align: center; color: #999; padding: 40px;">
                        No bids yet
                    </div>
                    <div id="bid-display" style="display: none;">
                        <div class="price-display" id="bid-price">$0.00</div>
                        <div class="metric">
                            <span class="metric-label">Type</span>
                            <span class="metric-value" id="bid-type">-</span>
                        </div>
                        <div class="metric">
                            <span class="metric-label">Quantity</span>
                            <span class="metric-value" id="bid-quantity">0</span>
                        </div>
                        <div style="margin-top: 15px; padding: 15px; background: #f9fafb; border-radius: 8px; font-style: italic; color: #666;" id="bid-reasoning">
                        </div>
                    </div>
                </div>
            </div>

            <div class="grid">
                <div class="card">
                    <h2>Market History</h2>
                    <div class="price-display" id="current-price">$0.00</div>
                    <p style="text-align: center; color: #666; margin-bottom: 20px;">Current Clearing Price</p>
                    <div class="market-history" id="price-chart"></div>
                </div>

                <div class="card">
                    <h2>Last Auction Results</h2>
                    <div id="no-auction" style="text-align: center; color: #999; padding: 40px;">
                        No auction results yet
                    </div>
                    <div id="auction-display" style="display: none;">
                        <div class="metric">
                            <span class="metric-label">Total Bids</span>
                            <span class="metric-value" id="total-bids">0</span>
                        </div>
                        <div class="metric">
                            <span class="metric-label">Buyer Bids</span>
                            <span class="metric-value" id="buyer-bids">0</span>
                        </div>
                        <div class="metric">
                            <span class="metric-label">Seller Bids</span>
                            <span class="metric-value" id="seller-bids">0</span>
                        </div>
                        <div class="metric">
                            <span class="metric-label">Trades Executed</span>
                            <span class="metric-value" id="trades-count">0</span>
                        </div>
                        <div class="metric">
                            <span class="metric-label">Total Volume</span>
                            <span class="metric-value" id="total-volume">0</span>
                        </div>
                    </div>
                </div>

                <div class="card">
                    <h2>⚡ Control Panel</h2>
                    <p style="color: #666; margin-bottom: 20px; text-align: center;" id="control-message">
                        Start the next auction round
                    </p>
                    <button id="start-btn" class="control-btn btn-primary" onclick="startRound()">
                        🚀 Start Auction Round
                    </button>
                </div>
            </div>
        </div>
    </div>

    <script>
        let eventSource;

        function connect() {
            eventSource = new EventSource('/api/events');

            eventSource.onmessage = function(event) {
                const state = JSON.parse(event.data);
                updateDashboard(state);
            };

            eventSource.onerror = function() {
                console.error('SSE connection error');
                setTimeout(connect, 5000);
            };
        }

        function updateDashboard(state) {
            document.getElementById('connecting').style.display = 'none';
            document.getElementById('dashboard').style.display = 'block';

            // Node status
            document.getElementById('node-id').textContent = state.node_id;
            document.getElementById('role-badge').textContent = state.agent_type;
            document.getElementById('role-badge').className = 'status-badge badge-' + state.agent_type;
            
            document.getElementById('leader-badge').textContent = state.is_leader ? 'Leader' : 'Follower';
            document.getElementById('leader-badge').className = 'status-badge ' + (state.is_leader ? 'badge-leader' : 'badge-follower');
            
            document.getElementById('round-number').textContent = state.current_round;
            document.getElementById('peer-count').textContent = state.connected_peers;
            
            const updateTime = new Date(state.last_update_time);
            document.getElementById('last-update').textContent = updateTime.toLocaleTimeString();

            // Resources
            document.getElementById('tokens').textContent = state.resources.tokens?.toFixed(2) || '0';
            document.getElementById('gpu').textContent = state.resources.gpu_available?.toFixed(1) || '0';
            document.getElementById('battery').textContent = state.resources.battery?.toFixed(0) || '0';
            document.getElementById('energy-cost').textContent = '$' + (state.resources.energy_cost?.toFixed(2) || '0');

            // Last bid
            if (state.last_bid) {
                document.getElementById('no-bid').style.display = 'none';
                document.getElementById('bid-display').style.display = 'block';
                document.getElementById('bid-price').textContent = '$' + state.last_bid.Value.toFixed(2);
                document.getElementById('bid-type').textContent = state.last_bid.BidType;
                document.getElementById('bid-quantity').textContent = state.last_bid.Quantity.toFixed(1) + ' GPU-sec';
                document.getElementById('bid-reasoning').textContent = '"' + state.last_bid.Reasoning + '"';
            }

            // Market history
            const currentPrice = state.market_history.length > 0 
                ? state.market_history[state.market_history.length - 1] 
                : 0;
            document.getElementById('current-price').textContent = '$' + currentPrice.toFixed(2);
            
            const chart = document.getElementById('price-chart');
            chart.innerHTML = '';
            const maxPrice = Math.max(...state.market_history, 1);
            state.market_history.slice(-20).forEach(price => {
                const bar = document.createElement('div');
                bar.className = 'bar';
                bar.style.height = ((price / maxPrice) * 100) + '%';
                bar.title = '$' + price.toFixed(2);
                chart.appendChild(bar);
            });

            // Last auction
            if (state.last_auction) {
                document.getElementById('no-auction').style.display = 'none';
                document.getElementById('auction-display').style.display = 'block';
                document.getElementById('total-bids').textContent = state.last_auction.total_bids;
                document.getElementById('buyer-bids').textContent = state.last_auction.buyer_bids;
                document.getElementById('seller-bids').textContent = state.last_auction.seller_bids;
                document.getElementById('trades-count').textContent = state.last_auction.trades_count;
                document.getElementById('total-volume').textContent = state.last_auction.total_volume.toFixed(1);
            }

            // Control panel
            const startBtn = document.getElementById('start-btn');
            const controlMsg = document.getElementById('control-message');
            if (state.is_leader) {
                startBtn.disabled = false;
                controlMsg.textContent = 'Start the next auction round';
            } else {
                startBtn.disabled = true;
                controlMsg.textContent = 'Only the leader can start rounds';
            }
        }

        async function startRound() {
            try {
                const response = await fetch('/api/start-round', {
                    method: 'POST'
                });
                if (response.ok) {
                    console.log('Round started successfully');
                } else {
                    alert('Failed to start round: ' + response.statusText);
                }
            } catch (error) {
                console.error('Error starting round:', error);
                alert('Error starting round');
            }
        }

        // Connect on page load
        connect();
    </script>
</body>
</html>`
}
