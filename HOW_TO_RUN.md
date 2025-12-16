# How to Run A2A Coordination Kernel

Complete step-by-step guide to run the entire system.

## Prerequisites

- ✅ Docker & Docker Compose (installed)
- ✅ Go 1.24+ (installed)
- ✅ Node.js 20+ (installed)
- ✅ protoc (installed)

## Quick Start (All-in-One)

### Step 1: Start Infrastructure Services

```bash
cd /Users/akunjadia/A2A
docker-compose -f deploy/docker-compose.yml up -d postgres redis nats
```

Wait ~5 seconds for services to be ready.

### Step 2: Initialize Database & Credits

```bash
# Initialize buyer agent with 100 credits
./scripts/init-credits.sh buyer-agent-001 100
```

### Step 3: Start Backend Services

Open **6 separate terminals** (or use a process manager):

**Terminal 1 - Identity Service:**
```bash
cd /Users/akunjadia/A2A
export DB_CONN_STR="postgres://postgres:postgres@localhost:5432/a2a?sslmode=disable"
./bin/identity
```

**Terminal 2 - Registry Service:**
```bash
cd /Users/akunjadia/A2A
export DB_CONN_STR="postgres://postgres:postgres@localhost:5432/a2a?sslmode=disable"
export REDIS_ADDR="localhost:6379"
export NATS_URL="nats://localhost:4222"
./bin/registry
```

**Terminal 3 - Audit Service:**
```bash
cd /Users/akunjadia/A2A
export DB_CONN_STR="postgres://postgres:postgres@localhost:5432/a2a?sslmode=disable"
./bin/audit
```

**Terminal 4 - Contracts Service:**
```bash
cd /Users/akunjadia/A2A
export DB_CONN_STR="postgres://postgres:postgres@localhost:5432/a2a?sslmode=disable"
export AUDIT_ADDR="localhost:50055"
export REPUTATION_ADDR="localhost:50056"
./bin/contracts
```

**Terminal 5 - Billing Service:**
```bash
cd /Users/akunjadia/A2A
export DB_CONN_STR="postgres://postgres:postgres@localhost:5432/a2a?sslmode=disable"
export AUDIT_ADDR="localhost:50055"
./bin/billing
```

**Terminal 6 - Gateway (HTTP API):**
```bash
cd /Users/akunjadia/A2A
export IDENTITY_ADDR="localhost:50051"
export REGISTRY_ADDR="localhost:50052"
export CONTRACTS_ADDR="localhost:50053"
export BILLING_ADDR="localhost:50054"
export AUDIT_ADDR="localhost:50055"
export REDIS_ADDR="localhost:6379"
./bin/gateway
```

The gateway will be available at `http://localhost:8080`

### Step 4: Build TypeScript Agents (if not already built)

```bash
# Build SDK
cd /Users/akunjadia/A2A/sdk/ts-agent-sdk
npm install
npm run build

# Build Seller Agent
cd /Users/akunjadia/A2A/agents/seller-agent
npm install
npm run build

# Build Buyer Agent
cd /Users/akunjadia/A2A/agents/buyer-agent
npm install
npm run build
```

### Step 5: Run Demo Agents

**Terminal 7 - Seller Agent:**
```bash
cd /Users/akunjadia/A2A/agents/seller-agent
npm start
```

**Terminal 8 - Buyer Agent:**
```bash
cd /Users/akunjadia/A2A/agents/buyer-agent
npm start
```

## What Happens

1. **Seller Agent** registers `text_summarizer` capability (10 credits)
2. **Buyer Agent** discovers the capability
3. **Buyer** makes a contract offer
4. **Seller** auto-accepts the contract
5. **Seller** fulfills the contract
6. **Credits transfer** automatically:
   - Buyer: -10 credits
   - Seller: +9.5 credits (should be, currently +10)
   - Platform: +0.5 credits (5% fee)

## Verify Everything is Working

```bash
# Check capabilities
curl http://localhost:8080/capabilities

# Check buyer balance
curl http://localhost:8080/billing/balance/buyer-agent-001

# Check seller balance
curl http://localhost:8080/billing/balance/seller-agent-001

# Check contracts (via database)
docker exec -i deploy-postgres-1 psql -U postgres -d a2a -c "SELECT contract_id, status, price_credits FROM contracts ORDER BY created_at DESC LIMIT 5;"
```

## Using Docker Compose (Alternative)

Instead of running services manually, you can use Docker Compose:

```bash
# Start all services in Docker
docker-compose -f deploy/docker-compose.yml up
```

This will start all backend services in containers.

## Troubleshooting

**Services won't start?**
- Check PostgreSQL: `docker ps | grep postgres`
- Check ports: `lsof -i :8080` (gateway), `lsof -i :50051` (identity), etc.
- Check logs: Services output to stdout

**Agents can't connect?**
- Verify gateway is running: `curl http://localhost:8080/capabilities`
- Check NATS: `docker ps | grep nats`
- Check agent logs for errors

**No credits?**
- Run: `./scripts/init-credits.sh buyer-agent-001 100`
- Or manually: `docker exec -i deploy-postgres-1 psql -U postgres -d a2a -c "UPDATE agent_balances SET balance = 100 WHERE agent_id = 'buyer-agent-001';"`

**Database schema not initialized?**
- Services auto-initialize schema on first run
- Check: `docker exec -i deploy-postgres-1 psql -U postgres -d a2a -c "\dt"`

## Stopping Everything

```bash
# Stop infrastructure
docker-compose -f deploy/docker-compose.yml down

# Stop backend services (Ctrl+C in each terminal, or):
pkill -f "./bin/(identity|registry|audit|contracts|billing|gateway)"

# Stop agents (Ctrl+C in each terminal, or):
pkill -f "node.*agent"
```

## Next Steps

- Build your own agents using the TypeScript SDK
- Add more capabilities
- Explore the API endpoints
- View the console UI: `cd console && npm run dev` (then open http://localhost:3000)

