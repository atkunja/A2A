package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net"
	"os"

	"github.com/a2a/control-plane/shared"
	pb "github.com/a2a/proto/audit"
	"google.golang.org/grpc"
)

type server struct {
	pb.UnimplementedAuditServiceServer
	db *sql.DB
}

func (s *server) LogEvent(ctx context.Context, req *pb.LogEventRequest) (*pb.LogEventResponse, error) {
	eventID := shared.GenerateID()

	_, err := s.db.Exec(
		`INSERT INTO audit_events (event_id, created_at, actor_type, actor_id, entity_type, entity_id, event_type, payload_json)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		eventID,
		shared.UnixTimestamp(),
		req.ActorType,
		req.ActorId,
		req.EntityType,
		req.EntityId,
		req.EventType,
		req.PayloadJson,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to log event: %w", err)
	}

	return &pb.LogEventResponse{
		EventId: eventID,
		Success: true,
	}, nil
}

func (s *server) QueryEvents(ctx context.Context, req *pb.QueryEventsRequest) (*pb.QueryEventsResponse, error) {
	limit := req.Limit
	if limit <= 0 || limit > 1000 {
		limit = 100
	}

	var rows *sql.Rows
	var err error

	if req.EntityType != "" && req.EntityId != "" {
		rows, err = s.db.Query(
			`SELECT event_id, created_at, actor_type, actor_id, entity_type, entity_id, event_type, payload_json
			 FROM audit_events 
			 WHERE entity_type = $1 AND entity_id = $2
			 ORDER BY created_at DESC
			 LIMIT $3`,
			req.EntityType,
			req.EntityId,
			limit,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT event_id, created_at, actor_type, actor_id, entity_type, entity_id, event_type, payload_json
			 FROM audit_events 
			 ORDER BY created_at DESC
			 LIMIT $1`,
			limit,
		)
	}

	if err != nil {
		return nil, fmt.Errorf("failed to query events: %w", err)
	}
	defer rows.Close()

	var events []*pb.AuditEvent
	for rows.Next() {
		var event pb.AuditEvent
		err := rows.Scan(
			&event.EventId,
			&event.CreatedAt,
			&event.ActorType,
			&event.ActorId,
			&event.EntityType,
			&event.EntityId,
			&event.EventType,
			&event.PayloadJson,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan event: %w", err)
		}
		events = append(events, &event)
	}

	return &pb.QueryEventsResponse{Events: events}, nil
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

	port := os.Getenv("AUDIT_PORT")
	if port == "" {
		port = "50055"
	}

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("Failed to listen: %v", err)
	}

	s := grpc.NewServer()
	pb.RegisterAuditServiceServer(s, &server{db: db})

	log.Printf("Audit service listening on :%s", port)
	if err := s.Serve(lis); err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}
}

