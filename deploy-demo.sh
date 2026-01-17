#!/bin/bash

set -e

echo "🐳 Agentic Auction - Docker Deployment Test"
echo "=============================================="
echo ""

# Check prerequisites
echo "📋 Checking prerequisites..."
if ! command -v docker &> /dev/null; then
    echo "Docker not found. Please install Docker."
    exit 1
fi

if ! command -v docker-compose &> /dev/null; then
    echo "Docker Compose not found. Please install Docker Compose."
    exit 1
fi

echo "Docker and Docker Compose found"
echo ""

# Check API key
if [ ! -f .env ]; then
    echo "No .env file found. Creating from template..."
    cp .env.example .env
    echo "Please edit .env and add your GOOGLE_API_KEY"
    echo "   Then run this script again."
    exit 1
fi

if grep -q "your-api-key-here" .env; then
    echo "  Please update .env with your actual GOOGLE_API_KEY"
    exit 1
fi

echo "API key configured"
echo ""

# Clean previous data
echo "Cleaning previous data..."
rm -rf data/node*/raft/* 2>/dev/null || true
mkdir -p data/node{1,2,3}/raft/snapshots
echo "Data directories ready"
echo ""

# Build images
echo "Building Docker images..."
docker-compose build
echo "Images built successfully"
echo ""

# Start services
echo "Starting auction system..."
docker-compose up -d
echo "All nodes started"
echo ""

# Wait for initialization
echo "Waiting for nodes to initialize (10 seconds)..."
sleep 10
echo ""

# Show status
echo "Node Status:"
docker-compose ps
echo ""

echo "Deployment successful!"
echo ""
echo "View logs:"
echo "   docker logs -f auction-node-1  # Buyer/Leader"
echo "   docker logs -f auction-node-2  # Seller"
echo "   docker logs -f auction-node-3  # Seller"
echo ""
echo "Advance rounds (from another terminal):"
echo "   docker attach auction-node-1"
echo "   Press ENTER to advance, then Ctrl+P Ctrl+Q to detach"
echo ""
echo "Stop demo:"
echo "   docker-compose down"
