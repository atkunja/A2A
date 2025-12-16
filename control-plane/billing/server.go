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
	pb "github.com/a2a/proto/billing"
	auditpb "github.com/a2a/proto/audit"
	prioritypb "github.com/a2a/proto/priority"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const DefaultPlatformFeePercent = 5

type server struct {
	pb.UnimplementedBillingServiceServer
	db              *sql.DB
	auditClient     auditpb.AuditServiceClient
	priorityClient  prioritypb.PriorityServiceClient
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

func (s *server) GetBalance(ctx context.Context, req *pb.GetBalanceRequest) (*pb.GetBalanceResponse, error) {
	var balance int64
	err := s.db.QueryRow("SELECT balance FROM agent_balances WHERE agent_id = $1", req.AgentId).Scan(&balance)
	if err == sql.ErrNoRows {
		balance = 0
	} else if err != nil {
		return nil, fmt.Errorf("failed to get balance: %w", err)
	}

	return &pb.GetBalanceResponse{Balance: balance}, nil
}

func (s *server) GetUsage(ctx context.Context, req *pb.GetUsageRequest) (*pb.GetUsageResponse, error) {
	fromTS := req.FromTimestamp
	toTS := req.ToTimestamp
	if toTS == 0 {
		toTS = shared.UnixTimestamp()
	}

	rows, err := s.db.Query(
		`SELECT entry_id, agent_id, contract_id, amount, type, created_at
		 FROM ledger_entries 
		 WHERE agent_id = $1 AND created_at >= $2 AND created_at <= $3
		 ORDER BY created_at DESC`,
		req.AgentId,
		fromTS,
		toTS,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to query usage: %w", err)
	}
	defer rows.Close()

	var entries []*pb.LedgerEntry
	var totalSpent int64
	var totalEarned int64

	for rows.Next() {
		var entry pb.LedgerEntry
		err := rows.Scan(
			&entry.EntryId,
			&entry.AgentId,
			&entry.ContractId,
			&entry.Amount,
			&entry.Type,
			&entry.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan entry: %w", err)
		}

		if entry.Type == "DEBIT" {
			totalSpent += entry.Amount
		} else if entry.Type == "CREDIT" {
			totalEarned += entry.Amount
		}

		entries = append(entries, &entry)
	}

	return &pb.GetUsageResponse{
		Entries:    entries,
		TotalSpent: totalSpent,
		TotalEarned: totalEarned,
	}, nil
}

func (s *server) TransferCredits(ctx context.Context, req *pb.TransferCreditsRequest) (*pb.TransferCreditsResponse, error) {
	// Check idempotency
	if req.IdempotencyKey != "" {
		var existingID string
		err := s.db.QueryRow(
			"SELECT entry_id FROM ledger_entries WHERE contract_id = $1 AND type = 'DEBIT'",
			req.ContractId,
		).Scan(&existingID)
		if err == nil {
			// Transfer already processed
			var platformFee int64
			s.db.QueryRow(
				"SELECT amount FROM platform_fees WHERE contract_id = $1",
				req.ContractId,
			).Scan(&platformFee)
			return &pb.TransferCreditsResponse{
				Success:     true,
				Message:     "transfer already processed",
				PlatformFee: platformFee,
			}, nil
		}
	}

	// Get platform fee from agent tier
	var feePercent int32 = DefaultPlatformFeePercent
	if s.priorityClient != nil {
		tierResp, err := s.priorityClient.GetAgentTier(ctx, &prioritypb.GetAgentTierRequest{
			AgentId: req.ToAgentId,
		})
		if err == nil {
			feePercent = tierResp.PlatformFeePercent
		}
	}

	platformFee := (req.Amount * int64(feePercent)) / 100
	sellerAmount := req.Amount - platformFee

	// Start transaction
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Check buyer balance
	var buyerBalance int64
	err = tx.QueryRow("SELECT balance FROM agent_balances WHERE agent_id = $1 FOR UPDATE", req.FromAgentId).Scan(&buyerBalance)
	if err == sql.ErrNoRows {
		buyerBalance = 0
		// Initialize balance
		_, err = tx.Exec(
			"INSERT INTO agent_balances (agent_id, balance, updated_at) VALUES ($1, 0, $2)",
			req.FromAgentId,
			shared.UnixTimestamp(),
		)
		if err != nil {
			return nil, fmt.Errorf("failed to initialize buyer balance: %w", err)
		}
	} else if err != nil {
		return nil, fmt.Errorf("failed to get buyer balance: %w", err)
	}

	if buyerBalance < req.Amount {
		return &pb.TransferCreditsResponse{
			Success: false,
			Message: fmt.Sprintf("insufficient credits: required %d, available %d", req.Amount, buyerBalance),
		}, nil
	}

	// Update buyer balance
	_, err = tx.Exec(
		"UPDATE agent_balances SET balance = balance - $1, updated_at = $2 WHERE agent_id = $3",
		req.Amount,
		shared.UnixTimestamp(),
		req.FromAgentId,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to update buyer balance: %w", err)
	}

	// Update seller balance
	_, err = tx.Exec(
		`INSERT INTO agent_balances (agent_id, balance, updated_at) 
		 VALUES ($1, $2, $3)
		 ON CONFLICT (agent_id) DO UPDATE 
		 SET balance = agent_balances.balance + $2, updated_at = $3`,
		req.ToAgentId,
		sellerAmount,
		shared.UnixTimestamp(),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to update seller balance: %w", err)
	}

	// Create ledger entries
	debitEntryID := shared.GenerateID()
	_, err = tx.Exec(
		`INSERT INTO ledger_entries (entry_id, agent_id, contract_id, amount, type, created_at)
		 VALUES ($1, $2, $3, $4, 'DEBIT', $5)`,
		debitEntryID,
		req.FromAgentId,
		req.ContractId,
		req.Amount,
		shared.UnixTimestamp(),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create debit entry: %w", err)
	}

	creditEntryID := shared.GenerateID()
	_, err = tx.Exec(
		`INSERT INTO ledger_entries (entry_id, agent_id, contract_id, amount, type, created_at)
		 VALUES ($1, $2, $3, $4, 'CREDIT', $5)`,
		creditEntryID,
		req.ToAgentId,
		req.ContractId,
		sellerAmount,
		shared.UnixTimestamp(),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create credit entry: %w", err)
	}

	// Record platform fee
	if platformFee > 0 {
		feeID := shared.GenerateID()
		_, err = tx.Exec(
			`INSERT INTO platform_fees (fee_id, contract_id, amount, created_at)
			 VALUES ($1, $2, $3, $4)`,
			feeID,
			req.ContractId,
			platformFee,
			shared.UnixTimestamp(),
		)
		if err != nil {
			return nil, fmt.Errorf("failed to record platform fee: %w", err)
		}
	}

	// Commit transaction
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit transaction: %w", err)
	}

	// Log audit events
	s.logAuditEvent(ctx, "system", "billing", "billing", req.ContractId, "credits_transferred", map[string]interface{}{
		"from_agent_id": req.FromAgentId,
		"to_agent_id":   req.ToAgentId,
		"amount":        req.Amount,
		"platform_fee": platformFee,
	})

	return &pb.TransferCreditsResponse{
		Success:     true,
		Message:     "credits transferred successfully",
		PlatformFee: platformFee,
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

	auditAddr := os.Getenv("AUDIT_ADDR")
	if auditAddr == "" {
		auditAddr = "localhost:50055"
	}

	priorityAddr := os.Getenv("PRIORITY_ADDR")
	if priorityAddr == "" {
		priorityAddr = "localhost:50057"
	}

	auditConn, err := grpc.Dial(auditAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("Failed to connect to audit service: %v", err)
	}
	defer auditConn.Close()
	auditClient := auditpb.NewAuditServiceClient(auditConn)

	priorityConn, err := grpc.Dial(priorityAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	var priorityClient prioritypb.PriorityServiceClient
	if err != nil {
		log.Printf("Warning: Failed to connect to priority service: %v (using default fees)", err)
	} else {
		priorityClient = prioritypb.NewPriorityServiceClient(priorityConn)
		defer priorityConn.Close()
	}

	port := os.Getenv("BILLING_PORT")
	if port == "" {
		port = "50054"
	}

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("Failed to listen: %v", err)
	}

	s := grpc.NewServer()
	pb.RegisterBillingServiceServer(s, &server{
		db:             db,
		auditClient:    auditClient,
		priorityClient: priorityClient,
	})

	log.Printf("Billing service listening on :%s", port)
	if err := s.Serve(lis); err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}
}

