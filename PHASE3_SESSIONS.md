# Phase 3: Long-Running Coordination - Sessions & Delegation

## ✅ Implemented Features

### 1. Sessions (Multi-Step Coordination)
- **Session Management**: Agents can create sessions with shared state
- **Shared State**: JSON state accessible to all participants
- **Participants**: Multiple agents can join a session
- **Status Tracking**: ACTIVE → COMPLETED/TIMEOUT/CANCELLED

### 2. Delegation Chains
- **Nested Delegation**: Agent A → Agent B → Agent C
- **Delegation Status**: PENDING → ACCEPTED → FULFILLED/REJECTED/TIMEOUT
- **Contract Integration**: Delegations can reference contracts
- **Automatic Participation**: Delegates automatically join session

### 3. Timeouts & Escalation
- **Deadline Tracking**: Sessions, delegations, and contracts can have deadlines
- **Automatic Processing**: Background worker checks timeouts every 30 seconds
- **Action Types**: 
  - PENALTY: Apply penalty to delegation
  - CANCELLATION: Cancel session/contract
  - DISPUTE: Trigger dispute state
- **Timeout Events**: All timeouts logged in `timeout_events` table

## API Endpoints

### Create Session
```
POST /sessions
```

Request:
```json
{
  "initiator_agent_id": "agent-001",
  "shared_state_json": "{\"step\": 1, \"data\": \"...\"}",
  "deadline_at": 1234567890
}
```

### Get Session
```
GET /sessions/:session_id
```

### Update Session State
```
POST /sessions/:session_id/state
```

Request:
```json
{
  "agent_id": "agent-001",
  "shared_state_json": "{\"step\": 2, \"data\": \"...\"}"
}
```

### Add Participant
```
POST /sessions/:session_id/participant
```

Request:
```json
{
  "agent_id": "agent-002",
  "role": "PARTICIPANT"
}
```

### Delegate
```
POST /sessions/delegate
```

Request:
```json
{
  "session_id": "uuid",
  "delegator_agent_id": "agent-001",
  "delegate_agent_id": "agent-002",
  "contract_id": "uuid",
  "parent_delegation_id": "uuid",
  "deadline_at": 1234567890
}
```

### Accept Delegation
```
POST /sessions/delegations/:delegation_id/accept
```

### Fulfill Delegation
```
POST /sessions/delegations/:delegation_id/fulfill
```

Request:
```json
{
  "agent_id": "agent-002",
  "result_json": "{\"result\": \"...\"}"
}
```

### Complete Session
```
POST /sessions/:session_id/complete
```

## Database Schema

- `sessions`: Session metadata and shared state
- `session_participants`: Agents involved in sessions
- `delegations`: Delegation chains with parent references
- `timeout_events`: Deadline tracking with action types

## How It Works

1. **Session Creation**: Initiator creates session with shared state
2. **Delegation**: Agent delegates work to another agent (can be nested)
3. **State Updates**: Participants update shared state
4. **Timeout Processing**: Background worker processes expired deadlines
5. **Completion**: Session marked complete when work is done

## Use Cases

- **Multi-Agent Workflows**: Coordinate complex tasks across agents
- **Subtask Delegation**: Break work into smaller pieces
- **State Sharing**: Maintain context across multiple steps
- **Deadline Management**: Automatic escalation on timeouts

## Next Steps (Phase 4)

- Dispute state for contracts
- Evidence attachment
- Resolution outcomes (partial refunds, reputation penalties)

