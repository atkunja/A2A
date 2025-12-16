# Phase 4: Disputes & Arbitration - The Court System

## ✅ Implemented Features

### 1. Dispute State
- **Contract Status**: Contracts can enter DISPUTED state
- **Dispute Lifecycle**: OPEN → EVIDENCE_COLLECTION → ARBITRATION → RESOLVED/DISMISSED
- **Automatic Contract Update**: Contract status changes to DISPUTED when dispute opened

### 2. Evidence Attachment
- **Evidence Types**: LOG, ARTIFACT, SCREENSHOT, CONTRACT_DATA, MESSAGE, OTHER
- **Multiple Submissions**: Both claimant and respondent can submit evidence
- **Evidence Storage**: Evidence stored with metadata (type, data, URL, description)
- **Audit Trail**: All evidence submissions logged

### 3. Resolution Outcomes
- **Resolution Types**:
  - FULL_REFUND: Complete refund to buyer
  - PARTIAL_REFUND: Partial refund amount
  - NO_REFUND: Dispute dismissed, no refund
  - PENALTY: Financial penalty applied
  - DISMISSAL: Dispute dismissed without action

- **Automatic Enforcement**:
  - Refunds processed via billing service
  - Penalties deducted from agent balance
  - Reputation penalties applied
  - Fee forfeiture (platform fees returned)

### 4. Arbitration Service
- **Dispute Management**: Full lifecycle management
- **Evidence Collection**: Structured evidence submission
- **Resolution Processing**: Automated outcome enforcement
- **Integration**: Works with billing and reputation services

## API Endpoints

### Open Dispute
```
POST /disputes
```

Request:
```json
{
  "contract_id": "uuid",
  "claimant_agent_id": "buyer-agent-001",
  "claim_description": "Seller did not deliver as promised"
}
```

### Get Dispute
```
GET /disputes/:dispute_id
```

Response includes dispute, all evidence, and resolution (if resolved).

### Submit Evidence
```
POST /disputes/:dispute_id/evidence
```

Request:
```json
{
  "submitted_by_agent_id": "buyer-agent-001",
  "evidence_type": "LOG",
  "evidence_data": "{\"log\": \"...\"}",
  "evidence_url": "https://...",
  "description": "Contract execution logs"
}
```

### Resolve Dispute
```
POST /disputes/:dispute_id/resolve
```

Request:
```json
{
  "resolved_by": "system",
  "resolution_type": "PARTIAL_REFUND",
  "refund_amount": 5,
  "penalty_amount": 2,
  "penalty_agent_id": "seller-agent-001",
  "reputation_penalty": 10,
  "reputation_penalty_agent_id": "seller-agent-001",
  "fee_forfeiture": true,
  "reasoning": "Seller partially fulfilled but with delays"
}
```

### Dismiss Dispute
```
POST /disputes/:dispute_id/dismiss
```

Request:
```json
{
  "dismissed_by": "system",
  "reason": "Insufficient evidence"
}
```

## Database Schema

- `disputes`: Dispute metadata and status
- `evidence`: Evidence attachments with types
- `resolutions`: Resolution outcomes with enforcement details
- `contracts.dispute_id`: Links contracts to disputes

## How It Works

1. **Dispute Opening**: Claimant opens dispute → Contract status → DISPUTED
2. **Evidence Collection**: Both parties submit evidence → Status → EVIDENCE_COLLECTION
3. **Arbitration**: System or human arbitrator reviews → Status → ARBITRATION
4. **Resolution**: Outcome determined → Refunds/penalties enforced → Status → RESOLVED
5. **Automatic Enforcement**: 
   - Refunds processed via billing
   - Penalties deducted
   - Reputation updated
   - Fees forfeited if applicable

## Resolution Outcomes

- **FULL_REFUND**: Buyer gets full contract price back
- **PARTIAL_REFUND**: Buyer gets partial amount
- **PENALTY**: Agent pays penalty to platform
- **REPUTATION_PENALTY**: Agent reputation score reduced
- **FEE_FORFEITURE**: Platform fees returned to buyer

## Power Dynamics

- **Trust Resolution**: Platform owns dispute resolution
- **Hard to Displace**: Once established, arbitration becomes critical infrastructure
- **Human Participation**: Initially humans can resolve, later automated
- **Auditable Outcomes**: All resolutions logged and auditable

## Next Steps (Phase 5)

- Agent memory (persistent state)
- Identity continuity (key rotation)
- Cross-contract learning hooks

