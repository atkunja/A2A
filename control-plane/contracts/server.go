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
	pb "github.com/a2a/proto/contracts"
	auditpb "github.com/a2a/proto/audit"
	reputationpb "github.com/a2a/proto/reputation"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const (
	StatusDraft     = "DRAFT"
	StatusOffered   = "OFFERED"
	StatusAccepted  = "ACCEPTED"
	StatusRejected  = "REJECTED"
	StatusExecuting = "EXECUTING"
	StatusFulfilled = "FULFILLED"
	StatusDisputed  = "DISPUTED"
)

type server struct {
	pb.UnimplementedContractServiceServer
	db               *sql.DB
	auditClient      auditpb.AuditServiceClient
	reputationClient reputationpb.ReputationServiceClient
}

func (s *server) logAuditEvent(ctx context.Context, actorType, actorID, entityType, entityID, eventType string, payload interface{}) {
	payloadJSON, _ := json.Marshal(payload)
	_, err := s.auditClient.LogEvent(ctx, &auditpb.LogEventRequest{
		ActorType:  actorType,
		ActorId:    actorID,
		EntityType: entityType,
		EntityId:   entityID,
		EventType:  eventType,
		PayloadJson: string(payloadJSON),
	})
	if err != nil {
		log.Printf("Failed to log audit event: %v", err)
	}
}

func (s *server) validateTransition(currentStatus, newStatus string) error {
	validTransitions := map[string][]string{
		StatusDraft:     {StatusOffered},
		StatusOffered:   {StatusAccepted, StatusRejected},
		StatusAccepted:  {StatusExecuting},
		StatusExecuting: {StatusFulfilled},
		StatusRejected:  {},
		StatusFulfilled: {},
	}

	allowed, ok := validTransitions[currentStatus]
	if !ok {
		return fmt.Errorf("invalid current status: %s", currentStatus)
	}

	for _, allowedStatus := range allowed {
		if allowedStatus == newStatus {
			return nil
		}
	}

	return fmt.Errorf("invalid transition from %s to %s", currentStatus, newStatus)
}

func (s *server) OfferContract(ctx context.Context, req *pb.OfferContractRequest) (*pb.OfferContractResponse, error) {
	contractID := shared.GenerateID()

	// Check idempotency
	if req.IdempotencyKey != "" {
		var existingID string
		err := s.db.QueryRow(
			"SELECT contract_id FROM contracts WHERE idempotency_key = $1",
			req.IdempotencyKey,
		).Scan(&existingID)
		if err == nil {
			return &pb.OfferContractResponse{
				ContractId: existingID,
				Success:    true,
				Message:    "contract already exists",
			}, nil
		}
	}

	_, err := s.db.Exec(
		`INSERT INTO contracts (contract_id, buyer_agent_id, seller_agent_id, capability_id, price_credits, status, idempotency_key, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		contractID,
		req.BuyerAgentId,
		req.SellerAgentId,
		req.CapabilityId,
		req.PriceCredits,
		StatusOffered,
		req.IdempotencyKey,
		shared.UnixTimestamp(),
		shared.UnixTimestamp(),
	)
	if err != nil {
		return &pb.OfferContractResponse{
			ContractId: "",
			Success:    false,
			Message:    fmt.Sprintf("failed to create contract: %v", err),
		}, nil
	}

	s.logAuditEvent(ctx, "agent", req.BuyerAgentId, "contract", contractID, "contract_offered", map[string]interface{}{
		"buyer_agent_id":  req.BuyerAgentId,
		"seller_agent_id": req.SellerAgentId,
		"capability_id":   req.CapabilityId,
		"price_credits":   req.PriceCredits,
	})

	return &pb.OfferContractResponse{
		ContractId: contractID,
		Success:    true,
		Message:    "contract offered successfully",
	}, nil
}

func (s *server) AcceptContract(ctx context.Context, req *pb.AcceptContractRequest) (*pb.AcceptContractResponse, error) {
	var currentStatus string
	var buyerAgentID string
	var priceCredits int64
	err := s.db.QueryRow(
		"SELECT status, buyer_agent_id, price_credits FROM contracts WHERE contract_id = $1 AND seller_agent_id = $2",
		req.ContractId,
		req.AgentId,
	).Scan(&currentStatus, &buyerAgentID, &priceCredits)
	if err != nil {
		if err == sql.ErrNoRows {
			return &pb.AcceptContractResponse{
				Success: false,
				Message: "contract not found or unauthorized",
			}, nil
		}
		return nil, fmt.Errorf("failed to get contract: %w", err)
	}

	if err := s.validateTransition(currentStatus, StatusAccepted); err != nil {
		return &pb.AcceptContractResponse{
			Success: false,
			Message: err.Error(),
		}, nil
	}

	// Check buyer balance
	var balance int64
	err = s.db.QueryRow("SELECT balance FROM agent_balances WHERE agent_id = $1", buyerAgentID).Scan(&balance)
	if err == sql.ErrNoRows {
		balance = 0
	} else if err != nil {
		return nil, fmt.Errorf("failed to check balance: %w", err)
	}

	if balance < priceCredits {
		return &pb.AcceptContractResponse{
			Success: false,
			Message: fmt.Sprintf("insufficient credits: required %d, available %d", priceCredits, balance),
		}, nil
	}

	// Update contract status
	_, err = s.db.Exec(
		"UPDATE contracts SET status = $1, updated_at = $2 WHERE contract_id = $3",
		StatusAccepted,
		shared.UnixTimestamp(),
		req.ContractId,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to update contract: %w", err)
	}

	s.logAuditEvent(ctx, "agent", req.AgentId, "contract", req.ContractId, "contract_accepted", map[string]interface{}{
		"price_credits": priceCredits,
	})

	return &pb.AcceptContractResponse{
		Success: true,
		Message: "contract accepted successfully",
	}, nil
}

func (s *server) RejectContract(ctx context.Context, req *pb.RejectContractRequest) (*pb.RejectContractResponse, error) {
	var currentStatus string
	err := s.db.QueryRow(
		"SELECT status FROM contracts WHERE contract_id = $1 AND seller_agent_id = $2",
		req.ContractId,
		req.AgentId,
	).Scan(&currentStatus)
	if err != nil {
		if err == sql.ErrNoRows {
			return &pb.RejectContractResponse{
				Success: false,
				Message: "contract not found or unauthorized",
			}, nil
		}
		return nil, fmt.Errorf("failed to get contract: %w", err)
	}

	if err := s.validateTransition(currentStatus, StatusRejected); err != nil {
		return &pb.RejectContractResponse{
			Success: false,
			Message: err.Error(),
		}, nil
	}

	_, err = s.db.Exec(
		"UPDATE contracts SET status = $1, updated_at = $2 WHERE contract_id = $3",
		StatusRejected,
		shared.UnixTimestamp(),
		req.ContractId,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to update contract: %w", err)
	}

	s.logAuditEvent(ctx, "agent", req.AgentId, "contract", req.ContractId, "contract_rejected", nil)

	return &pb.RejectContractResponse{
		Success: true,
		Message: "contract rejected successfully",
	}, nil
}

func (s *server) FulfillContract(ctx context.Context, req *pb.FulfillContractRequest) (*pb.FulfillContractResponse, error) {
	// Check idempotency for fulfillment
	if req.IdempotencyKey != "" {
		var existingStatus string
		err := s.db.QueryRow(
			"SELECT status FROM contracts WHERE contract_id = $1 AND result_json IS NOT NULL",
			req.ContractId,
		).Scan(&existingStatus)
		if err == nil && existingStatus == StatusFulfilled {
			return &pb.FulfillContractResponse{
				Success: true,
				Message: "contract already fulfilled",
			}, nil
		}
	}

	var currentStatus string
	var buyerAgentID string
	var sellerAgentID string
	var priceCredits int64
	err := s.db.QueryRow(
		"SELECT status, buyer_agent_id, seller_agent_id, price_credits FROM contracts WHERE contract_id = $1 AND seller_agent_id = $2",
		req.ContractId,
		req.AgentId,
	).Scan(&currentStatus, &buyerAgentID, &sellerAgentID, &priceCredits)
	if err != nil {
		if err == sql.ErrNoRows {
			return &pb.FulfillContractResponse{
				Success: false,
				Message: "contract not found or unauthorized",
			}, nil
		}
		return nil, fmt.Errorf("failed to get contract: %w", err)
	}

	// Can fulfill from ACCEPTED or EXECUTING
	if currentStatus != StatusAccepted && currentStatus != StatusExecuting {
		return &pb.FulfillContractResponse{
			Success: false,
			Message: fmt.Sprintf("cannot fulfill contract in status %s", currentStatus),
		}, nil
	}

	// Update contract with result
	_, err = s.db.Exec(
		"UPDATE contracts SET status = $1, result_json = $2, updated_at = $3 WHERE contract_id = $4",
		StatusFulfilled,
		req.ResultJson,
		shared.UnixTimestamp(),
		req.ContractId,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to update contract: %w", err)
	}

	// Recalculate reputation for both buyer and seller
	if s.reputationClient != nil {
		_, err = s.reputationClient.CalculateReputation(ctx, &reputationpb.CalculateReputationRequest{
			AgentId: buyerAgentID,
		})
		if err != nil {
			log.Printf("Failed to recalculate buyer reputation: %v", err)
		}

		_, err = s.reputationClient.CalculateReputation(ctx, &reputationpb.CalculateReputationRequest{
			AgentId: sellerAgentID,
		})
		if err != nil {
			log.Printf("Failed to recalculate seller reputation: %v", err)
		}
	}

	// Transfer credits (this will be handled by billing service via gateway)
	s.logAuditEvent(ctx, "agent", req.AgentId, "contract", req.ContractId, "contract_fulfilled", map[string]interface{}{
		"result_json": req.ResultJson,
	})

	return &pb.FulfillContractResponse{
		Success: true,
		Message: "contract fulfilled successfully",
	}, nil
}

func (s *server) GetContract(ctx context.Context, req *pb.GetContractRequest) (*pb.GetContractResponse, error) {
	var contract pb.Contract
	var resultJSON sql.NullString
	err := s.db.QueryRow(
		`SELECT contract_id, buyer_agent_id, seller_agent_id, capability_id, price_credits, status, 
		 idempotency_key, created_at, updated_at, result_json
		 FROM contracts WHERE contract_id = $1`,
		req.ContractId,
	).Scan(
		&contract.ContractId,
		&contract.BuyerAgentId,
		&contract.SellerAgentId,
		&contract.CapabilityId,
		&contract.PriceCredits,
		&contract.Status,
		&contract.IdempotencyKey,
		&contract.CreatedAt,
		&contract.UpdatedAt,
		&resultJSON,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("contract not found")
		}
		return nil, fmt.Errorf("failed to get contract: %w", err)
	}

	if resultJSON.Valid {
		contract.ResultJson = resultJSON.String
	}

	return &pb.GetContractResponse{Contract: &contract}, nil
}

func (s *server) ListContracts(ctx context.Context, req *pb.ListContractsRequest) (*pb.ListContractsResponse, error) {
	limit := req.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}

	var rows *sql.Rows
	var err error

	query := `SELECT contract_id, buyer_agent_id, seller_agent_id, capability_id, price_credits, status, 
			  idempotency_key, created_at, updated_at, result_json
			  FROM contracts WHERE 1=1`
	args := []interface{}{}
	argPos := 1

	if req.AgentId != "" {
		query += fmt.Sprintf(" AND (buyer_agent_id = $%d OR seller_agent_id = $%d)", argPos, argPos)
		args = append(args, req.AgentId)
		argPos++
	}

	if req.Status != "" {
		query += fmt.Sprintf(" AND status = $%d", argPos)
		args = append(args, req.Status)
		argPos++
	}

	query += " ORDER BY created_at DESC"
	query += fmt.Sprintf(" LIMIT $%d", argPos)
	args = append(args, limit)

	rows, err = s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query contracts: %w", err)
	}
	defer rows.Close()

	var contracts []*pb.Contract
	for rows.Next() {
		var contract pb.Contract
		var resultJSON sql.NullString
		err := rows.Scan(
			&contract.ContractId,
			&contract.BuyerAgentId,
			&contract.SellerAgentId,
			&contract.CapabilityId,
			&contract.PriceCredits,
			&contract.Status,
			&contract.IdempotencyKey,
			&contract.CreatedAt,
			&contract.UpdatedAt,
			&resultJSON,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan contract: %w", err)
		}
		if resultJSON.Valid {
			contract.ResultJson = resultJSON.String
		}
		contracts = append(contracts, &contract)
	}

	return &pb.ListContractsResponse{Contracts: contracts}, nil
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

	auditAddr := os.Getenv("AUDIT_ADDR")
	if auditAddr == "" {
		auditAddr = "localhost:50055"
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

	reputationConn, err := grpc.Dial(reputationAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Printf("Warning: Failed to connect to reputation service: %v (reputation updates will be skipped)", err)
	}
	var reputationClient reputationpb.ReputationServiceClient
	if reputationConn != nil {
		reputationClient = reputationpb.NewReputationServiceClient(reputationConn)
		defer reputationConn.Close()
	}

	port := os.Getenv("CONTRACTS_PORT")
	if port == "" {
		port = "50053"
	}

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("Failed to listen: %v", err)
	}

	s := grpc.NewServer()
	pb.RegisterContractServiceServer(s, &server{
		db:               db,
		auditClient:      auditClient,
		reputationClient: reputationClient,
	})

	log.Printf("Contracts service listening on :%s", port)
	if err := s.Serve(lis); err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}
}

