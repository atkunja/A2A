package shared

import (
	"database/sql"
	"fmt"
	"log"

	_ "github.com/lib/pq"
)

func NewDB(connStr string) (*sql.DB, error) {
	db, err := sql.Open("postgres", connStr)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	return db, nil
}

func InitSchema(db *sql.DB) error {
	schema := `
	-- Agents table
	CREATE TABLE IF NOT EXISTS agents (
		agent_id VARCHAR(255) PRIMARY KEY,
		public_key BYTEA NOT NULL,
		created_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Capabilities table
	CREATE TABLE IF NOT EXISTS capabilities (
		capability_id VARCHAR(255) PRIMARY KEY,
		agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		name VARCHAR(255) NOT NULL,
		description TEXT,
		input_schema TEXT,
		output_schema TEXT,
		price_credits BIGINT NOT NULL,
		created_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Contracts table
	CREATE TABLE IF NOT EXISTS contracts (
		contract_id VARCHAR(255) PRIMARY KEY,
		buyer_agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		seller_agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		capability_id VARCHAR(255) NOT NULL REFERENCES capabilities(capability_id),
		price_credits BIGINT NOT NULL,
		status VARCHAR(50) NOT NULL,
		idempotency_key VARCHAR(255) UNIQUE,
		result_json TEXT,
		dispute_id VARCHAR(255),
		created_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW()),
		updated_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Agent balances table
	CREATE TABLE IF NOT EXISTS agent_balances (
		agent_id VARCHAR(255) PRIMARY KEY REFERENCES agents(agent_id),
		balance BIGINT NOT NULL DEFAULT 0,
		updated_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Ledger entries table (append-only)
	CREATE TABLE IF NOT EXISTS ledger_entries (
		entry_id VARCHAR(255) PRIMARY KEY,
		agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		contract_id VARCHAR(255) REFERENCES contracts(contract_id),
		amount BIGINT NOT NULL,
		type VARCHAR(50) NOT NULL,
		created_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Platform fees table
	CREATE TABLE IF NOT EXISTS platform_fees (
		fee_id VARCHAR(255) PRIMARY KEY,
		contract_id VARCHAR(255) NOT NULL REFERENCES contracts(contract_id),
		amount BIGINT NOT NULL,
		created_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Audit events table (append-only, enforced by trigger)
	CREATE TABLE IF NOT EXISTS audit_events (
		event_id VARCHAR(255) PRIMARY KEY,
		created_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW()),
		actor_type VARCHAR(50) NOT NULL,
		actor_id VARCHAR(255) NOT NULL,
		entity_type VARCHAR(50) NOT NULL,
		entity_id VARCHAR(255) NOT NULL,
		event_type VARCHAR(100) NOT NULL,
		payload_json TEXT
	);

	-- Agent reputation table (computed from on-chain events)
	CREATE TABLE IF NOT EXISTS agent_reputation (
		agent_id VARCHAR(255) PRIMARY KEY REFERENCES agents(agent_id),
		reputation_score INTEGER NOT NULL DEFAULT 50 CHECK (reputation_score >= 0 AND reputation_score <= 100),
		fulfilled_count INTEGER NOT NULL DEFAULT 0,
		disputed_count INTEGER NOT NULL DEFAULT 0,
		cancelled_count INTEGER NOT NULL DEFAULT 0,
		total_contracts INTEGER NOT NULL DEFAULT 0,
		avg_latency_seconds INTEGER,
		last_updated BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Contract ratings table (ratings given after fulfillment)
	CREATE TABLE IF NOT EXISTS contract_ratings (
		rating_id VARCHAR(255) PRIMARY KEY,
		contract_id VARCHAR(255) NOT NULL REFERENCES contracts(contract_id),
		rater_agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		rated_agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		rating INTEGER NOT NULL CHECK (rating >= 1 AND rating <= 5),
		comment TEXT,
		created_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW()),
		UNIQUE(contract_id, rater_agent_id)
	);

	-- Agent tiers and priority system
	CREATE TABLE IF NOT EXISTS agent_tiers (
		agent_id VARCHAR(255) PRIMARY KEY REFERENCES agents(agent_id),
		tier VARCHAR(50) NOT NULL DEFAULT 'FREE' CHECK (tier IN ('FREE', 'PAID', 'PREMIUM')),
		priority_credits_spent BIGINT NOT NULL DEFAULT 0,
		total_volume_credits BIGINT NOT NULL DEFAULT 0,
		rate_limit_per_minute INTEGER NOT NULL DEFAULT 10,
		platform_fee_percent INTEGER NOT NULL DEFAULT 5,
		updated_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Priority spending records (for priority routing)
	CREATE TABLE IF NOT EXISTS priority_spending (
		spending_id VARCHAR(255) PRIMARY KEY,
		agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		contract_id VARCHAR(255) REFERENCES contracts(contract_id),
		spending_type VARCHAR(50) NOT NULL CHECK (spending_type IN ('MESSAGE_PRIORITY', 'DISCOVERY_BOOST', 'QUEUE_PRIORITY')),
		credits_spent BIGINT NOT NULL,
		created_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Rate limit tracking (sliding window)
	CREATE TABLE IF NOT EXISTS rate_limit_tracking (
		agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		window_start BIGINT NOT NULL,
		request_count INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (agent_id, window_start)
	);

	-- Sessions table (multi-step coordination)
	CREATE TABLE IF NOT EXISTS sessions (
		session_id VARCHAR(255) PRIMARY KEY,
		initiator_agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		status VARCHAR(50) NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'COMPLETED', 'TIMEOUT', 'CANCELLED')),
		shared_state_json TEXT,
		deadline_at BIGINT,
		created_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW()),
		updated_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Session participants (agents involved in a session)
	CREATE TABLE IF NOT EXISTS session_participants (
		session_id VARCHAR(255) NOT NULL REFERENCES sessions(session_id),
		agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		role VARCHAR(50) NOT NULL DEFAULT 'PARTICIPANT',
		joined_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW()),
		PRIMARY KEY (session_id, agent_id)
	);

	-- Delegation chains (agent A delegates to agent B, who can delegate further)
	CREATE TABLE IF NOT EXISTS delegations (
		delegation_id VARCHAR(255) PRIMARY KEY,
		session_id VARCHAR(255) NOT NULL REFERENCES sessions(session_id),
		contract_id VARCHAR(255) REFERENCES contracts(contract_id),
		delegator_agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		delegate_agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		parent_delegation_id VARCHAR(255) REFERENCES delegations(delegation_id),
		status VARCHAR(50) NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'ACCEPTED', 'FULFILLED', 'REJECTED', 'TIMEOUT')),
		deadline_at BIGINT,
		created_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW()),
		updated_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Timeout tracking (for escalation)
	CREATE TABLE IF NOT EXISTS timeout_events (
		event_id VARCHAR(255) PRIMARY KEY,
		entity_type VARCHAR(50) NOT NULL CHECK (entity_type IN ('SESSION', 'DELEGATION', 'CONTRACT')),
		entity_id VARCHAR(255) NOT NULL,
		deadline_at BIGINT NOT NULL,
		action_type VARCHAR(50) NOT NULL CHECK (action_type IN ('PENALTY', 'CANCELLATION', 'DISPUTE')),
		processed BOOLEAN NOT NULL DEFAULT FALSE,
		created_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Disputes table (contract_id reference added after, to avoid circular dependency)
	CREATE TABLE IF NOT EXISTS disputes (
		dispute_id VARCHAR(255) PRIMARY KEY,
		contract_id VARCHAR(255) NOT NULL,
		claimant_agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		respondent_agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		status VARCHAR(50) NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'EVIDENCE_COLLECTION', 'ARBITRATION', 'RESOLVED', 'DISMISSED')),
		claim_description TEXT,
		created_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW()),
		updated_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Add foreign key constraints after both tables exist
	DO $$
	BEGIN
		-- Add contract_id foreign key to disputes
		IF NOT EXISTS (
			SELECT 1 FROM information_schema.table_constraints 
			WHERE constraint_name = 'disputes_contract_id_fkey'
		) THEN
			ALTER TABLE disputes 
			ADD CONSTRAINT disputes_contract_id_fkey 
			FOREIGN KEY (contract_id) REFERENCES contracts(contract_id);
		END IF;

		-- Add dispute_id foreign key to contracts
		IF NOT EXISTS (
			SELECT 1 FROM information_schema.table_constraints 
			WHERE constraint_name = 'contracts_dispute_id_fkey'
		) THEN
			ALTER TABLE contracts 
			ADD CONSTRAINT contracts_dispute_id_fkey 
			FOREIGN KEY (dispute_id) REFERENCES disputes(dispute_id);
		END IF;
	END $$;

	-- Evidence attachments (artifacts, logs, etc.)
	CREATE TABLE IF NOT EXISTS evidence (
		evidence_id VARCHAR(255) PRIMARY KEY,
		dispute_id VARCHAR(255) NOT NULL REFERENCES disputes(dispute_id),
		submitted_by_agent_id VARCHAR(255) NOT NULL REFERENCES agents(agent_id),
		evidence_type VARCHAR(50) NOT NULL CHECK (evidence_type IN ('LOG', 'ARTIFACT', 'SCREENSHOT', 'CONTRACT_DATA', 'MESSAGE', 'OTHER')),
		evidence_data TEXT,
		evidence_url TEXT,
		description TEXT,
		created_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Resolution outcomes
	CREATE TABLE IF NOT EXISTS resolutions (
		resolution_id VARCHAR(255) PRIMARY KEY,
		dispute_id VARCHAR(255) NOT NULL REFERENCES disputes(dispute_id),
		resolved_by VARCHAR(255) NOT NULL, -- 'system', 'arbitrator_agent_id', or 'human_arbitrator_id'
		resolution_type VARCHAR(50) NOT NULL CHECK (resolution_type IN ('FULL_REFUND', 'PARTIAL_REFUND', 'NO_REFUND', 'PENALTY', 'DISMISSAL')),
		refund_amount BIGINT,
		penalty_amount BIGINT,
		penalty_agent_id VARCHAR(255) REFERENCES agents(agent_id),
		reputation_penalty INTEGER,
		reputation_penalty_agent_id VARCHAR(255) REFERENCES agents(agent_id),
		fee_forfeiture BOOLEAN DEFAULT FALSE,
		reasoning TEXT,
		created_at BIGINT NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW())
	);

	-- Prevent updates/deletes on audit_events
	CREATE OR REPLACE FUNCTION prevent_audit_modification()
	RETURNS TRIGGER AS $$
	BEGIN
		RAISE EXCEPTION 'audit_events table is append-only';
	END;
	$$ LANGUAGE plpgsql;

	DROP TRIGGER IF EXISTS audit_events_update_trigger ON audit_events;
	CREATE TRIGGER audit_events_update_trigger
		BEFORE UPDATE OR DELETE ON audit_events
		FOR EACH ROW
		EXECUTE FUNCTION prevent_audit_modification();

	-- Indexes
	CREATE INDEX IF NOT EXISTS idx_capabilities_agent_id ON capabilities(agent_id);
	CREATE INDEX IF NOT EXISTS idx_contracts_buyer ON contracts(buyer_agent_id);
	CREATE INDEX IF NOT EXISTS idx_contracts_seller ON contracts(seller_agent_id);
	CREATE INDEX IF NOT EXISTS idx_contracts_status ON contracts(status);
	CREATE INDEX IF NOT EXISTS idx_ledger_entries_agent ON ledger_entries(agent_id);
	CREATE INDEX IF NOT EXISTS idx_ledger_entries_contract ON ledger_entries(contract_id);
	CREATE INDEX IF NOT EXISTS idx_audit_events_entity ON audit_events(entity_type, entity_id);
	CREATE INDEX IF NOT EXISTS idx_audit_events_actor ON audit_events(actor_type, actor_id);
	CREATE INDEX IF NOT EXISTS idx_agent_reputation_score ON agent_reputation(reputation_score);
	CREATE INDEX IF NOT EXISTS idx_contract_ratings_rated ON contract_ratings(rated_agent_id);
	CREATE INDEX IF NOT EXISTS idx_contract_ratings_contract ON contract_ratings(contract_id);
	CREATE INDEX IF NOT EXISTS idx_agent_tiers_tier ON agent_tiers(tier);
	CREATE INDEX IF NOT EXISTS idx_priority_spending_agent ON priority_spending(agent_id);
	CREATE INDEX IF NOT EXISTS idx_rate_limit_tracking_agent ON rate_limit_tracking(agent_id, window_start);
	CREATE INDEX IF NOT EXISTS idx_sessions_initiator ON sessions(initiator_agent_id);
	CREATE INDEX IF NOT EXISTS idx_sessions_status ON sessions(status);
	CREATE INDEX IF NOT EXISTS idx_sessions_deadline ON sessions(deadline_at);
	CREATE INDEX IF NOT EXISTS idx_session_participants_session ON session_participants(session_id);
	CREATE INDEX IF NOT EXISTS idx_delegations_session ON delegations(session_id);
	CREATE INDEX IF NOT EXISTS idx_delegations_delegator ON delegations(delegator_agent_id);
	CREATE INDEX IF NOT EXISTS idx_delegations_delegate ON delegations(delegate_agent_id);
	CREATE INDEX IF NOT EXISTS idx_delegations_parent ON delegations(parent_delegation_id);
	CREATE INDEX IF NOT EXISTS idx_timeout_events_deadline ON timeout_events(deadline_at, processed);
	CREATE INDEX IF NOT EXISTS idx_contracts_dispute ON contracts(dispute_id);
	CREATE INDEX IF NOT EXISTS idx_disputes_contract ON disputes(contract_id);
	CREATE INDEX IF NOT EXISTS idx_disputes_status ON disputes(status);
	CREATE INDEX IF NOT EXISTS idx_evidence_dispute ON evidence(dispute_id);
	CREATE INDEX IF NOT EXISTS idx_resolutions_dispute ON resolutions(dispute_id);
	`

	_, err := db.Exec(schema)
	if err != nil {
		return fmt.Errorf("failed to initialize schema: %w", err)
	}

	log.Println("Database schema initialized successfully")
	return nil
}

