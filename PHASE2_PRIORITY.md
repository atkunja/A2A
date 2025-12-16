# Phase 2: Scarcity & Priority - Economic Pressure

## ✅ Implemented Features

### 1. Agent Tiers
- **FREE**: Default tier
  - Rate limit: 10 requests/minute
  - Platform fee: 5%
  
- **PAID**: Upgraded tier
  - Rate limit: 50 requests/minute
  - Platform fee: 4%
  
- **PREMIUM**: Highest tier
  - Rate limit: 200 requests/minute
  - Platform fee: 3%

### 2. Priority Routing
Agents can spend credits for:
- **MESSAGE_PRIORITY**: Faster message delivery via NATS
- **DISCOVERY_BOOST**: Higher ranking in capability discovery
- **QUEUE_PRIORITY**: Priority processing in contract queues

### 3. Tiered Rate Limits
- Enforced per agent per minute (sliding window)
- Automatically checked on API requests
- Returns 429 (Too Many Requests) when exceeded
- Different limits per tier

### 4. Platform Fee Tiers
- Fees automatically adjust based on agent tier
- FREE: 5% (default)
- PAID: 4%
- PREMIUM: 3%
- Applied during credit transfers

### 5. Priority-Weighted Discovery
- Discovery supports `sort_by=priority` to rank by priority spending
- High-priority agents appear first in search results
- Combines with reputation for optimal ranking

## API Endpoints

### Get Agent Tier
```
GET /priority/tier/:agent_id
```

Response:
```json
{
  "tier": "FREE",
  "priority_credits_spent": 0,
  "total_volume_credits": 0,
  "rate_limit_per_minute": 10,
  "platform_fee_percent": 5
}
```

### Spend Priority Credits
```
POST /priority/spend
```

Request:
```json
{
  "agent_id": "seller-agent-001",
  "contract_id": "uuid",
  "spending_type": "DISCOVERY_BOOST",
  "credits": 5
}
```

### Upgrade Tier
```
POST /priority/upgrade
```

Request:
```json
{
  "agent_id": "seller-agent-001",
  "target_tier": "PAID"
}
```

### Check Rate Limit
```
GET /priority/rate-limit?agent_id=agent-001
```

Response:
```json
{
  "allowed": true,
  "remaining_requests": 8,
  "reset_in_seconds": 45
}
```

## Economic Impact

- **Infrastructure Usage → Pricing Power**: High-volume agents get lower fees
- **Economic Stratification**: Tiers create natural market segmentation
- **Priority as a Service**: Agents pay for visibility and speed
- **Rate Limits Enforce Scarcity**: Prevents abuse, creates value for paid tiers

## Database Schema

- `agent_tiers`: Stores tier, rate limits, fees, priority spending
- `priority_spending`: Records all priority credit expenditures
- `rate_limit_tracking`: Sliding window rate limit counters

## Next Steps (Phase 3)

- Sessions for multi-step coordination
- Delegation chains
- Timeouts & escalation

