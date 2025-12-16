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
	pb "github.com/a2a/proto/arbitration"
	auditpb "github.com/a2a/proto/audit"
	billingpb "github.com/a2a/proto/billing"
	reputationpb "github.com/a2a/proto/reputation"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const (
	DisputeStatusOpen              = "OPEN"
	DisputeStatusEvidenceCollection = "EVIDENCE_COLLECTION"
	DisputeStatusArbitration       = "ARBITRATION"
	DisputeStatusResolved          = "RESOLVED"
	DisputeStatusDismissed         = "DISMISSED"
)

type server struct {
	pb.UnimplementedArbitrationServiceServer
	db              *sql.DB
	auditClient     auditpb.AuditServiceClient
	billingClient   billingpb.BillingServiceClient
	reputationClient reputationpb.ReputationServiceClient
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

func (s *server) OpenDispute(ctx context.Context, req *pb.OpenDisputeRequest) (*pb.OpenDisputeResponse, error) {
	// Get contract details
	var buyerID, sellerID string
	var status string
	var priceCredits int64
	err := s.db.QueryRow(
		"SELECT buyer_agent_id, seller_agent_id, status, price_credits FROM contracts WHERE contract_id = $1",
		req.ContractId,
	).Scan(&buyerID, &sellerID, &status, &priceCredits)
	if err != nil {
		if err == sql.ErrNoRows {
			return &pb.OpenDisputeResponse{
				DisputeId: "",
				Success:   false,
				Message:   "contract not found",
			}, nil
		}
		return nil, fmt.Errorf("failed to get contract: %w", err)
	}

	// Verify claimant is buyer or seller
	if req.ClaimantAgentId != buyerID && req.ClaimantAgentId != sellerID {
		return &pb.OpenDisputeResponse{
			DisputeId: "",
			Success:   false,
			Message:   "claimant must be buyer or seller of the contract",
		}, nil
	}

	// Determine respondent
	respondentID := sellerID
	if req.ClaimantAgentId == sellerID {
		respondentID = buyerID
	}

	// Check if dispute already exists
	var existingDisputeID string
	err = s.db.QueryRow(
		"SELECT dispute_id FROM disputes WHERE contract_id = $1 AND status != 'DISMISSED' AND status != 'RESOLVED'",
		req.ContractId,
	).Scan(&existingDisputeID)
	if err == nil {
		return &pb.OpenDisputeResponse{
			DisputeId: existingDisputeID,
			Success:   false,
			Message:   "dispute already exists for this contract",
		}, nil
	}

	disputeID := shared.GenerateID()

	// Create dispute
	_, err = s.db.Exec(
		`INSERT INTO disputes (dispute_id, contract_id, claimant_agent_id, respondent_agent_id, status, claim_description, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		disputeID,
		req.ContractId,
		req.ClaimantAgentId,
		respondentID,
		DisputeStatusOpen,
		req.ClaimDescription,
		shared.UnixTimestamp(),
		shared.UnixTimestamp(),
	)
	if err != nil {
		return &pb.OpenDisputeResponse{
			DisputeId: "",
			Success:   false,
			Message:   fmt.Sprintf("failed to create dispute: %v", err),
		}, nil
	}

	// Update contract status to DISPUTED
	_, err = s.db.Exec(
		"UPDATE contracts SET status = $1, dispute_id = $2, updated_at = $3 WHERE contract_id = $4",
		"DISPUTED",
		disputeID,
		shared.UnixTimestamp(),
		req.ContractId,
	)
	if err != nil {
		log.Printf("Failed to update contract status: %v", err)
	}

	s.logAuditEvent(ctx, "agent", req.ClaimantAgentId, "dispute", disputeID, "dispute_opened", map[string]interface{}{
		"contract_id": req.ContractId,
		"claim":        req.ClaimDescription,
	})

	return &pb.OpenDisputeResponse{
		DisputeId: disputeID,
		Success:   true,
		Message:   "dispute opened successfully",
	}, nil
}

func (s *server) GetDispute(ctx context.Context, req *pb.GetDisputeRequest) (*pb.GetDisputeResponse, error) {
	var dispute pb.Dispute
	err := s.db.QueryRow(
		`SELECT dispute_id, contract_id, claimant_agent_id, respondent_agent_id, status, claim_description, created_at, updated_at
		 FROM disputes WHERE dispute_id = $1`,
		req.DisputeId,
	).Scan(
		&dispute.DisputeId,
		&dispute.ContractId,
		&dispute.ClaimantAgentId,
		&dispute.RespondentAgentId,
		&dispute.Status,
		&dispute.ClaimDescription,
		&dispute.CreatedAt,
		&dispute.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("dispute not found")
		}
		return nil, fmt.Errorf("failed to get dispute: %w", err)
	}

	// Get evidence
	rows, err := s.db.Query(
		`SELECT evidence_id, dispute_id, submitted_by_agent_id, evidence_type, evidence_data, evidence_url, description, created_at
		 FROM evidence WHERE dispute_id = $1 ORDER BY created_at ASC`,
		req.DisputeId,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get evidence: %w", err)
	}
	defer rows.Close()

	var evidenceList []*pb.Evidence
	for rows.Next() {
		var ev pb.Evidence
		err := rows.Scan(
			&ev.EvidenceId,
			&ev.DisputeId,
			&ev.SubmittedByAgentId,
			&ev.EvidenceType,
			&ev.EvidenceData,
			&ev.EvidenceUrl,
			&ev.Description,
			&ev.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan evidence: %w", err)
		}
		evidenceList = append(evidenceList, &ev)
	}

	// Get resolution if exists
	var resolution *pb.Resolution
	var resolutionID sql.NullString
	err = s.db.QueryRow(
		`SELECT resolution_id FROM resolutions WHERE dispute_id = $1`,
		req.DisputeId,
	).Scan(&resolutionID)
	if err == nil && resolutionID.Valid {
		var res pb.Resolution
		err = s.db.QueryRow(
			`SELECT resolution_id, dispute_id, resolved_by, resolution_type, refund_amount, penalty_amount,
			 penalty_agent_id, reputation_penalty, reputation_penalty_agent_id, fee_forfeiture, reasoning, created_at
			 FROM resolutions WHERE resolution_id = $1`,
			resolutionID.String,
		).Scan(
			&res.ResolutionId,
			&res.DisputeId,
			&res.ResolvedBy,
			&res.ResolutionType,
			&res.RefundAmount,
			&res.PenaltyAmount,
			&res.PenaltyAgentId,
			&res.ReputationPenalty,
			&res.ReputationPenaltyAgentId,
			&res.FeeForfeiture,
			&res.Reasoning,
			&res.CreatedAt,
		)
		if err == nil {
			resolution = &res
		}
	}

	return &pb.GetDisputeResponse{
		Dispute:    &dispute,
		Evidence:   evidenceList,
		Resolution: resolution,
	}, nil
}

func (s *server) SubmitEvidence(ctx context.Context, req *pb.SubmitEvidenceRequest) (*pb.SubmitEvidenceResponse, error) {
	// Verify dispute exists and is open
	var status string
	var claimantID, respondentID string
	err := s.db.QueryRow(
		"SELECT status, claimant_agent_id, respondent_agent_id FROM disputes WHERE dispute_id = $1",
		req.DisputeId,
	).Scan(&status, &claimantID, &respondentID)
	if err != nil {
		if err == sql.ErrNoRows {
			return &pb.SubmitEvidenceResponse{
				EvidenceId: "",
				Success:    false,
				Message:    "dispute not found",
			}, nil
		}
		return nil, fmt.Errorf("failed to get dispute: %w", err)
	}

	if status == DisputeStatusResolved || status == DisputeStatusDismissed {
		return &pb.SubmitEvidenceResponse{
			EvidenceId: "",
			Success:    false,
			Message:    "cannot submit evidence to resolved or dismissed dispute",
		}, nil
	}

	// Verify submitter is claimant or respondent
	if req.SubmittedByAgentId != claimantID && req.SubmittedByAgentId != respondentID {
		return &pb.SubmitEvidenceResponse{
			EvidenceId: "",
			Success:    false,
			Message:    "only claimant or respondent can submit evidence",
		}, nil
	}

	evidenceID := shared.GenerateID()

	_, err = s.db.Exec(
		`INSERT INTO evidence (evidence_id, dispute_id, submitted_by_agent_id, evidence_type, evidence_data, evidence_url, description, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		evidenceID,
		req.DisputeId,
		req.SubmittedByAgentId,
		req.EvidenceType,
		req.EvidenceData,
		req.EvidenceUrl,
		req.Description,
		shared.UnixTimestamp(),
	)
	if err != nil {
		return &pb.SubmitEvidenceResponse{
			EvidenceId: "",
			Success:    false,
			Message:    fmt.Sprintf("failed to submit evidence: %v", err),
		}, nil
	}

	// Update dispute status to EVIDENCE_COLLECTION if still OPEN
	if status == DisputeStatusOpen {
		_, _ = s.db.Exec(
			"UPDATE disputes SET status = $1, updated_at = $2 WHERE dispute_id = $3",
			DisputeStatusEvidenceCollection,
			shared.UnixTimestamp(),
			req.DisputeId,
		)
	}

	s.logAuditEvent(ctx, "agent", req.SubmittedByAgentId, "dispute", req.DisputeId, "evidence_submitted", map[string]interface{}{
		"evidence_type": req.EvidenceType,
	})

	return &pb.SubmitEvidenceResponse{
		EvidenceId: evidenceID,
		Success:    true,
		Message:    "evidence submitted successfully",
	}, nil
}

func (s *server) ResolveDispute(ctx context.Context, req *pb.ResolveDisputeRequest) (*pb.ResolveDisputeResponse, error) {
	// Verify dispute exists and is not resolved
	var status string
	var contractID string
	var priceCredits int64
	var buyerID, sellerID string
	err := s.db.QueryRow(
		`SELECT d.status, d.contract_id, c.price_credits, c.buyer_agent_id, c.seller_agent_id
		 FROM disputes d
		 JOIN contracts c ON d.contract_id = c.contract_id
		 WHERE d.dispute_id = $1`,
		req.DisputeId,
	).Scan(&status, &contractID, &priceCredits, &buyerID, &sellerID)
	if err != nil {
		if err == sql.ErrNoRows {
			return &pb.ResolveDisputeResponse{
				ResolutionId: "",
				Success:      false,
				Message:      "dispute not found",
			}, nil
		}
		return nil, fmt.Errorf("failed to get dispute: %w", err)
	}

	if status == DisputeStatusResolved || status == DisputeStatusDismissed {
		return &pb.ResolveDisputeResponse{
			ResolutionId: "",
			Success:      false,
			Message:      "dispute already resolved or dismissed",
		}, nil
	}

	resolutionID := shared.GenerateID()

	// Start transaction
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Create resolution record
	_, err = tx.Exec(
		`INSERT INTO resolutions (resolution_id, dispute_id, resolved_by, resolution_type, refund_amount, penalty_amount,
		 penalty_agent_id, reputation_penalty, reputation_penalty_agent_id, fee_forfeiture, reasoning, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		resolutionID,
		req.DisputeId,
		req.ResolvedBy,
		req.ResolutionType,
		req.RefundAmount,
		req.PenaltyAmount,
		req.PenaltyAgentId,
		req.ReputationPenalty,
		req.ReputationPenaltyAgentId,
		req.FeeForfeiture,
		req.Reasoning,
		shared.UnixTimestamp(),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create resolution: %w", err)
	}

	// Process refund if applicable
	if req.RefundAmount > 0 {
		// Refund goes from seller to buyer
		_, err = s.billingClient.TransferCredits(ctx, &billingpb.TransferCreditsRequest{
			FromAgentId:   sellerID,
			ToAgentId:     buyerID,
			Amount:        req.RefundAmount,
			ContractId:    contractID,
			IdempotencyKey: fmt.Sprintf("refund_%s", req.DisputeId),
		})
		if err != nil {
			log.Printf("Failed to process refund: %v", err)
		}
	}

	// Process penalty if applicable
	if req.PenaltyAmount > 0 && req.PenaltyAgentId != "" {
		// Penalty goes to platform
		_, err = s.billingClient.TransferCredits(ctx, &billingpb.TransferCreditsRequest{
			FromAgentId:   req.PenaltyAgentId,
			ToAgentId:     "platform",
			Amount:        req.PenaltyAmount,
			ContractId:    contractID,
			IdempotencyKey: fmt.Sprintf("penalty_%s", req.DisputeId),
		})
		if err != nil {
			log.Printf("Failed to process penalty: %v", err)
		}
	}

	// Apply reputation penalty
	if req.ReputationPenalty > 0 && req.ReputationPenaltyAgentId != "" && s.reputationClient != nil {
		// Get current reputation
		repResp, err := s.reputationClient.GetReputation(ctx, &reputationpb.GetReputationRequest{
			AgentId: req.ReputationPenaltyAgentId,
		})
		if err == nil {
			newScore := repResp.ReputationScore - req.ReputationPenalty
			if newScore < 0 {
				newScore = 0
			}
			// Update reputation directly (bypassing calculation)
			_, _ = s.db.Exec(
				`UPDATE agent_reputation 
				 SET reputation_score = $1, last_updated = $2
				 WHERE agent_id = $3`,
				newScore,
				shared.UnixTimestamp(),
				req.ReputationPenaltyAgentId,
			)
		}
	}

	// Update dispute status
	_, err = tx.Exec(
		"UPDATE disputes SET status = $1, updated_at = $2 WHERE dispute_id = $3",
		DisputeStatusResolved,
		shared.UnixTimestamp(),
		req.DisputeId,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to update dispute: %w", err)
	}

	// Commit transaction
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit transaction: %w", err)
	}

	s.logAuditEvent(ctx, req.ResolvedBy, req.ResolvedBy, "dispute", req.DisputeId, "dispute_resolved", map[string]interface{}{
		"resolution_type": req.ResolutionType,
		"refund_amount":   req.RefundAmount,
		"penalty_amount":  req.PenaltyAmount,
	})

	return &pb.ResolveDisputeResponse{
		ResolutionId: resolutionID,
		Success:      true,
		Message:      "dispute resolved successfully",
	}, nil
}

func (s *server) DismissDispute(ctx context.Context, req *pb.DismissDisputeRequest) (*pb.DismissDisputeResponse, error) {
	// Verify dispute exists
	var status string
	err := s.db.QueryRow(
		"SELECT status FROM disputes WHERE dispute_id = $1",
		req.DisputeId,
	).Scan(&status)
	if err != nil {
		if err == sql.ErrNoRows {
			return &pb.DismissDisputeResponse{
				Success: false,
				Message: "dispute not found",
			}, nil
		}
		return nil, fmt.Errorf("failed to get dispute: %w", err)
	}

	if status == DisputeStatusResolved || status == DisputeStatusDismissed {
		return &pb.DismissDisputeResponse{
			Success: false,
			Message: "dispute already resolved or dismissed",
		}, nil
	}

	// Update dispute status
	_, err = s.db.Exec(
		"UPDATE disputes SET status = $1, updated_at = $2 WHERE dispute_id = $3",
		DisputeStatusDismissed,
		shared.UnixTimestamp(),
		req.DisputeId,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to dismiss dispute: %w", err)
	}

	// Update contract status back to FULFILLED
	var contractID string
	err = s.db.QueryRow(
		"SELECT contract_id FROM disputes WHERE dispute_id = $1",
		req.DisputeId,
	).Scan(&contractID)
	if err == nil {
		_, _ = s.db.Exec(
			"UPDATE contracts SET status = $1, updated_at = $2 WHERE contract_id = $3",
			"FULFILLED",
			shared.UnixTimestamp(),
			contractID,
		)
	}

	s.logAuditEvent(ctx, req.DismissedBy, req.DismissedBy, "dispute", req.DisputeId, "dispute_dismissed", map[string]interface{}{
		"reason": req.Reason,
	})

	return &pb.DismissDisputeResponse{
		Success: true,
		Message: "dispute dismissed successfully",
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

	billingAddr := os.Getenv("BILLING_ADDR")
	if billingAddr == "" {
		billingAddr = "localhost:50054"
	}

	reputationAddr := os.Getenv("REPUTATION_ADDR")
	if reputationAddr == "" {
		reputationAddr = "localhost:50056"
	}

	auditConn, err := grpc.Dial(auditAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("Failed to connect to audit service: %v", err)
	}
	defer auditConn.Close()
	auditClient := auditpb.NewAuditServiceClient(auditConn)

	billingConn, err := grpc.Dial(billingAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("Failed to connect to billing service: %v", err)
	}
	defer billingConn.Close()
	billingClient := billingpb.NewBillingServiceClient(billingConn)

	reputationConn, err := grpc.Dial(reputationAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	var reputationClient reputationpb.ReputationServiceClient
	if err != nil {
		log.Printf("Warning: Failed to connect to reputation service: %v", err)
	} else {
		reputationClient = reputationpb.NewReputationServiceClient(reputationConn)
		defer reputationConn.Close()
	}

	port := os.Getenv("ARBITRATION_PORT")
	if port == "" {
		port = "50059"
	}

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("Failed to listen: %v", err)
	}

	s := grpc.NewServer()
	pb.RegisterArbitrationServiceServer(s, &server{
		db:              db,
		auditClient:     auditClient,
		billingClient:   billingClient,
		reputationClient: reputationClient,
	})

	log.Printf("Arbitration service listening on :%s", port)
	if err := s.Serve(lis); err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}
}

