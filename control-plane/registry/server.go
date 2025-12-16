package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net"
	"os"
	"strings"

	"github.com/a2a/control-plane/shared"
	pb "github.com/a2a/proto/registry"
	"google.golang.org/grpc"
)

type server struct {
	pb.UnimplementedRegistryServiceServer
	db *sql.DB
}

func (s *server) RegisterCapability(ctx context.Context, req *pb.RegisterCapabilityRequest) (*pb.RegisterCapabilityResponse, error) {
	capabilityID := shared.GenerateID()

	_, err := s.db.Exec(
		`INSERT INTO capabilities (capability_id, agent_id, name, description, input_schema, output_schema, price_credits, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		capabilityID,
		req.AgentId,
		req.Name,
		req.Description,
		req.InputSchema,
		req.OutputSchema,
		req.PriceCredits,
		shared.UnixTimestamp(),
	)
	if err != nil {
		return &pb.RegisterCapabilityResponse{
			CapabilityId: "",
			Success:      false,
			Message:      fmt.Sprintf("failed to register capability: %v", err),
		}, nil
	}

	return &pb.RegisterCapabilityResponse{
		CapabilityId: capabilityID,
		Success:     true,
		Message:     "capability registered successfully",
	}, nil
}

func (s *server) SearchCapabilities(ctx context.Context, req *pb.SearchCapabilitiesRequest) (*pb.SearchCapabilitiesResponse, error) {
	limit := req.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}

	// Build query with reputation and priority joins
	baseQuery := `SELECT c.capability_id, c.agent_id, c.name, c.description, c.input_schema, 
	              c.output_schema, c.price_credits, c.created_at,
	              COALESCE(r.reputation_score, 50) as agent_reputation,
	              COALESCE(t.priority_credits_spent, 0) as priority_boost
	              FROM capabilities c
	              LEFT JOIN agent_reputation r ON c.agent_id = r.agent_id
	              LEFT JOIN agent_tiers t ON c.agent_id = t.agent_id
	              WHERE 1=1`
	
	args := []interface{}{}
	argPos := 1

	// Add text search filter
	if req.Query != "" {
		searchTerm := "%" + strings.ToLower(req.Query) + "%"
		baseQuery += fmt.Sprintf(" AND (LOWER(c.name) LIKE $%d OR LOWER(c.description) LIKE $%d)", argPos, argPos)
		args = append(args, searchTerm)
		argPos++
	}

	// Add reputation filter
	if req.MinReputation > 0 {
		baseQuery += fmt.Sprintf(" AND COALESCE(r.reputation_score, 50) >= $%d", argPos)
		args = append(args, req.MinReputation)
		argPos++
	}

	// Add sorting
	sortBy := req.SortBy
	if sortBy == "" {
		sortBy = "created_at"
	}
	switch sortBy {
	case "reputation":
		// Sort by reputation, then priority boost, then created_at
		baseQuery += " ORDER BY COALESCE(r.reputation_score, 50) DESC, COALESCE(t.priority_credits_spent, 0) DESC, c.created_at DESC"
	case "price":
		baseQuery += " ORDER BY c.price_credits ASC, COALESCE(r.reputation_score, 50) DESC, COALESCE(t.priority_credits_spent, 0) DESC"
	case "priority":
		// Sort by priority boost first (for paid discovery ranking)
		baseQuery += " ORDER BY COALESCE(t.priority_credits_spent, 0) DESC, COALESCE(r.reputation_score, 50) DESC, c.created_at DESC"
	case "created_at":
		baseQuery += " ORDER BY c.created_at DESC"
	default:
		baseQuery += " ORDER BY c.created_at DESC"
	}

	// Add limit
	baseQuery += fmt.Sprintf(" LIMIT $%d", argPos)
	args = append(args, limit)

	rows, err := s.db.Query(baseQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to search capabilities: %w", err)
	}
	defer rows.Close()

	var capabilities []*pb.Capability
	for rows.Next() {
		var cap pb.Capability
		var reputation sql.NullInt32
		var priorityBoost sql.NullInt64
		err := rows.Scan(
			&cap.CapabilityId,
			&cap.AgentId,
			&cap.Name,
			&cap.Description,
			&cap.InputSchema,
			&cap.OutputSchema,
			&cap.PriceCredits,
			&cap.CreatedAt,
			&reputation,
			&priorityBoost,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan capability: %w", err)
		}
		if reputation.Valid {
			cap.AgentReputation = reputation.Int32
		} else {
			cap.AgentReputation = 50 // Default reputation
		}
		// Priority boost is used for sorting but not exposed in response
		_ = priorityBoost
		capabilities = append(capabilities, &cap)
	}

	return &pb.SearchCapabilitiesResponse{Capabilities: capabilities}, nil
}

func (s *server) GetCapability(ctx context.Context, req *pb.GetCapabilityRequest) (*pb.GetCapabilityResponse, error) {
	var cap pb.Capability
	var reputation sql.NullInt32
	err := s.db.QueryRow(
		`SELECT c.capability_id, c.agent_id, c.name, c.description, c.input_schema, c.output_schema, 
		 c.price_credits, c.created_at, COALESCE(r.reputation_score, 50) as agent_reputation
		 FROM capabilities c
		 LEFT JOIN agent_reputation r ON c.agent_id = r.agent_id
		 WHERE c.capability_id = $1`,
		req.CapabilityId,
	).Scan(
		&cap.CapabilityId,
		&cap.AgentId,
		&cap.Name,
		&cap.Description,
		&cap.InputSchema,
		&cap.OutputSchema,
		&cap.PriceCredits,
		&cap.CreatedAt,
		&reputation,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("capability not found")
		}
		return nil, fmt.Errorf("failed to get capability: %w", err)
	}

	if reputation.Valid {
		cap.AgentReputation = reputation.Int32
	} else {
		cap.AgentReputation = 50 // Default reputation
	}

	return &pb.GetCapabilityResponse{Capability: &cap}, nil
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

	port := os.Getenv("REGISTRY_PORT")
	if port == "" {
		port = "50052"
	}

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("Failed to listen: %v", err)
	}

	s := grpc.NewServer()
	pb.RegisterRegistryServiceServer(s, &server{db: db})

	log.Printf("Registry service listening on :%s", port)
	if err := s.Serve(lis); err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}
}

