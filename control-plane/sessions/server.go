package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"time"

	"github.com/a2a/control-plane/shared"
	pb "github.com/a2a/proto/sessions"
	auditpb "github.com/a2a/proto/audit"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const (
	SessionStatusActive    = "ACTIVE"
	SessionStatusCompleted = "COMPLETED"
	SessionStatusTimeout   = "TIMEOUT"
	SessionStatusCancelled = "CANCELLED"

	DelegationStatusPending   = "PENDING"
	DelegationStatusAccepted  = "ACCEPTED"
	DelegationStatusFulfilled = "FULFILLED"
	DelegationStatusRejected  = "REJECTED"
	DelegationStatusTimeout   = "TIMEOUT"
)

type server struct {
	pb.UnimplementedSessionServiceServer
	db          *sql.DB
	auditClient auditpb.AuditServiceClient
}

func (s *server) logAuditEvent(ctx context.Context, actorType, actorID, entityType, entityID, eventType string, payload interface{}) {
	payloadJSON, _ := json.Marshal(payload)
	_, err := s.auditClient.LogEvent(ctx, &auditpb.LogEventRequest{
		ActorType:   actorType,
		ActorId:     actorID,
		EntityType:  entityType,
		EntityId:    entityID,
		EventType:   eventType,
		PayloadJson: string(payloadJSON),
	})
	if err != nil {
		log.Printf("Failed to log audit event: %v", err)
	}
}

func (s *server) CreateSession(ctx context.Context, req *pb.CreateSessionRequest) (*pb.CreateSessionResponse, error) {
	sessionID := shared.GenerateID()

	_, err := s.db.Exec(
		`INSERT INTO sessions (session_id, initiator_agent_id, status, shared_state_json, deadline_at, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		sessionID,
		req.InitiatorAgentId,
		SessionStatusActive,
		req.SharedStateJson,
		req.DeadlineAt,
		shared.UnixTimestamp(),
		shared.UnixTimestamp(),
	)
	if err != nil {
		return &pb.CreateSessionResponse{
			SessionId: "",
			Success:   false,
			Message:   fmt.Sprintf("failed to create session: %v", err),
		}, nil
	}

	// Add initiator as participant
	_, err = s.db.Exec(
		`INSERT INTO session_participants (session_id, agent_id, role, joined_at)
		 VALUES ($1, $2, 'INITIATOR', $3)`,
		sessionID,
		req.InitiatorAgentId,
		shared.UnixTimestamp(),
	)
	if err != nil {
		log.Printf("Failed to add initiator as participant: %v", err)
	}

	// Set timeout if deadline provided
	if req.DeadlineAt > 0 {
		_, _ = s.db.Exec(
			`INSERT INTO timeout_events (event_id, entity_type, entity_id, deadline_at, action_type, processed, created_at)
			 VALUES ($1, 'SESSION', $2, $3, 'CANCELLATION', FALSE, $4)`,
			shared.GenerateID(),
			sessionID,
			req.DeadlineAt,
			shared.UnixTimestamp(),
		)
	}

	s.logAuditEvent(ctx, "agent", req.InitiatorAgentId, "session", sessionID, "session_created", map[string]interface{}{
		"deadline_at": req.DeadlineAt,
	})

	return &pb.CreateSessionResponse{
		SessionId: sessionID,
		Success:   true,
		Message:   "session created successfully",
	}, nil
}

func (s *server) GetSession(ctx context.Context, req *pb.GetSessionRequest) (*pb.GetSessionResponse, error) {
	var session pb.Session
	err := s.db.QueryRow(
		`SELECT session_id, initiator_agent_id, status, shared_state_json, deadline_at, created_at, updated_at
		 FROM sessions WHERE session_id = $1`,
		req.SessionId,
	).Scan(
		&session.SessionId,
		&session.InitiatorAgentId,
		&session.Status,
		&session.SharedStateJson,
		&session.DeadlineAt,
		&session.CreatedAt,
		&session.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("session not found")
		}
		return nil, fmt.Errorf("failed to get session: %w", err)
	}

	// Get participants
	rows, err := s.db.Query(
		"SELECT agent_id FROM session_participants WHERE session_id = $1",
		req.SessionId,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get participants: %w", err)
	}
	defer rows.Close()

	var participants []string
	for rows.Next() {
		var agentID string
		if err := rows.Scan(&agentID); err != nil {
			return nil, fmt.Errorf("failed to scan participant: %w", err)
		}
		participants = append(participants, agentID)
	}

	return &pb.GetSessionResponse{
		Session:             &session,
		ParticipantAgentIds: participants,
	}, nil
}

func (s *server) UpdateSessionState(ctx context.Context, req *pb.UpdateSessionStateRequest) (*pb.UpdateSessionStateResponse, error) {
	// Verify agent is a participant
	var count int
	err := s.db.QueryRow(
		"SELECT COUNT(*) FROM session_participants WHERE session_id = $1 AND agent_id = $2",
		req.SessionId,
		req.AgentId,
	).Scan(&count)
	if err != nil {
		return nil, fmt.Errorf("failed to verify participant: %w", err)
	}
	if count == 0 {
		return &pb.UpdateSessionStateResponse{
			Success: false,
			Message: "agent is not a participant in this session",
		}, nil
	}

	_, err = s.db.Exec(
		"UPDATE sessions SET shared_state_json = $1, updated_at = $2 WHERE session_id = $3",
		req.SharedStateJson,
		shared.UnixTimestamp(),
		req.SessionId,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to update session state: %w", err)
	}

	s.logAuditEvent(ctx, "agent", req.AgentId, "session", req.SessionId, "session_state_updated", nil)

	return &pb.UpdateSessionStateResponse{
		Success: true,
		Message: "session state updated successfully",
	}, nil
}

func (s *server) AddParticipant(ctx context.Context, req *pb.AddParticipantRequest) (*pb.AddParticipantResponse, error) {
	// Verify session exists and is active
	var status string
	err := s.db.QueryRow("SELECT status FROM sessions WHERE session_id = $1", req.SessionId).Scan(&status)
	if err != nil {
		if err == sql.ErrNoRows {
			return &pb.AddParticipantResponse{
				Success: false,
				Message: "session not found",
			}, nil
		}
		return nil, fmt.Errorf("failed to get session: %w", err)
	}

	if status != SessionStatusActive {
		return &pb.AddParticipantResponse{
			Success: false,
			Message: fmt.Sprintf("cannot add participant to %s session", status),
		}, nil
	}

	_, err = s.db.Exec(
		`INSERT INTO session_participants (session_id, agent_id, role, joined_at)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (session_id, agent_id) DO NOTHING`,
		req.SessionId,
		req.AgentId,
		req.Role,
		shared.UnixTimestamp(),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to add participant: %w", err)
	}

	s.logAuditEvent(ctx, "agent", req.AgentId, "session", req.SessionId, "participant_added", map[string]interface{}{
		"role": req.Role,
	})

	return &pb.AddParticipantResponse{
		Success: true,
		Message: "participant added successfully",
	}, nil
}

func (s *server) Delegate(ctx context.Context, req *pb.DelegateRequest) (*pb.DelegateResponse, error) {
	delegationID := shared.GenerateID()

	_, err := s.db.Exec(
		`INSERT INTO delegations (delegation_id, session_id, contract_id, delegator_agent_id, delegate_agent_id, 
		 parent_delegation_id, status, deadline_at, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		delegationID,
		req.SessionId,
		req.ContractId,
		req.DelegatorAgentId,
		req.DelegateAgentId,
		req.ParentDelegationId,
		DelegationStatusPending,
		req.DeadlineAt,
		shared.UnixTimestamp(),
		shared.UnixTimestamp(),
	)
	if err != nil {
		return &pb.DelegateResponse{
			DelegationId: "",
			Success:      false,
			Message:      fmt.Sprintf("failed to create delegation: %v", err),
		}, nil
	}

	// Add delegate as session participant if not already
	_, _ = s.db.Exec(
		`INSERT INTO session_participants (session_id, agent_id, role, joined_at)
		 VALUES ($1, $2, 'PARTICIPANT', $3)
		 ON CONFLICT (session_id, agent_id) DO NOTHING`,
		req.SessionId,
		req.DelegateAgentId,
		shared.UnixTimestamp(),
	)

	// Set timeout if deadline provided
	if req.DeadlineAt > 0 {
		_, _ = s.db.Exec(
			`INSERT INTO timeout_events (event_id, entity_type, entity_id, deadline_at, action_type, processed, created_at)
			 VALUES ($1, 'DELEGATION', $2, $3, 'PENALTY', FALSE, $4)`,
			shared.GenerateID(),
			delegationID,
			req.DeadlineAt,
			shared.UnixTimestamp(),
		)
	}

	s.logAuditEvent(ctx, "agent", req.DelegatorAgentId, "delegation", delegationID, "delegation_created", map[string]interface{}{
		"delegate_agent_id": req.DelegateAgentId,
		"parent_delegation_id": req.ParentDelegationId,
	})

	return &pb.DelegateResponse{
		DelegationId: delegationID,
		Success:     true,
		Message:     "delegation created successfully",
	}, nil
}

func (s *server) AcceptDelegation(ctx context.Context, req *pb.AcceptDelegationRequest) (*pb.AcceptDelegationResponse, error) {
	var delegatorID, delegateID string
	err := s.db.QueryRow(
		"SELECT delegator_agent_id, delegate_agent_id FROM delegations WHERE delegation_id = $1",
		req.DelegationId,
	).Scan(&delegatorID, &delegateID)
	if err != nil {
		if err == sql.ErrNoRows {
			return &pb.AcceptDelegationResponse{
				Success: false,
				Message: "delegation not found",
			}, nil
		}
		return nil, fmt.Errorf("failed to get delegation: %w", err)
	}

	if req.AgentId != delegateID {
		return &pb.AcceptDelegationResponse{
			Success: false,
			Message: "only the delegate can accept this delegation",
		}, nil
	}

	_, err = s.db.Exec(
		"UPDATE delegations SET status = $1, updated_at = $2 WHERE delegation_id = $3",
		DelegationStatusAccepted,
		shared.UnixTimestamp(),
		req.DelegationId,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to accept delegation: %w", err)
	}

	s.logAuditEvent(ctx, "agent", req.AgentId, "delegation", req.DelegationId, "delegation_accepted", nil)

	return &pb.AcceptDelegationResponse{
		Success: true,
		Message: "delegation accepted successfully",
	}, nil
}

func (s *server) FulfillDelegation(ctx context.Context, req *pb.FulfillDelegationRequest) (*pb.FulfillDelegationResponse, error) {
	var delegateID string
	err := s.db.QueryRow(
		"SELECT delegate_agent_id FROM delegations WHERE delegation_id = $1",
		req.DelegationId,
	).Scan(&delegateID)
	if err != nil {
		if err == sql.ErrNoRows {
			return &pb.FulfillDelegationResponse{
				Success: false,
				Message: "delegation not found",
			}, nil
		}
		return nil, fmt.Errorf("failed to get delegation: %w", err)
	}

	if req.AgentId != delegateID {
		return &pb.FulfillDelegationResponse{
			Success: false,
			Message: "only the delegate can fulfill this delegation",
		}, nil
	}

	_, err = s.db.Exec(
		"UPDATE delegations SET status = $1, updated_at = $2 WHERE delegation_id = $3",
		DelegationStatusFulfilled,
		shared.UnixTimestamp(),
		req.DelegationId,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to fulfill delegation: %w", err)
	}

	s.logAuditEvent(ctx, "agent", req.AgentId, "delegation", req.DelegationId, "delegation_fulfilled", map[string]interface{}{
		"result_json": req.ResultJson,
	})

	return &pb.FulfillDelegationResponse{
		Success: true,
		Message: "delegation fulfilled successfully",
	}, nil
}

func (s *server) CompleteSession(ctx context.Context, req *pb.CompleteSessionRequest) (*pb.CompleteSessionResponse, error) {
	// Verify agent is initiator or participant
	var initiatorID string
	err := s.db.QueryRow(
		"SELECT initiator_agent_id FROM sessions WHERE session_id = $1",
		req.SessionId,
	).Scan(&initiatorID)
	if err != nil {
		if err == sql.ErrNoRows {
			return &pb.CompleteSessionResponse{
				Success: false,
				Message: "session not found",
			}, nil
		}
		return nil, fmt.Errorf("failed to get session: %w", err)
	}

	if req.AgentId != initiatorID {
		// Check if participant
		var count int
		err = s.db.QueryRow(
			"SELECT COUNT(*) FROM session_participants WHERE session_id = $1 AND agent_id = $2",
			req.SessionId,
			req.AgentId,
		).Scan(&count)
		if err != nil || count == 0 {
			return &pb.CompleteSessionResponse{
				Success: false,
				Message: "only initiator or participants can complete session",
			}, nil
		}
	}

	_, err = s.db.Exec(
		"UPDATE sessions SET status = $1, updated_at = $2 WHERE session_id = $3",
		SessionStatusCompleted,
		shared.UnixTimestamp(),
		req.SessionId,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to complete session: %w", err)
	}

	s.logAuditEvent(ctx, "agent", req.AgentId, "session", req.SessionId, "session_completed", nil)

	return &pb.CompleteSessionResponse{
		Success: true,
		Message: "session completed successfully",
	}, nil
}

func (s *server) SetTimeout(ctx context.Context, req *pb.SetTimeoutRequest) (*pb.SetTimeoutResponse, error) {
	eventID := shared.GenerateID()

	_, err := s.db.Exec(
		`INSERT INTO timeout_events (event_id, entity_type, entity_id, deadline_at, action_type, processed, created_at)
		 VALUES ($1, $2, $3, $4, $5, FALSE, $6)`,
		eventID,
		req.EntityType,
		req.EntityId,
		req.DeadlineAt,
		req.ActionType,
		shared.UnixTimestamp(),
	)
	if err != nil {
		return &pb.SetTimeoutResponse{
			Success: false,
			Message: fmt.Sprintf("failed to set timeout: %v", err),
		}, nil
	}

	s.logAuditEvent(ctx, "system", "timeout", req.EntityType, req.EntityId, "timeout_set", map[string]interface{}{
		"deadline_at": req.DeadlineAt,
		"action_type": req.ActionType,
	})

	return &pb.SetTimeoutResponse{
		Success: true,
		Message: "timeout set successfully",
	}, nil
}

// Background worker to process timeouts
func (s *server) processTimeouts() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		now := shared.UnixTimestamp()
		rows, err := s.db.Query(
			`SELECT event_id, entity_type, entity_id, action_type 
			 FROM timeout_events 
			 WHERE deadline_at <= $1 AND processed = FALSE`,
			now,
		)
		if err != nil {
			log.Printf("Failed to query timeouts: %v", err)
			continue
		}

		for rows.Next() {
			var eventID, entityType, entityID, actionType string
			if err := rows.Scan(&eventID, &entityType, &entityID, &actionType); err != nil {
				log.Printf("Failed to scan timeout: %v", err)
				continue
			}

			s.handleTimeout(entityType, entityID, actionType, eventID)
		}
		rows.Close()
	}
}

func (s *server) handleTimeout(entityType, entityID, actionType, eventID string) {
	ctx := context.Background()

	switch entityType {
	case "SESSION":
		if actionType == "CANCELLATION" {
			_, err := s.db.Exec(
				"UPDATE sessions SET status = $1, updated_at = $2 WHERE session_id = $3",
				SessionStatusTimeout,
				shared.UnixTimestamp(),
				entityID,
			)
			if err != nil {
				log.Printf("Failed to timeout session: %v", err)
			} else {
				s.logAuditEvent(ctx, "system", "timeout", "session", entityID, "session_timed_out", nil)
			}
		}

	case "DELEGATION":
		if actionType == "PENALTY" {
			_, err := s.db.Exec(
				"UPDATE delegations SET status = $1, updated_at = $2 WHERE delegation_id = $3",
				DelegationStatusTimeout,
				shared.UnixTimestamp(),
				entityID,
			)
			if err != nil {
				log.Printf("Failed to timeout delegation: %v", err)
			} else {
				s.logAuditEvent(ctx, "system", "timeout", "delegation", entityID, "delegation_timed_out", nil)
			}
		}

	case "CONTRACT":
		// Contract timeout handling would go here
		// Could trigger dispute or cancellation
	}

	// Mark event as processed
	_, _ = s.db.Exec("UPDATE timeout_events SET processed = TRUE WHERE event_id = $1", eventID)
}

func main() {
	dbConnStr := os.Getenv("DB_CONN_STR")
	if dbConnStr == "" {
		dbConnStr = "postgres://postgres:postgres@localhost:5432/a2a?sslmode=disable"
	}

	db, err := shared.NewDB(dbConnStr)
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}
	defer db.Close()

	if err := shared.InitSchema(db); err != nil {
		log.Fatalf("Failed to initialize schema: %v", err)
	}

	auditAddr := os.Getenv("AUDIT_ADDR")
	if auditAddr == "" {
		auditAddr = "localhost:50055"
	}

	auditConn, err := grpc.Dial(auditAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("Failed to connect to audit service: %v", err)
	}
	defer auditConn.Close()
	auditClient := auditpb.NewAuditServiceClient(auditConn)

	port := os.Getenv("SESSIONS_PORT")
	if port == "" {
		port = "50058"
	}

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("Failed to listen: %v", err)
	}

	srv := &server{
		db:          db,
		auditClient: auditClient,
	}

	// Start timeout processor
	go srv.processTimeouts()

	s := grpc.NewServer()
	pb.RegisterSessionServiceServer(s, srv)

	log.Printf("Sessions service listening on :%s", port)
	if err := s.Serve(lis); err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}
}

