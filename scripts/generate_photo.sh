#!/bin/bash

# This script generates Go and Python code from .proto files

set -e # Exit on error

echo "Generating gRPC code from proto files..."
echo ""

echo "Checking for required tools..."

# Check if protoc is installed
if ! command -v protoc &> /dev/null; then
	echo "protoc not found"
	echo "install: sudo apt-get install protobuf-compiler"
	exit 1

fi

# Check Go plugins
if ! command -v protoc-gen-go &> /dev/null; then
	echo "Installing Go protoc plugins"
	go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
    	go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
fi

echo "Tools ready"
echo ""

echo "Creating output directories..."

mkdir -p go/pkg/proto/agent
mkdir -p go/pkg/proto/node

mkdir -p python/grpc_client

echo "Directories created"
echo ""

echo "Generating Go code..."
# From agent.proto, generate:
# - go/pkg/proto/agent/agent.pb.go (message types)
# - go/pkg/proto/agent/agent_grpc.pb.go (gRPC client/server)

protoc \
  --proto_path=proto \
  --go_out=go/pkg/proto \
  --go_opt=paths=source_relative \
  --go-grpc_out=go/pkg/proto \
  --go-grpc_opt=paths=source_relative \
  proto/agent.proto

# From node.proto, generate:
# - go/pkg/proto/node/node.pb.go (message types)
# - go/pkg/proto/node/node_grpc.pb.go (gRPC client/server)

protoc \
  --proto_path=proto \
  --go_out=go/pkg/proto \
  --go_opt=paths=source_relative \
  --go-grpc_out=go/pkg/proto \
  --go-grpc_opt=paths=source_relative \
  proto/node.proto

echo "Go code generated:"
echo "   - go/pkg/proto/agent/agent.pb.go"
echo "   - go/pkg/proto/agent/agent_grpc.pb.go"
echo "   - go/pkg/proto/node/node.pb.go"
echo "   - go/pkg/proto/node/node_grpc.pb.go"
echo ""

echo "Generating Python code..."

# From agent.proto, generate:
# - python/grpc_client/agent_pb2.py (message types)
# - python/grpc_client/agent_pb2_grpc.py (gRPC client/server)

python3 -m grpc_tools.protoc \
  --proto_path=proto \
  --python_out=python/grpc_client \
  --grpc_python_out=python/grpc_client \
  proto/agent.proto

# From node.proto (we don't actually use this in Python, but generate anyway)
python3 -m grpc_tools.protoc \
  --proto_path=proto \
  --python_out=python/grpc_client \
  --grpc_python_out=python/grpc_client \
  proto/node.proto

echo "Python code generated:"
echo "   - python/grpc_client/agent_pb2.py"
echo "   - python/grpc_client/agent_pb2_grpc.py"
echo "   - python/grpc_client/node_pb2.py"
echo "   - python/grpc_client/node_pb2_grpc.py"
echo ""

echo "Fixing Python imports..."

# Create __init__.py so Python treats grpc_client as a package
touch python/grpc_client/__init__.py

echo "Python imports fixed"
echo ""

echo "From now:"
echo "   1. Build Go: cd go && go build ./cmd/node"
echo "   2. Run Python agent: python3 python/main.py --type buyer --port 50061"
echo ""
