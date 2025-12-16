package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"log"
	"net"
	"os"

	"github.com/a2a/control-plane/shared"
	pb "github.com/a2a/proto/identity"
	"google.golang.org/grpc"
)

type server struct {
	pb.UnimplementedIdentityServiceServer
	db *sql.DB
}

func (s *server) RegisterAgent(ctx context.Context, req *pb.RegisterAgentRequest) (*pb.RegisterAgentResponse, error) {
	// Decode public key
	publicKey, err := base64.StdEncoding.DecodeString(string(req.PublicKey))
	if err != nil {
		return &pb.RegisterAgentResponse{
			Success: false,
			Message: fmt.Sprintf("invalid public key encoding: %v", err),
		}, nil
	}

	// Validate public key size
	if len(publicKey) != 32 {
		return &pb.RegisterAgentResponse{
			Success: false,
			Message: "invalid public key size",
		}, nil
	}

	// Insert agent
	_, err = s.db.Exec(
		"INSERT INTO agents (agent_id, public_key, created_at) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING",
		req.AgentId,
		publicKey,
		shared.UnixTimestamp(),
	)
	if err != nil {
		return &pb.RegisterAgentResponse{
			Success: false,
			Message: fmt.Sprintf("failed to register agent: %v", err),
		}, nil
	}

	return &pb.RegisterAgentResponse{
		Success: true,
		Message: "agent registered successfully",
	}, nil
}

func (s *server) VerifySignature(ctx context.Context, req *pb.VerifySignatureRequest) (*pb.VerifySignatureResponse, error) {
	// Get agent's public key
	var publicKeyBytes []byte
	err := s.db.QueryRow("SELECT public_key FROM agents WHERE agent_id = $1", req.AgentId).Scan(&publicKeyBytes)
	if err != nil {
		if err == sql.ErrNoRows {
			return &pb.VerifySignatureResponse{Valid: false}, nil
		}
		return nil, fmt.Errorf("failed to get agent: %w", err)
	}

	// Decode signature
	signature, err := base64.StdEncoding.DecodeString(string(req.Signature))
	if err != nil {
		return &pb.VerifySignatureResponse{Valid: false}, nil
	}

	// Verify signature
	valid := shared.VerifySignature(publicKeyBytes, req.Message, signature)
	return &pb.VerifySignatureResponse{Valid: valid}, nil
}

func (s *server) GetAgent(ctx context.Context, req *pb.GetAgentRequest) (*pb.GetAgentResponse, error) {
	var publicKeyBytes []byte
	var createdAt int64
	err := s.db.QueryRow(
		"SELECT public_key, created_at FROM agents WHERE agent_id = $1",
		req.AgentId,
	).Scan(&publicKeyBytes, &createdAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("agent not found")
		}
		return nil, fmt.Errorf("failed to get agent: %w", err)
	}

	return &pb.GetAgentResponse{
		AgentId:   req.AgentId,
		PublicKey: []byte(base64.StdEncoding.EncodeToString(publicKeyBytes)),
		CreatedAt: createdAt,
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

	port := os.Getenv("IDENTITY_PORT")
	if port == "" {
		port = "50051"
	}

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("Failed to listen: %v", err)
	}

	s := grpc.NewServer()
	pb.RegisterIdentityServiceServer(s, &server{db: db})

	log.Printf("Identity service listening on :%s", port)
	if err := s.Serve(lis); err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}
}

