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
	pb "github.com/a2a/proto/priority"
	auditpb "github.com/a2a/proto/audit"
	billingpb "github.com/a2a/proto/billing"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const (
	TierFree    = "FREE"
	TierPaid    = "PAID"
	TierPremium = "PREMIUM"
)

type server struct {
	pb.UnimplementedPriorityServiceServer
	db            *sql.DB
	auditClient   auditpb.AuditServiceClient
	billingClient billingpb.BillingServiceClient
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

func (s *server) getOrCreateTier(agentID string) (*pb.GetAgentTierResponse, error) {
	var tier string
	var prioritySpent, totalVolume int64
	var rateLimit, feePercent int32

	err := s.db.QueryRow(
		`SELECT tier, priority_credits_spent, total_volume_credits, rate_limit_per_minute, platform_fee_percent
		 FROM agent_tiers WHERE agent_id = $1`,
		agentID,
	).Scan(&tier, &prioritySpent, &totalVolume, &rateLimit, &feePercent)

	if err == sql.ErrNoRows {
		// Initialize with FREE tier defaults
		tier = TierFree
		rateLimit = 10
		feePercent = 5
		_, err = s.db.Exec(
			`INSERT INTO agent_tiers (agent_id, tier, rate_limit_per_minute, platform_fee_percent, updated_at)
			 VALUES ($1, $2, $3, $4, $5)`,
			agentID,
			tier,
			rateLimit,
			feePercent,
			shared.UnixTimestamp(),
		)
		if err != nil {
			return nil, fmt.Errorf("failed to initialize tier: %w", err)
		}
	} else if err != nil {
		return nil, fmt.Errorf("failed to get tier: %w", err)
	}

	return &pb.GetAgentTierResponse{
		Tier:                tier,
		PriorityCreditsSpent: prioritySpent,
		TotalVolumeCredits:   totalVolume,
		RateLimitPerMinute:   rateLimit,
		PlatformFeePercent:   feePercent,
	}, nil
}

func (s *server) GetAgentTier(ctx context.Context, req *pb.GetAgentTierRequest) (*pb.GetAgentTierResponse, error) {
	return s.getOrCreateTier(req.AgentId)
}

func (s *server) SpendPriorityCredits(ctx context.Context, req *pb.SpendPriorityCreditsRequest) (*pb.SpendPriorityCreditsResponse, error) {
	// Deduct credits directly from agent balance (platform fee)
	// We'll handle this as a direct debit rather than a transfer
	tx, err := s.db.Begin()
	if err != nil {
		return &pb.SpendPriorityCreditsResponse{
			Success: false,
			Message: fmt.Sprintf("failed to begin transaction: %v", err),
		}, nil
	}
	defer tx.Rollback()

	// Check and update balance
	var balance int64
	err = tx.QueryRow("SELECT balance FROM agent_balances WHERE agent_id = $1 FOR UPDATE", req.AgentId).Scan(&balance)
	if err == sql.ErrNoRows {
		balance = 0
		_, err = tx.Exec("INSERT INTO agent_balances (agent_id, balance, updated_at) VALUES ($1, 0, $2)", req.AgentId, shared.UnixTimestamp())
		if err != nil {
			return &pb.SpendPriorityCreditsResponse{
				Success: false,
				Message: fmt.Sprintf("failed to initialize balance: %v", err),
			}, nil
		}
	} else if err != nil {
		return &pb.SpendPriorityCreditsResponse{
			Success: false,
			Message: fmt.Sprintf("failed to get balance: %v", err),
		}, nil
	}

	if balance < req.Credits {
		return &pb.SpendPriorityCreditsResponse{
			Success: false,
			Message: fmt.Sprintf("insufficient credits: required %d, available %d", req.Credits, balance),
		}, nil
	}

	// Deduct credits
	_, err = tx.Exec(
		"UPDATE agent_balances SET balance = balance - $1, updated_at = $2 WHERE agent_id = $3",
		req.Credits,
		shared.UnixTimestamp(),
		req.AgentId,
	)
	if err != nil {
		return &pb.SpendPriorityCreditsResponse{
			Success: false,
			Message: fmt.Sprintf("failed to deduct credits: %v", err),
		}, nil
	}

	// Create ledger entry for platform fee
	ledgerID := shared.GenerateID()
	_, err = tx.Exec(
		`INSERT INTO ledger_entries (entry_id, agent_id, contract_id, amount, type, created_at)
		 VALUES ($1, $2, $3, $4, 'DEBIT', $5)`,
		ledgerID,
		req.AgentId,
		req.ContractId,
		req.Credits,
		shared.UnixTimestamp(),
	)
	if err != nil {
		return &pb.SpendPriorityCreditsResponse{
			Success: false,
			Message: fmt.Sprintf("failed to create ledger entry: %v", err),
		}, nil
	}

	// Record platform fee (only if contract_id provided)
	if req.ContractId != "" {
		feeID := shared.GenerateID()
		_, err = tx.Exec(
			`INSERT INTO platform_fees (fee_id, contract_id, amount, created_at)
			 VALUES ($1, $2, $3, $4)`,
			feeID,
			req.ContractId,
			req.Credits,
			shared.UnixTimestamp(),
		)
		if err != nil {
			// Non-critical, log and continue
			log.Printf("Failed to record platform fee: %v", err)
		}
	}

	if err = tx.Commit(); err != nil {
		return &pb.SpendPriorityCreditsResponse{
			Success: false,
			Message: fmt.Sprintf("failed to commit transaction: %v", err),
		}, nil
	}

	// Record priority spending
	spendingID := shared.GenerateID()
	_, err = s.db.Exec(
		`INSERT INTO priority_spending (spending_id, agent_id, contract_id, spending_type, credits_spent, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		spendingID,
		req.AgentId,
		req.ContractId,
		req.SpendingType,
		req.Credits,
		shared.UnixTimestamp(),
	)
	if err != nil {
		return &pb.SpendPriorityCreditsResponse{
			Success: false,
			Message: fmt.Sprintf("failed to record spending: %v", err),
		}, nil
	}

	// Update agent tier priority spending
	_, err = s.db.Exec(
		`UPDATE agent_tiers 
		 SET priority_credits_spent = priority_credits_spent + $1, updated_at = $2
		 WHERE agent_id = $3`,
		req.Credits,
		shared.UnixTimestamp(),
		req.AgentId,
	)
	if err != nil {
		log.Printf("Failed to update priority spending: %v", err)
	}

	// Get remaining balance
	var newBalance int64
	err = s.db.QueryRow("SELECT balance FROM agent_balances WHERE agent_id = $1", req.AgentId).Scan(&newBalance)
	if err != nil {
		newBalance = 0
	}

	s.logAuditEvent(ctx, "agent", req.AgentId, "priority", spendingID, "priority_credits_spent", map[string]interface{}{
		"spending_type": req.SpendingType,
		"credits":       req.Credits,
		"contract_id":   req.ContractId,
	})

	return &pb.SpendPriorityCreditsResponse{
		Success:          true,
		Message:          "priority credits spent successfully",
		RemainingBalance: newBalance,
	}, nil
}

func (s *server) CheckRateLimit(ctx context.Context, req *pb.CheckRateLimitRequest) (*pb.CheckRateLimitResponse, error) {
	tier, err := s.getOrCreateTier(req.AgentId)
	if err != nil {
		return nil, err
	}

	// Sliding window: current minute
	now := time.Now()
	windowStart := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), now.Minute(), 0, 0, now.Location()).Unix()

	var requestCount int32
	err = s.db.QueryRow(
		`SELECT request_count FROM rate_limit_tracking 
		 WHERE agent_id = $1 AND window_start = $2`,
		req.AgentId,
		windowStart,
	).Scan(&requestCount)

	if err == sql.ErrNoRows {
		// Initialize window
		_, err = s.db.Exec(
			`INSERT INTO rate_limit_tracking (agent_id, window_start, request_count)
			 VALUES ($1, $2, 1)`,
			req.AgentId,
			windowStart,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to initialize rate limit: %w", err)
		}
		requestCount = 1
	} else if err != nil {
		return nil, fmt.Errorf("failed to check rate limit: %w", err)
	} else {
		// Increment counter
		_, err = s.db.Exec(
			`UPDATE rate_limit_tracking 
			 SET request_count = request_count + 1
			 WHERE agent_id = $1 AND window_start = $2`,
			req.AgentId,
			windowStart,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to increment rate limit: %w", err)
		}
		requestCount++
	}

	// Clean up old windows (older than 2 minutes)
	_, _ = s.db.Exec(
		`DELETE FROM rate_limit_tracking WHERE window_start < $1`,
		windowStart-120,
	)

	allowed := requestCount <= tier.RateLimitPerMinute
	remaining := tier.RateLimitPerMinute - requestCount
	if remaining < 0 {
		remaining = 0
	}

	return &pb.CheckRateLimitResponse{
		Allowed:          allowed,
		RemainingRequests: remaining,
		ResetInSeconds:   60 - int32(now.Second()),
	}, nil
}

func (s *server) UpgradeTier(ctx context.Context, req *pb.UpgradeTierRequest) (*pb.UpgradeTierResponse, error) {
	currentTier, err := s.getOrCreateTier(req.AgentId)
	if err != nil {
		return nil, err
	}

	// Validate tier upgrade path
	if req.TargetTier == TierPaid {
		// Can upgrade from FREE to PAID
		if currentTier.Tier != TierFree {
			return &pb.UpgradeTierResponse{
				Success: false,
				Message: fmt.Sprintf("cannot upgrade from %s to %s", currentTier.Tier, req.TargetTier),
			}, nil
		}
	} else if req.TargetTier == TierPremium {
		// Can upgrade from FREE or PAID to PREMIUM
		if currentTier.Tier == TierPremium {
			return &pb.UpgradeTierResponse{
				Success: false,
				Message: "already at premium tier",
			}, nil
		}
	} else {
		return &pb.UpgradeTierResponse{
			Success: false,
			Message: "invalid target tier",
		}, nil
	}

	// Update tier with new limits
	var newRateLimit int32
	var newFeePercent int32

	switch req.TargetTier {
	case TierPaid:
		newRateLimit = 50
		newFeePercent = 4
	case TierPremium:
		newRateLimit = 200
		newFeePercent = 3
	}

	_, err = s.db.Exec(
		`UPDATE agent_tiers 
		 SET tier = $1, rate_limit_per_minute = $2, platform_fee_percent = $3, updated_at = $4
		 WHERE agent_id = $5`,
		req.TargetTier,
		newRateLimit,
		newFeePercent,
		shared.UnixTimestamp(),
		req.AgentId,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to upgrade tier: %w", err)
	}

	s.logAuditEvent(ctx, "agent", req.AgentId, "tier", req.AgentId, "tier_upgraded", map[string]interface{}{
		"from_tier": currentTier.Tier,
		"to_tier":   req.TargetTier,
	})

	return &pb.UpgradeTierResponse{
		Success:  true,
		Message:  fmt.Sprintf("upgraded to %s tier", req.TargetTier),
		NewTier:  req.TargetTier,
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

	port := os.Getenv("PRIORITY_PORT")
	if port == "" {
		port = "50057"
	}

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("Failed to listen: %v", err)
	}

	s := grpc.NewServer()
	pb.RegisterPriorityServiceServer(s, &server{
		db:            db,
		auditClient:   auditClient,
		billingClient: billingClient,
	})

	log.Printf("Priority service listening on :%s", port)
	if err := s.Serve(lis); err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}
}

