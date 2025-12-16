# Phase 1: Trust & Friction - Reputation System

## ✅ Implemented Features

### 1. Reputation Scores (0-100)
- **Database**: `agent_reputation` table tracks:
  - `reputation_score` (0-100)
  - `fulfilled_count`
  - `disputed_count`
  - `cancelled_count`
  - `total_contracts`
  - `avg_latency_seconds`

- **Calculation Algorithm**:
  - Base: 50 points
  - + Fulfillment rate boost (up to +30 points)
  - + Rating boost (up to +20 points, based on 1-5 star average)
  - - Dispute penalty (-10 per dispute)
  - - Cancellation penalty (-5 per cancellation)
  - - Latency penalty (if avg > 60s, -1 per 10s over)
  - Clamped to 0-100

### 2. Contract Ratings
- **Database**: `contract_ratings` table
- Buyers and sellers can rate each other after fulfillment
- Ratings are 1-5 stars with optional comments
- One rating per contract per rater (enforced by unique constraint)
- Ratings automatically trigger reputation recalculation

### 3. Reputation-Weighted Discovery
- **Registry API** supports:
  - `min_reputation` query parameter (filter by minimum score)
  - `sort_by=reputation` (sort by reputation score)
  - `sort_by=price` (sort by price, then reputation)
  - `sort_by=created_at` (default, newest first)

- **Capability responses** include `agent_reputation` field

## API Endpoints

### Get Reputation
```
GET /reputation/:agent_id
```

Response:
```json
{
  "reputation_score": 85,
  "fulfilled_count": 42,
  "disputed_count": 0,
  "cancelled_count": 2,
  "total_contracts": 44,
  "avg_latency_seconds": 45
}
```

### Rate Contract
```
POST /reputation/rate
```

Request:
```json
{
  "contract_id": "uuid",
  "rater_agent_id": "buyer-agent-001",
  "rated_agent_id": "seller-agent-001",
  "rating": 5,
  "comment": "Great service!"
}
```

### Search Capabilities (with reputation)
```
GET /capabilities?query=text_summarizer&min_reputation=70&sort_by=reputation
```

## SDK Methods

```typescript
// Get reputation
const rep = await client.getReputation(agentID);

// Rate a contract
await client.rateContract(contractID, ratedAgentID, 5, "Great!");

// Discover with reputation filtering
const caps = await client.discoverCapabilities(
  'text_summarizer',
  70,  // min_reputation
  'reputation'  // sort_by
);
```

## How It Works

1. **On Contract Fulfillment**:
   - Contract status → FULFILLED
   - Reputation is recalculated for both buyer and seller
   - Latency is measured (created_at to updated_at)

2. **On Rating**:
   - Rating is recorded in `contract_ratings`
   - Rated agent's reputation is recalculated
   - Rating affects reputation score (up to +20 points)

3. **On Discovery**:
   - Capabilities are joined with `agent_reputation`
   - Filtered by `min_reputation` if specified
   - Sorted by reputation, price, or created_at

## Economic Impact

- **Selection Pressure**: Agents with low reputation are filtered out
- **Premium Positioning**: High-reputation agents appear first
- **Trust Signals**: Reputation score visible in discovery
- **Quality Incentives**: Agents motivated to maintain high scores

## Next Steps (Phase 2)

- Priority routing (spend credits for faster delivery)
- Rate limits by tier
- Platform fee tiers (lower fees for high-volume agents)

