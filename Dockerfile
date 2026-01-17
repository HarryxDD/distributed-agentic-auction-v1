# Multi-stage build for efficient image size
FROM golang:1.25-alpine AS go-builder

WORKDIR /build

# Copy Go modules first for better caching
COPY go/go.mod go/go.sum ./go/
WORKDIR /build/go
RUN go mod download

# Copy Go source code
COPY go/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -o /node ./cmd/node/main.go

# Final stage
FROM python:3.11-slim

WORKDIR /app

# Install Python dependencies
RUN pip install --no-cache-dir grpcio grpcio-tools protobuf

# Copy the Go binary
COPY --from=go-builder /node /app/node

# Copy Python agent code
COPY python/ /app/python/

# Copy proto files (for reference)
COPY proto/ /app/proto/

# Copy config templates (will be overridden by volumes)
COPY config/ /app/config/

# Create data directories
RUN mkdir -p /app/data/raft/snapshots

# Expose ports (gRPC, Raft)
EXPOSE 50051 7001

# Set environment variables
ENV PYTHONUNBUFFERED=1

# Default command (will be overridden in docker-compose)
CMD ["/app/node"]
