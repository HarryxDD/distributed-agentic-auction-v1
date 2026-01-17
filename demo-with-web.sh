#!/bin/bash

echo "🔄 Rebuilding with Web Dashboard..."

# Clean old data
rm -rf data/node*/raft/*.db

# Rebuild Docker images
docker-compose build

echo ""
echo "✅ Build complete!"
echo ""
echo "🚀 Starting auction system..."
docker-compose up -d

echo ""
echo "⏳ Waiting for nodes to initialize..."
sleep 8

echo ""
echo "🌐 Web Dashboards:"
echo "   Node-1 (Leader/Buyer):  http://localhost:8081"
echo "   Node-2 (Seller):        http://localhost:8082"
echo "   Node-3 (Seller):        http://localhost:8083"
echo ""
echo "📺 Or view logs:"
echo "   docker-compose logs -f"
echo ""
echo "🎮 Click 'Start Auction Round' on Node-1 dashboard to begin!"
