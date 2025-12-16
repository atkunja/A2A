# A2A: Agent-to-Agent Coordination Kernel

A minimal, monetizable kernel for autonomous agent coordination with capability discovery, contract negotiation, execution, and credits-based settlement.

## Architecture

This system implements exactly these primitives:

- **Agent Identity**: Cryptographic (Ed25519), persistent
- **Capability Discovery**: Registry for agent capabilities
- **Agent-to-Agent Messaging**: NATS JetStream with signed envelopes
- **Contracts**: Deterministic state machine (DRAFT → OFFERED → ACCEPTED → EXECUTING → FULFILLED)
- **Credits-Based Settlement**: With 5% platform fee
- **Append-Only Audit Trail**: Enforced at database level

## Tech Stack

- **Backend**: Go (gRPC services + HTTP/JSON gateway)
- **Messaging**: NATS JetStream
- **Database**: PostgreSQL
- **Cache/Replay Protection**: Redis
- **Agent SDK**: TypeScript
- **Console UI**: Next.js (minimal)

## Quick Start

### Prerequisites

- Docker & Docker Compose
- Go 1.21+
- Node.js 18+ (for agents and console)
- Protocol Buffers compiler (`protoc`)

### 1. Start Infrastructure

```bash
# Start PostgreSQL, Redis, and NATS
docker-compose -f deploy/docker-compose.yml up -d postgres redis nats

# Wait for services to be ready
sleep 5
```

### 2. Generate Protocol Buffers

```bash
# Install protoc and Go plugins if needed
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

# Generate proto code
make proto
```

### 3. Build and Start Services

```bash
# Build all services
make build

# Start services (in separate terminals or use a process manager)
./bin/identity &
./bin/registry &
./bin/audit &
./bin/contracts &
./bin/billing &
./bin/gateway &
```

Or use Docker Compose for all services:

```bash
docker-compose -f deploy/docker-compose.yml up
```

### 4. Initialize Buyer Credits

The buyer agent needs initial credits. You can do this via SQL:

```bash
docker exec -it a2a-postgres-1 psql -U postgres -d a2a

# In psql:
INSERT INTO agent_balances (agent_id, balance, updated_at) 
VALUES ('buyer-agent-001', 100, EXTRACT(EPOCH FROM NOW()))
ON CONFLICT (agent_id) DO UPDATE SET balance = 100;
```

### 5. Build and Run Demo Agents

```bash
# Build SDK
cd sdk/ts-agent-sdk
npm install
npm run build

# Build seller agent
cd ../../agents/seller-agent
npm install
npm run build
npm start

# In another terminal, build and run buyer agent
cd agents/buyer-agent
npm install
npm run build
npm start
```

### 6. View Console UI

```bash
cd console
npm install
npm run dev
```

Open http://localhost:3000

## Demo Flow

1. **Seller Agent** starts and registers:
   - Agent identity
   - Capability: `text_summarizer` (10 credits)

2. **Buyer Agent** starts and:
   - Registers identity
   - Discovers `text_summarizer` capability
   - Makes contract offer
   - Waits for acceptance and fulfillment

3. **Contract Lifecycle**:
   - OFFERED → ACCEPTED → EXECUTING → FULFILLED
   - Credits transfer: Buyer pays 10 credits, Seller receives 9.5 credits, Platform takes 0.5 credits (5%)

4. **Audit Trail**: All events logged with append-only enforcement

## API Endpoints

### Gateway (HTTP/JSON on port 8080)

**Agents:**
- `POST /agents/register` - Register agent

**Capabilities:**
- `POST /capabilities` - Register capability
- `GET /capabilities?query=` - Search capabilities
- `GET /capabilities/:id` - Get capability

**Contracts:**
- `POST /contracts/offer` - Offer contract
- `POST /contracts/:id/accept` - Accept contract
- `POST /contracts/:id/reject` - Reject contract
- `POST /contracts/:id/fulfill` - Fulfill contract
- `GET /contracts/:id` - Get contract

**Billing:**
- `GET /billing/balance/:agent_id` - Get balance
- `GET /billing/usage/:agent_id` - Get usage

**Audit:**
- `GET /audit?entity_type=&entity_id=` - Query audit events

## Contract State Machine

```
DRAFT → OFFERED → ACCEPTED → EXECUTING → FULFILLED
                ↘ REJECTED
```

All transitions are validated server-side. Invalid transitions return an error.

## Billing & Monetization

- Agents have credit balances
- Buyer must have sufficient credits before contract acceptance
- On fulfillment:
  - Credits transfer: Buyer → Seller (minus platform fee)
  - Platform fee: 5% of contract price
  - Fee recorded in `platform_fees` table
- All transactions are idempotent (via idempotency keys)

## Security

- **Ed25519 signatures** on all agent messages
- **Replay protection** via Redis (nonce tracking with TTL)
- **Append-only audit log** enforced by database trigger
- **Signature verification** on every message

## Project Structure

```
/proto              - Protocol Buffer definitions
/control-plane
  /identity         - Agent identity service
  /registry         - Capability registry
  /contracts        - Contract state machine
  /billing          - Credits ledger
  /audit            - Audit logging
  /gateway          - HTTP/JSON API gateway
  /shared           - Shared utilities
/sdk
  /ts-agent-sdk     - TypeScript SDK for agents
/agents
  /buyer-agent      - Demo buyer agent
  /seller-agent     - Demo seller agent
/console            - Next.js console UI
/deploy             - Docker Compose configs
```

## Development

### Running Tests

```bash
make test
```

### Local Development

For local development without Docker:

1. Start PostgreSQL, Redis, and NATS locally
2. Set environment variables:
   ```bash
   export DB_CONN_STR="postgres://user:pass@localhost:5432/a2a?sslmode=disable"
   export REDIS_ADDR="localhost:6379"
   export NATS_URL="nats://localhost:4222"
   ```
3. Run services: `make build && ./bin/gateway` (etc.)

## Economic Loop

1. **Agents register** capabilities with prices
2. **Buyers discover** capabilities via registry
3. **Contracts are offered** with price negotiation
4. **Sellers accept** (if buyer has sufficient credits)
5. **Work is executed** and contract fulfilled
6. **Credits transfer** automatically:
   - Buyer debited full amount
   - Seller credited (amount - 5% fee)
   - Platform fee recorded
7. **Audit trail** captures every step

## Next Steps

After this kernel is proven:

- Identify first external builders
- Design pricing model that won't cap upside
- Decide when (and if) to open the protocol

## License

MIT

