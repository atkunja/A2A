package shared

import (
	"fmt"
	"log"

	"github.com/nats-io/nats.go"
)

func NewNATSConnection(url string) (*nats.Conn, error) {
	nc, err := nats.Connect(url)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to NATS: %w", err)
	}

	log.Println("Connected to NATS")
	return nc, nil
}

func NewJetStream(nc *nats.Conn) (nats.JetStreamContext, error) {
	js, err := nc.JetStream()
	if err != nil {
		return nil, fmt.Errorf("failed to create JetStream context: %w", err)
	}

	// Create streams if they don't exist
	_, err = js.AddStream(&nats.StreamConfig{
		Name:     "AGENT_INBOX",
		Subjects: []string{"agent.inbox.>"},
		Storage:  nats.FileStorage,
	})
	if err != nil && err.Error() != "stream name already in use" {
		return nil, fmt.Errorf("failed to create agent inbox stream: %w", err)
	}

	_, err = js.AddStream(&nats.StreamConfig{
		Name:     "CONTRACT_EVENTS",
		Subjects: []string{"contracts.events.>"},
		Storage:  nats.FileStorage,
	})
	if err != nil && err.Error() != "stream name already in use" {
		return nil, fmt.Errorf("failed to create contract events stream: %w", err)
	}

	log.Println("JetStream streams initialized")
	return js, nil
}

