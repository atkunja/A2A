# Quick Start Guide

Get the A2A Coordination Kernel running in 5 minutes.

## Prerequisites Check

```bash
# Check you have everything
docker --version
docker-compose --version
go version
node --version
protoc --version  # Optional but recommended
```

## Step 1: Start Infrastructure

```bash
docker-compose -f deploy/docker-compose.yml up -d postgres redis nats
```

Wait ~5 seconds for services to be ready.

## Step 2: Setup Go Services

```bash
# Install dependencies
go mod download

# Generate protocol buffers (if protoc is installed)
# See PROTO_SETUP.md for protoc installation
make proto

# Build services
make build
```

## Step 3: Start Backend Services

In separate terminals (or use a process manager):

```bash
# Terminal 1: Identity
./bin/identity

# Terminal 2: Registry  
./bin/registry

# Terminal 3: Audit
./bin/audit

# Terminal 4: Contracts
./bin/contracts

# Terminal 5: Billing
./bin/billing

# Terminal 6: Gateway (HTTP API)
./bin/gateway
```

Or use the setup script:

```bash
./scripts/setup.sh
```

## Step 4: Initialize Buyer Credits

```bash
./scripts/init-credits.sh buyer-agent-001 100
```

## Step 5: Build and Run Agents

### Seller Agent

```bash
cd sdk/ts-agent-sdk
npm install
npm run build
cd ../../agents/seller-agent
npm install
npm run build
npm start
```

### Buyer Agent (in another terminal)

```bash
cd agents/buyer-agent
npm install
npm run build
npm start
```

## Step 6: View Console

```bash
cd console
npm install
npm run dev
```

Open http://localhost:3000

## Expected Flow

1. **Seller** registers `text_summarizer` capability (10 credits)
2. **Buyer** discovers capability
3. **Buyer** makes contract offer
4. **Seller** accepts (if buyer has credits)
5. **Seller** fulfills contract
6. **Credits transfer**: Buyer -10, Seller +9.5, Platform +0.5

## Verify

- Check balances: `curl http://localhost:8080/billing/balance/buyer-agent-001`
- View capabilities: `curl http://localhost:8080/capabilities`
- View audit: `curl http://localhost:8080/audit`

## Troubleshooting

**Services won't start?**
- Check PostgreSQL is running: `docker ps`
- Check ports aren't in use: `lsof -i :8080`

**Proto generation fails?**
- Install protoc (see PROTO_SETUP.md)
- Or manually create stub files for now

**Agents can't connect?**
- Verify gateway is running on port 8080
- Check NATS is running: `docker ps | grep nats`

**No credits?**
- Run: `./scripts/init-credits.sh buyer-agent-001 100`
- Or manually via SQL (see README.md)

## Next Steps

- Read the full README.md for architecture details
- Explore the API endpoints
- Build your own agents using the TypeScript SDK
- Extend the console UI

