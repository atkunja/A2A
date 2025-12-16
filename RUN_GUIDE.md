# How to Run A2A Coordination Kernel

## Quick Start (Step-by-Step)

### Prerequisites Status
- ✅ Docker & Docker Compose: Installed
- ✅ Node.js & npm: Installed
- ❌ Go: Not installed (needed for backend services)
- ❓ protoc: Check with `protoc --version`

---

## Option 1: Full Setup (Requires Go)

### Step 1: Install Go (if not installed)
```bash
# macOS
brew install go

# Or download from https://golang.org/dl/
# Then verify:
go version
```

### Step 2: Start Infrastructure Services
```bash
# Start PostgreSQL, Redis, and NATS
docker-compose -f deploy/docker-compose.yml up -d postgres redis nats

# Wait for services to be ready
sleep 5
```

### Step 3: Setup Go Services
```bash
# Install Go dependencies
go mod download

# Generate protocol buffers (if protoc is installed)
make proto

# Build all services
make build
```

### Step 4: Initialize Database & Credits
```bash
# Initialize buyer credits
./scripts/init-credits.sh buyer-agent-001 100
```

### Step 5: Start Backend Services

**Option A: Using Docker Compose (Recommended)**
```bash
# Start all services in Docker
docker-compose -f deploy/docker-compose.yml up
```

**Option B: Run Services Manually (in separate terminals)**
```bash
# Terminal 1: Identity Service
./bin/identity

# Terminal 2: Registry Service
./bin/registry

# Terminal 3: Audit Service
./bin/audit

# Terminal 4: Contracts Service
./bin/contracts

# Terminal 5: Billing Service
./bin/billing

# Terminal 6: Gateway (HTTP API on port 8080)
./bin/gateway
```

### Step 6: Build and Run Agents

**Seller Agent:**
```bash
cd sdk/ts-agent-sdk
npm install
npm run build

cd ../../agents/seller-agent
npm install
npm run build
npm start
```

**Buyer Agent (in another terminal):**
```bash
cd agents/buyer-agent
npm install
npm run build
npm start
```

### Step 7: View Console UI
```bash
cd console
npm install
npm run dev
```

Open http://localhost:3000 in your browser.

---

## Option 2: Quick Test (TypeScript Only - No Go Services)

If you just want to test the TypeScript SDK and agents (without the full backend):

### Step 1: Build SDK
```bash
cd sdk/ts-agent-sdk
npm install
npm run build
```

### Step 2: Build Agents
```bash
# Seller Agent
cd ../../agents/seller-agent
npm install
npm run build

# Buyer Agent
cd ../buyer-agent
npm install
npm run build
```

**Note:** The agents will fail to connect without the backend services running.

---

## Current Status

✅ **Completed:**
- All Node.js/TypeScript dependencies installed
- SDK built successfully
- All TypeScript files error-free

❌ **Missing:**
- Go installation (required for backend services)
- Backend services not running
- Infrastructure (PostgreSQL, Redis, NATS) not started

---

## Next Steps

1. **Install Go** (if you want to run the full system):
   ```bash
   brew install go  # macOS
   # or download from https://golang.org/dl/
   ```

2. **Start Infrastructure:**
   ```bash
   docker-compose -f deploy/docker-compose.yml up -d postgres redis nats
   ```

3. **Build and Start Services:**
   ```bash
   go mod download
   make proto  # if protoc is installed
   make build
   ./bin/gateway  # and other services
   ```

4. **Run the Demo:**
   - Start seller agent
   - Start buyer agent
   - Watch the contract flow happen!

---

## Verify Everything is Running

```bash
# Check infrastructure
docker ps

# Check gateway
curl http://localhost:8080/capabilities

# Check buyer balance
curl http://localhost:8080/billing/balance/buyer-agent-001
```

---

## Troubleshooting

**Services won't start?**
- Check PostgreSQL: `docker ps | grep postgres`
- Check ports: `lsof -i :8080`
- Check logs: `docker-compose -f deploy/docker-compose.yml logs`

**Agents can't connect?**
- Verify gateway is running: `curl http://localhost:8080/capabilities`
- Check NATS: `docker ps | grep nats`

**No credits?**
- Run: `./scripts/init-credits.sh buyer-agent-001 100`

