#!/bin/bash

# Initialize buyer agent with credits
# Usage: ./scripts/init-credits.sh [agent_id] [amount]

AGENT_ID=${1:-buyer-agent-001}
AMOUNT=${2:-100}

echo "Initializing credits for $AGENT_ID: $AMOUNT credits"

# Check if using Docker
if docker ps | grep -q postgres; then
    CONTAINER_NAME=$(docker ps --format "{{.Names}}" | grep postgres | head -1)
    docker exec -i $CONTAINER_NAME psql -U postgres -d a2a <<EOF
-- Create agent if it doesn't exist (required for foreign key)
INSERT INTO agents (agent_id, public_key, created_at) 
VALUES ('$AGENT_ID', 'placeholder-key-will-be-updated', EXTRACT(EPOCH FROM NOW()))
ON CONFLICT (agent_id) DO NOTHING;

-- Initialize credits
INSERT INTO agent_balances (agent_id, balance, updated_at) 
VALUES ('$AGENT_ID', $AMOUNT, EXTRACT(EPOCH FROM NOW()))
ON CONFLICT (agent_id) DO UPDATE SET balance = $AMOUNT;
EOF
else
    echo "PostgreSQL container not found. Please run:"
    echo "  docker-compose -f deploy/docker-compose.yml up -d postgres"
    exit 1
fi

echo "✅ Credits initialized"

