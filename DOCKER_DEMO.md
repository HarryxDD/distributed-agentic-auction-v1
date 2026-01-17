# Agentic Auction System - Docker Deployment

## 🚀 Quick Start for Demo

### Prerequisites
- Docker & Docker Compose installed
- Gemini API key

### Setup (One-time)

1. **Set your API key:**
   ```bash
   echo "GOOGLE_API_KEY=your-actual-api-key-here" > .env
   ```

2. **Build the Docker images:**
   ```bash
   docker-compose build
   ```

### Running the Demo

1. **Start all 3 nodes:**
   ```bash
   docker-compose up
   ```

2. **Open the web dashboards:**
   - Node-1 (Leader/Buyer): http://localhost:8081
   - Node-2 (Seller): http://localhost:8082
   - Node-3 (Seller): http://localhost:8083

3. **Control the auction:**
   - Open Node-1's dashboard (http://localhost:8081)
   - Click the **"🚀 START AUCTION ROUND"** button
   - Watch real-time bidding across all dashboards
   - See trades execute instantly!

4. **Or watch terminal logs:**
docker logs -f auction-node-1

# Watch node-2 (seller)
docker logs -f auction-node-2

# Watch node-3 (seller)
docker logs -f auction-node-3
```

### Demo Features to Highlight

✅ **Web Dashboard** - Beautiful real-time visualization of the entire auction  
✅ **One-Click Control** - Start rounds with a button (leader only)  
✅ **Live Market Data** - See bids, trades, prices update in real-time  
✅ **Multi-Node View** - Open all 3 dashboards side-by-side  
✅ **Distributed Consensus** - Raft algorithm ensures consistency  
✅ **AI-Powered Bidding** - Gemini generates intelligent bid decisions  
✅ **Double Auction** - McAfee mechanism for efficient market clearing  
✅ **Real-time Trading** - Buyers and sellers execute GPU time trades  
✅ **Economic Incentives** - Profit maximization drives agent behavior

### Dashboard Features

**Node Status Card:**
- Leader/Follower badge
- Buyer/Seller role
- Current round number
- Connected peers count

**Resources Card:**
- Token balance (updates after trades)
- GPU availability
- Battery level
- Energy costs

**Last Bid Card:**
- AI-generated bid price
- Buy/Sell type
- Quantity offered
- Gemini's reasoning (shows AI decision-making!)

**Market History:**
- Live price chart
- Last 20 clearing prices
- Visual trend analysis

**Last Auction Results:**
- Total bids collected
- Buyer vs seller breakdown
- Trades executed
- Trade volume

**Control Panel:**
- Start round button (leader only)
- Disabled for followers (shows distributed control)

### Stopping the Demo

```bash
# Stop all nodes, dashboards connect
2. **Open all 3 dashboards** - Split screen showing Node-1, Node-2, Node-3
3. **Explain the setup** - Node-1 needs GPU (2 tasks), Node-2/3 have spare GPU
4. **Click "Start Round" on Node-1** - Show Gemini generating bids across all dashboards
5. **Highlight the AI reasoning** - Point out the "reasoning" field in each bid
6. **Show the trade execution** - McAfee auction clears, resources update instantly
7. **Run multiple rounds** - Demonstrate learning from market history (price chart)
8. **Show distributed control** - Try clicking button on Node-2 (disabled - only leader can start)
9. **Demonstrate consensus** - All nodes stay synchronized through Raft

**Key Points to Mention:**
- **Real distributed system** - Not a simulation, actual consensus protocol
- **AI agents** - Each node uses Gemini API for intelligent decision-making  
- **Economic mechanism** - McAfee double auction is theoretically optimal
- **Production-ready** - Containerized, configurable, scalable architecture
```

### Troubleshooting

**Problem:** Nodes can't connect  
**Solution:** Check `docker-compose logs` - wait for all nodes to start

**Problem:** No bids generated  
**Solution:** Verify `.env` has valid `GOOGLE_API_KEY`

**Problem:** Raft errors  
**Solution:** Clean data: `docker-compose down -v && rm -rf data/*/raft/*`

### Architecture for Demo Presentation

```
┌─────────────┐         ┌─────────────┐         ┌─────────────┐
│   Node-1    │◄───────►│   Node-2    │◄───────►│   Node-3    │
│   (Buyer)   │  Raft   │  (Seller)   │  Raft   │  (Seller)   │
│   Leader    │Consensus│  Follower   │Consensus│  Follower   │
└──────┬──────┘         └──────┬──────┘         └──────┬──────┘
       │                       │                       │
       │                       │                       │
       └───────────────┬───────┴───────────────────────┘
                       │
                  ┌────▼────┐
                  │  Gemini │
                  │   API   │
                  └─────────┘
```

### Demo Script for Professor

1. **Show the startup** - All nodes initialize and elect leader
2. **Explain the roles** - Node-1 needs GPU, Node-2/3 have spare GPU
3. **Run first round** - Show Gemini prompts and bid decisions
4. **Highlight the trade** - McAfee auction clears at fair price
5. **Show resource updates** - Node-1 gets GPU, Node-2/3 get tokens
6. **Multiple rounds** - Demonstrate learning from market history
