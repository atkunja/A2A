#!/bin/bash

set -e

echo "🚀 Setting up A2A Coordination Kernel..."

# Check prerequisites
command -v docker >/dev/null 2>&1 || { echo "❌ Docker is required but not installed. Aborting." >&2; exit 1; }
command -v docker-compose >/dev/null 2>&1 || { echo "❌ Docker Compose is required but not installed. Aborting." >&2; exit 1; }
command -v go >/dev/null 2>&1 || { echo "❌ Go is required but not installed. Aborting." >&2; exit 1; }
command -v protoc >/dev/null 2>&1 || { echo "⚠️  protoc not found. Proto generation will fail." >&2; }

echo "✅ Prerequisites checked"

# Start infrastructure
echo "📦 Starting infrastructure services..."
docker-compose -f deploy/docker-compose.yml up -d postgres redis nats

echo "⏳ Waiting for services to be ready..."
sleep 5

# Initialize Go modules
echo "📥 Installing Go dependencies..."
go mod download

# Generate proto files if protoc is available
if command -v protoc >/dev/null 2>&1; then
    echo "🔧 Generating protocol buffers..."
    go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
    go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
    make proto || echo "⚠️  Proto generation failed - you may need to install protoc"
else
    echo "⚠️  Skipping proto generation (protoc not found)"
fi

# Build services
echo "🔨 Building services..."
make build || echo "⚠️  Build failed - check Go setup"

# Initialize buyer credits
echo "💳 Initializing buyer credits..."
./scripts/init-credits.sh buyer-agent-001 100

echo ""
echo "✅ Setup complete!"
echo ""
echo "Next steps:"
echo "  1. Start services: ./bin/gateway (and other services)"
echo "  2. Build SDK: cd sdk/ts-agent-sdk && npm install && npm run build"
echo "  3. Run seller agent: cd agents/seller-agent && npm install && npm run build && npm start"
echo "  4. Run buyer agent: cd agents/buyer-agent && npm install && npm run build && npm start"
echo "  5. View console: cd console && npm install && npm run dev"

