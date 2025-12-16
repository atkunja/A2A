package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"

	"github.com/a2a/control-plane/shared"
	pb "github.com/a2a/proto/reputation"
	auditpb "github.com/a2a/proto/audit"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type server struct {
	pb.UnimplementedReputationServiceServer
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

func (s *server) GetReputation(ctx context.Context, req *pb.GetReputationRequest) (*pb.GetReputationResponse, error) {
	var score, fulfilled, disputed, cancelled, total int32
	var avgLatency sql.NullInt32

	err := s.db.QueryRow(
		`SELECT reputation_score, fulfilled_count, disputed_count, cancelled_count, 
		 total_contracts, avg_latency_seconds
		 FROM agent_reputation WHERE agent_id = $1`,
		req.AgentId,
	).Scan(&score, &fulfilled, &disputed, &cancelled, &total, &avgLatency)

	if err == sql.ErrNoRows {
		// Initialize with default reputation
		score = 50
		_, err = s.db.Exec(
			`INSERT INTO agent_reputation (agent_id, reputation_score, last_updated)
			 VALUES ($1, $2, $3)`,
			req.AgentId,
			score,
			shared.UnixTimestamp(),
		)
		if err != nil {
			return nil, fmt.Errorf("failed to initialize reputation: %w", err)
		}
	} else if err != nil {
		return nil, fmt.Errorf("failed to get reputation: %w", err)
	}

	latency := int32(0)
	if avgLatency.Valid {
		latency = avgLatency.Int32
	}

	return &pb.GetReputationResponse{
		ReputationScore:     score,
		FulfilledCount:      fulfilled,
		DisputedCount:       disputed,
		CancelledCount:      cancelled,
		TotalContracts:      total,
		AvgLatencySeconds:   latency,
	}, nil
}

func (s *server) RateContract(ctx context.Context, req *pb.RateContractRequest) (*pb.RateContractResponse, error) {
	// Validate rating
	if req.Rating < 1 || req.Rating > 5 {
		return &pb.RateContractResponse{
			Success: false,
			Message: "rating must be between 1 and 5",
		}, nil
	}

	// Check contract exists and is fulfilled
	var status string
	var buyerID, sellerID string
	err := s.db.QueryRow(
		"SELECT status, buyer_agent_id, seller_agent_id FROM contracts WHERE contract_id = $1",
		req.ContractId,
	).Scan(&status, &buyerID, &sellerID)
	if err != nil {
		if err == sql.ErrNoRows {
			return &pb.RateContractResponse{
				Success: false,
				Message: "contract not found",
			}, nil
		}
		return nil, fmt.Errorf("failed to get contract: %w", err)
	}

	if status != "FULFILLED" {
		return &pb.RateContractResponse{
			Success: false,
			Message: "can only rate fulfilled contracts",
		}, nil
	}

	// Verify rater is part of the contract
	if req.RaterAgentId != buyerID && req.RaterAgentId != sellerID {
		return &pb.RateContractResponse{
			Success: false,
			Message: "rater must be buyer or seller of the contract",
		}, nil
	}

	// Verify rated agent is the other party
	if req.RatedAgentId != buyerID && req.RatedAgentId != sellerID {
		return &pb.RateContractResponse{
			Success: false,
			Message: "rated agent must be buyer or seller of the contract",
		}, nil
	}

	if req.RaterAgentId == req.RatedAgentId {
		return &pb.RateContractResponse{
			Success: false,
			Message: "cannot rate yourself",
		}, nil
	}

	ratingID := shared.GenerateID()

	// Insert rating
	_, err = s.db.Exec(
		`INSERT INTO contract_ratings (rating_id, contract_id, rater_agent_id, rated_agent_id, rating, comment, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		ratingID,
		req.ContractId,
		req.RaterAgentId,
		req.RatedAgentId,
		req.Rating,
		req.Comment,
		shared.UnixTimestamp(),
	)
	if err != nil {
		return &pb.RateContractResponse{
			Success: false,
			Message: fmt.Sprintf("failed to create rating: %v", err),
		}, nil
	}

	// Recalculate reputation for the rated agent
	_, err = s.CalculateReputation(ctx, &pb.CalculateReputationRequest{
		AgentId: req.RatedAgentId,
	})
	if err != nil {
		log.Printf("Failed to recalculate reputation after rating: %v", err)
	}

	s.logAuditEvent(ctx, "agent", req.RaterAgentId, "reputation", req.RatedAgentId, "contract_rated", map[string]interface{}{
		"contract_id": req.ContractId,
		"rating":      req.Rating,
	})

	return &pb.RateContractResponse{
		Success: true,
		Message: "rating recorded successfully",
	}, nil
}

func (s *server) CalculateReputation(ctx context.Context, req *pb.CalculateReputationRequest) (*pb.CalculateReputationResponse, error) {
	// Get contract statistics
	var fulfilled, disputed, cancelled, total int64
	var avgLatency sql.NullFloat64

	err := s.db.QueryRow(
		`SELECT 
			COUNT(*) FILTER (WHERE status = 'FULFILLED') as fulfilled,
			COUNT(*) FILTER (WHERE status = 'REJECTED') as cancelled,
			COUNT(*) as total,
			AVG(EXTRACT(EPOCH FROM (updated_at - created_at))) FILTER (WHERE status = 'FULFILLED') as avg_latency
		 FROM contracts 
		 WHERE seller_agent_id = $1 OR buyer_agent_id = $1`,
		req.AgentId,
	).Scan(&fulfilled, &cancelled, &total, &avgLatency)
	if err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("failed to get contract stats: %w", err)
	}

	// Count disputes (from audit events)
	err = s.db.QueryRow(
		`SELECT COUNT(*) FROM audit_events 
		 WHERE entity_type = 'contract' 
		 AND entity_id IN (SELECT contract_id FROM contracts WHERE seller_agent_id = $1 OR buyer_agent_id = $1)
		 AND event_type = 'contract_disputed'`,
		req.AgentId,
	).Scan(&disputed)
	if err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("failed to get dispute count: %w", err)
	}

	// Get average rating
	var avgRating sql.NullFloat64
	err = s.db.QueryRow(
		"SELECT AVG(rating) FROM contract_ratings WHERE rated_agent_id = $1",
		req.AgentId,
	).Scan(&avgRating)
	if err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("failed to get average rating: %w", err)
	}

	// Calculate reputation score (0-100)
	// Base: 50 points
	// + fulfilled contracts boost (up to +30)
	// + rating boost (up to +20)
	// - dispute penalty (-10 per dispute)
	// - cancellation penalty (-5 per cancellation)
	// - latency penalty (if avg > 60s, -1 per 10s over)

	score := int32(50)

	// Fulfilled contracts boost
	if total > 0 {
		fulfillmentRate := float64(fulfilled) / float64(total)
		score += int32(fulfillmentRate * 30)
	}

	// Rating boost
	if avgRating.Valid {
		// Convert 1-5 rating to 0-20 points
		ratingPoints := (avgRating.Float64 - 1.0) / 4.0 * 20.0
		score += int32(ratingPoints)
	}

	// Dispute penalty
	disputePenalty := int32(disputed) * 10
	score -= disputePenalty

	// Cancellation penalty
	cancellationPenalty := int32(cancelled) * 5
	score -= cancellationPenalty

	// Latency penalty
	if avgLatency.Valid && avgLatency.Float64 > 60 {
		latencyPenalty := int32((avgLatency.Float64 - 60) / 10)
		score -= latencyPenalty
	}

	// Clamp to 0-100
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}

	// Update reputation record
	latencySeconds := int32(0)
	if avgLatency.Valid {
		latencySeconds = int32(avgLatency.Float64)
	}

	_, err = s.db.Exec(
		`INSERT INTO agent_reputation 
		 (agent_id, reputation_score, fulfilled_count, disputed_count, cancelled_count, total_contracts, avg_latency_seconds, last_updated)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 ON CONFLICT (agent_id) DO UPDATE SET
		 reputation_score = EXCLUDED.reputation_score,
		 fulfilled_count = EXCLUDED.fulfilled_count,
		 disputed_count = EXCLUDED.disputed_count,
		 cancelled_count = EXCLUDED.cancelled_count,
		 total_contracts = EXCLUDED.total_contracts,
		 avg_latency_seconds = EXCLUDED.avg_latency_seconds,
		 last_updated = EXCLUDED.last_updated`,
		req.AgentId,
		score,
		fulfilled,
		disputed,
		cancelled,
		total,
		latencySeconds,
		shared.UnixTimestamp(),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to update reputation: %w", err)
	}

	return &pb.CalculateReputationResponse{
		ReputationScore: score,
		Success:        true,
	}, nil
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

	port := os.Getenv("REPUTATION_PORT")
	if port == "" {
		port = "50056"
	}

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("Failed to listen: %v", err)
	}

	s := grpc.NewServer()
	pb.RegisterReputationServiceServer(s, &server{
		db:          db,
		auditClient: auditClient,
	})

	log.Printf("Reputation service listening on :%s", port)
	if err := s.Serve(lis); err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}
}

