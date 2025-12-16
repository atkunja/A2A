package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/a2a/control-plane/shared"
	pb "github.com/a2a/proto/contracts"
	auditpb "github.com/a2a/proto/audit"
	billingpb "github.com/a2a/proto/billing"
	registrypb "github.com/a2a/proto/registry"
	identitypb "github.com/a2a/proto/identity"
	reputationpb "github.com/a2a/proto/reputation"
	prioritypb "github.com/a2a/proto/priority"
	sessionspb "github.com/a2a/proto/sessions"
	arbitrationpb "github.com/a2a/proto/arbitration"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type GatewayServer struct {
	identityClient   identitypb.IdentityServiceClient
	registryClient   registrypb.RegistryServiceClient
	contractClient   pb.ContractServiceClient
	billingClient    billingpb.BillingServiceClient
	auditClient      auditpb.AuditServiceClient
	reputationClient reputationpb.ReputationServiceClient
	priorityClient   prioritypb.PriorityServiceClient
	sessionClient    sessionspb.SessionServiceClient
	arbitrationClient arbitrationpb.ArbitrationServiceClient
	redisClient      *redis.Client
}

func NewGatewayServer() (*GatewayServer, error) {
	identityAddr := os.Getenv("IDENTITY_ADDR")
	if identityAddr == "" {
		identityAddr = "localhost:50051"
	}

	registryAddr := os.Getenv("REGISTRY_ADDR")
	if registryAddr == "" {
		registryAddr = "localhost:50052"
	}

	contractAddr := os.Getenv("CONTRACTS_ADDR")
	if contractAddr == "" {
		contractAddr = "localhost:50053"
	}

	billingAddr := os.Getenv("BILLING_ADDR")
	if billingAddr == "" {
		billingAddr = "localhost:50054"
	}

	auditAddr := os.Getenv("AUDIT_ADDR")
	if auditAddr == "" {
		auditAddr = "localhost:50055"
	}

	reputationAddr := os.Getenv("REPUTATION_ADDR")
	if reputationAddr == "" {
		reputationAddr = "localhost:50056"
	}

	priorityAddr := os.Getenv("PRIORITY_ADDR")
	if priorityAddr == "" {
		priorityAddr = "localhost:50057"
	}

	sessionsAddr := os.Getenv("SESSIONS_ADDR")
	if sessionsAddr == "" {
		sessionsAddr = "localhost:50058"
	}

	arbitrationAddr := os.Getenv("ARBITRATION_ADDR")
	if arbitrationAddr == "" {
		arbitrationAddr = "localhost:50059"
	}

	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = "localhost:6379"
	}

	// Connect to services
	identityConn, err := grpc.Dial(identityAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("failed to connect to identity service: %w", err)
	}

	registryConn, err := grpc.Dial(registryAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("failed to connect to registry service: %w", err)
	}

	contractConn, err := grpc.Dial(contractAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("failed to connect to contract service: %w", err)
	}

	billingConn, err := grpc.Dial(billingAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("failed to connect to billing service: %w", err)
	}

	auditConn, err := grpc.Dial(auditAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("failed to connect to audit service: %w", err)
	}

	reputationConn, err := grpc.Dial(reputationAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("failed to connect to reputation service: %w", err)
	}

	priorityConn, err := grpc.Dial(priorityAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Printf("Warning: Failed to connect to priority service: %v (rate limiting disabled)", err)
	}

	sessionsConn, err := grpc.Dial(sessionsAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Printf("Warning: Failed to connect to sessions service: %v", err)
	}

	arbitrationConn, err := grpc.Dial(arbitrationAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Printf("Warning: Failed to connect to arbitration service: %v", err)
	}

	redisClient, err := shared.NewRedisClient(redisAddr)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to redis: %w", err)
	}

	var priorityClient prioritypb.PriorityServiceClient
	if priorityConn != nil {
		priorityClient = prioritypb.NewPriorityServiceClient(priorityConn)
	}

	var sessionClient sessionspb.SessionServiceClient
	if sessionsConn != nil {
		sessionClient = sessionspb.NewSessionServiceClient(sessionsConn)
	}

	var arbitrationClient arbitrationpb.ArbitrationServiceClient
	if arbitrationConn != nil {
		arbitrationClient = arbitrationpb.NewArbitrationServiceClient(arbitrationConn)
	}

	return &GatewayServer{
		identityClient:    identitypb.NewIdentityServiceClient(identityConn),
		registryClient:    registrypb.NewRegistryServiceClient(registryConn),
		contractClient:    pb.NewContractServiceClient(contractConn),
		billingClient:     billingpb.NewBillingServiceClient(billingConn),
		auditClient:       auditpb.NewAuditServiceClient(auditConn),
		reputationClient:  reputationpb.NewReputationServiceClient(reputationConn),
		priorityClient:    priorityClient,
		sessionClient:     sessionClient,
		arbitrationClient: arbitrationClient,
		redisClient:       redisClient,
	}, nil
}

func (g *GatewayServer) verifySignature(ctx context.Context, agentID string, message []byte, signature []byte) (bool, error) {
	// Check nonce in signed envelope
	// For now, we'll verify the signature
	resp, err := g.identityClient.VerifySignature(ctx, &identitypb.VerifySignatureRequest{
		AgentId:   agentID,
		Message:   message,
		Signature: signature,
	})
	if err != nil {
		return false, err
	}
	return resp.Valid, nil
}

// Agent registration
func (g *GatewayServer) handleRegisterAgent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		AgentID  string `json:"agent_id"`
		PublicKey string `json:"public_key"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.identityClient.RegisterAgent(r.Context(), &identitypb.RegisterAgentRequest{
		AgentId:   req.AgentID,
		PublicKey: []byte(req.PublicKey),
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to register agent: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// Capability endpoints
func (g *GatewayServer) handleRegisterCapability(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		AgentID      string `json:"agent_id"`
		Name         string `json:"name"`
		Description  string `json:"description"`
		InputSchema  string `json:"input_schema"`
		OutputSchema string `json:"output_schema"`
		PriceCredits int64  `json:"price_credits"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.registryClient.RegisterCapability(r.Context(), &registrypb.RegisterCapabilityRequest{
		AgentId:      req.AgentID,
		Name:         req.Name,
		Description:  req.Description,
		InputSchema:  req.InputSchema,
		OutputSchema: req.OutputSchema,
		PriceCredits: req.PriceCredits,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to register capability: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleSearchCapabilities(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	query := r.URL.Query().Get("query")
	limitStr := r.URL.Query().Get("limit")
	limit := int32(20)
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil {
			limit = int32(l)
		}
	}

	minReputationStr := r.URL.Query().Get("min_reputation")
	minReputation := int32(0)
	if minReputationStr != "" {
		if mr, err := strconv.Atoi(minReputationStr); err == nil {
			minReputation = int32(mr)
		}
	}

	sortBy := r.URL.Query().Get("sort_by")

	resp, err := g.registryClient.SearchCapabilities(r.Context(), &registrypb.SearchCapabilitiesRequest{
		Query:         query,
		Limit:         limit,
		MinReputation: minReputation,
		SortBy:        sortBy,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to search capabilities: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleGetCapability(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	pathParts := strings.Split(r.URL.Path, "/")
	if len(pathParts) < 3 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	capabilityID := pathParts[len(pathParts)-1]

	resp, err := g.registryClient.GetCapability(r.Context(), &registrypb.GetCapabilityRequest{
		CapabilityId: capabilityID,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to get capability: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// Contract endpoints
func (g *GatewayServer) handleOfferContract(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		BuyerAgentID  string `json:"buyer_agent_id"`
		SellerAgentID string `json:"seller_agent_id"`
		CapabilityID  string `json:"capability_id"`
		PriceCredits  int64  `json:"price_credits"`
		IdempotencyKey string `json:"idempotency_key,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.contractClient.OfferContract(r.Context(), &pb.OfferContractRequest{
		BuyerAgentId:   req.BuyerAgentID,
		SellerAgentId:  req.SellerAgentID,
		CapabilityId:   req.CapabilityID,
		PriceCredits:   req.PriceCredits,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to offer contract: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	// Return contract_id in the expected format
	json.NewEncoder(w).Encode(map[string]interface{}{
		"contract_id": resp.ContractId,
		"success":     resp.Success,
		"message":     resp.Message,
	})
}

func (g *GatewayServer) handleAcceptContract(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(pathParts) < 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	contractID := pathParts[1]

	var req struct {
		AgentID string `json:"agent_id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.contractClient.AcceptContract(r.Context(), &pb.AcceptContractRequest{
		ContractId: contractID,
		AgentId:    req.AgentID,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to accept contract: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleRejectContract(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(pathParts) < 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	contractID := pathParts[1]

	var req struct {
		AgentID string `json:"agent_id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.contractClient.RejectContract(r.Context(), &pb.RejectContractRequest{
		ContractId: contractID,
		AgentId:    req.AgentID,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to reject contract: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleFulfillContract(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(pathParts) < 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	contractID := pathParts[1]

	var req struct {
		AgentID        string `json:"agent_id"`
		ResultJSON     string `json:"result_json"`
		IdempotencyKey string `json:"idempotency_key,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	// Accept contract first if needed
	contractResp, err := g.contractClient.GetContract(r.Context(), &pb.GetContractRequest{
		ContractId: contractID,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to get contract: %v", err), http.StatusInternalServerError)
		return
	}

	contract := contractResp.Contract
	if contract.Status == "OFFERED" {
		// Auto-accept if seller is fulfilling
		_, err = g.contractClient.AcceptContract(r.Context(), &pb.AcceptContractRequest{
			ContractId: contractID,
			AgentId:    req.AgentID,
		})
		if err != nil {
			log.Printf("Failed to auto-accept contract: %v", err)
		}
	}

	// Fulfill contract
	fulfillResp, err := g.contractClient.FulfillContract(r.Context(), &pb.FulfillContractRequest{
		ContractId:    contractID,
		AgentId:       req.AgentID,
		ResultJson:    req.ResultJSON,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to fulfill contract: %v", err), http.StatusInternalServerError)
		return
	}

	// Transfer credits on fulfillment
	if fulfillResp.Success {
		// Re-fetch contract to get updated status
		updatedContractResp, err := g.contractClient.GetContract(r.Context(), &pb.GetContractRequest{
			ContractId: contractID,
		})
		if err == nil && updatedContractResp.Contract.Status == "FULFILLED" {
			// Only transfer if this is the first fulfillment (idempotency check)
			transferResp, err := g.billingClient.TransferCredits(r.Context(), &billingpb.TransferCreditsRequest{
				FromAgentId:   contract.BuyerAgentId,
				ToAgentId:     contract.SellerAgentId,
				Amount:        contract.PriceCredits,
				ContractId:    contractID,
				IdempotencyKey: req.IdempotencyKey + "_transfer",
			})
			if err != nil {
				log.Printf("Failed to transfer credits: %v", err)
			} else {
				log.Printf("Credits transferred: %d, Platform fee: %d", contract.PriceCredits, transferResp.PlatformFee)
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(fulfillResp)
}

func (g *GatewayServer) handleGetContract(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(pathParts) < 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	contractID := pathParts[1]

	resp, err := g.contractClient.GetContract(r.Context(), &pb.GetContractRequest{
		ContractId: contractID,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to get contract: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	// Convert contract to expected format
	contract := resp.Contract
	json.NewEncoder(w).Encode(map[string]interface{}{
		"contract": map[string]interface{}{
			"contract_id":     contract.ContractId,
			"buyer_agent_id":  contract.BuyerAgentId,
			"seller_agent_id": contract.SellerAgentId,
			"capability_id":   contract.CapabilityId,
			"price_credits":   contract.PriceCredits,
			"status":          contract.Status,
			"idempotency_key": contract.IdempotencyKey,
			"created_at":       contract.CreatedAt,
			"updated_at":       contract.UpdatedAt,
			"result_json":      contract.ResultJson,
		},
	})
}

func (g *GatewayServer) handleListContracts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	agentID := r.URL.Query().Get("agent_id")
	status := r.URL.Query().Get("status")
	limitStr := r.URL.Query().Get("limit")
	limit := int32(20)
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil {
			limit = int32(l)
		}
	}

	resp, err := g.contractClient.ListContracts(r.Context(), &pb.ListContractsRequest{
		AgentId: agentID,
		Status:  status,
		Limit:   limit,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to list contracts: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// Billing endpoints
func (g *GatewayServer) handleGetBalance(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	pathParts := strings.Split(r.URL.Path, "/")
	if len(pathParts) < 3 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	agentID := pathParts[len(pathParts)-1]

	resp, err := g.billingClient.GetBalance(r.Context(), &billingpb.GetBalanceRequest{
		AgentId: agentID,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to get balance: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleGetUsage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	pathParts := strings.Split(r.URL.Path, "/")
	if len(pathParts) < 3 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	agentID := pathParts[len(pathParts)-1]

	fromTS := int64(0)
	toTS := int64(0)
	if fromStr := r.URL.Query().Get("from"); fromStr != "" {
		if ts, err := strconv.ParseInt(fromStr, 10, 64); err == nil {
			fromTS = ts
		}
	}
	if toStr := r.URL.Query().Get("to"); toStr != "" {
		if ts, err := strconv.ParseInt(toStr, 10, 64); err == nil {
			toTS = ts
		}
	}

	resp, err := g.billingClient.GetUsage(r.Context(), &billingpb.GetUsageRequest{
		AgentId:       agentID,
		FromTimestamp: fromTS,
		ToTimestamp:   toTS,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to get usage: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// Audit endpoints
func (g *GatewayServer) handleQueryAudit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	entityType := r.URL.Query().Get("entity_type")
	entityID := r.URL.Query().Get("entity_id")
	limitStr := r.URL.Query().Get("limit")
	limit := int32(100)
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil {
			limit = int32(l)
		}
	}

	resp, err := g.auditClient.QueryEvents(r.Context(), &auditpb.QueryEventsRequest{
		EntityType: entityType,
		EntityId:   entityID,
		Limit:      limit,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to query audit: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// Reputation endpoints
func (g *GatewayServer) handleGetReputation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	pathParts := strings.Split(r.URL.Path, "/")
	if len(pathParts) < 3 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	agentID := pathParts[len(pathParts)-1]

	resp, err := g.reputationClient.GetReputation(r.Context(), &reputationpb.GetReputationRequest{
		AgentId: agentID,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to get reputation: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleRateContract(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		ContractID   string `json:"contract_id"`
		RaterAgentID string `json:"rater_agent_id"`
		RatedAgentID string `json:"rated_agent_id"`
		Rating       int32  `json:"rating"`
		Comment      string `json:"comment,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.reputationClient.RateContract(r.Context(), &reputationpb.RateContractRequest{
		ContractId:   req.ContractID,
		RaterAgentId: req.RaterAgentID,
		RatedAgentId: req.RatedAgentID,
		Rating:       req.Rating,
		Comment:      req.Comment,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to rate contract: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// Priority endpoints
func (g *GatewayServer) handleGetTier(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(pathParts) < 3 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	agentID := pathParts[2]

	if g.priorityClient == nil {
		http.Error(w, "Priority service not available", http.StatusServiceUnavailable)
		return
	}

	resp, err := g.priorityClient.GetAgentTier(r.Context(), &prioritypb.GetAgentTierRequest{
		AgentId: agentID,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to get tier: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleSpendPriority(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if g.priorityClient == nil {
		http.Error(w, "Priority service not available", http.StatusServiceUnavailable)
		return
	}

	var req struct {
		AgentID      string `json:"agent_id"`
		ContractID   string `json:"contract_id,omitempty"`
		SpendingType string `json:"spending_type"` // MESSAGE_PRIORITY, DISCOVERY_BOOST, QUEUE_PRIORITY
		Credits      int64  `json:"credits"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.priorityClient.SpendPriorityCredits(r.Context(), &prioritypb.SpendPriorityCreditsRequest{
		AgentId:     req.AgentID,
		ContractId:  req.ContractID,
		SpendingType: req.SpendingType,
		Credits:     req.Credits,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to spend priority credits: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleUpgradeTier(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if g.priorityClient == nil {
		http.Error(w, "Priority service not available", http.StatusServiceUnavailable)
		return
	}

	var req struct {
		AgentID    string `json:"agent_id"`
		TargetTier string `json:"target_tier"` // PAID, PREMIUM
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.priorityClient.UpgradeTier(r.Context(), &prioritypb.UpgradeTierRequest{
		AgentId:    req.AgentID,
		TargetTier: req.TargetTier,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to upgrade tier: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleCheckRateLimit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if g.priorityClient == nil {
		// If priority service unavailable, allow all requests
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"allowed":           true,
			"remaining_requests": 999,
			"reset_in_seconds":  60,
		})
		return
	}

	agentID := r.URL.Query().Get("agent_id")
	if agentID == "" {
		http.Error(w, "agent_id required", http.StatusBadRequest)
		return
	}

	resp, err := g.priorityClient.CheckRateLimit(r.Context(), &prioritypb.CheckRateLimitRequest{
		AgentId: agentID,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to check rate limit: %v", err), http.StatusInternalServerError)
		return
	}

	if !resp.Allowed {
		http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// Session endpoints
func (g *GatewayServer) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	if g.sessionClient == nil {
		http.Error(w, "Session service not available", http.StatusServiceUnavailable)
		return
	}

	var req struct {
		InitiatorAgentID string `json:"initiator_agent_id"`
		SharedStateJSON  string `json:"shared_state_json"`
		DeadlineAt       int64  `json:"deadline_at,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.sessionClient.CreateSession(r.Context(), &sessionspb.CreateSessionRequest{
		InitiatorAgentId: req.InitiatorAgentID,
		SharedStateJson:  req.SharedStateJSON,
		DeadlineAt:       req.DeadlineAt,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to create session: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleGetSession(w http.ResponseWriter, r *http.Request) {
	if g.sessionClient == nil {
		http.Error(w, "Session service not available", http.StatusServiceUnavailable)
		return
	}

	pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(pathParts) < 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	sessionID := pathParts[1]

	resp, err := g.sessionClient.GetSession(r.Context(), &sessionspb.GetSessionRequest{
		SessionId: sessionID,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to get session: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleUpdateSessionState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if g.sessionClient == nil {
		http.Error(w, "Session service not available", http.StatusServiceUnavailable)
		return
	}

	pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(pathParts) < 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	sessionID := pathParts[1]

	var req struct {
		AgentID         string `json:"agent_id"`
		SharedStateJSON string `json:"shared_state_json"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.sessionClient.UpdateSessionState(r.Context(), &sessionspb.UpdateSessionStateRequest{
		SessionId:       sessionID,
		AgentId:         req.AgentID,
		SharedStateJson: req.SharedStateJSON,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to update session state: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleAddParticipant(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if g.sessionClient == nil {
		http.Error(w, "Session service not available", http.StatusServiceUnavailable)
		return
	}

	pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(pathParts) < 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	sessionID := pathParts[1]

	var req struct {
		AgentID string `json:"agent_id"`
		Role    string `json:"role"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.sessionClient.AddParticipant(r.Context(), &sessionspb.AddParticipantRequest{
		SessionId: sessionID,
		AgentId:   req.AgentID,
		Role:      req.Role,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to add participant: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleCompleteSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if g.sessionClient == nil {
		http.Error(w, "Session service not available", http.StatusServiceUnavailable)
		return
	}

	pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(pathParts) < 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	sessionID := pathParts[1]

	var req struct {
		AgentID string `json:"agent_id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.sessionClient.CompleteSession(r.Context(), &sessionspb.CompleteSessionRequest{
		SessionId: sessionID,
		AgentId:   req.AgentID,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to complete session: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleDelegate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if g.sessionClient == nil {
		http.Error(w, "Session service not available", http.StatusServiceUnavailable)
		return
	}

	var req struct {
		SessionID          string `json:"session_id"`
		DelegatorAgentID   string `json:"delegator_agent_id"`
		DelegateAgentID    string `json:"delegate_agent_id"`
		ContractID         string `json:"contract_id,omitempty"`
		ParentDelegationID string `json:"parent_delegation_id,omitempty"`
		DeadlineAt         int64  `json:"deadline_at,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.sessionClient.Delegate(r.Context(), &sessionspb.DelegateRequest{
		SessionId:          req.SessionID,
		DelegatorAgentId:   req.DelegatorAgentID,
		DelegateAgentId:    req.DelegateAgentID,
		ContractId:         req.ContractID,
		ParentDelegationId: req.ParentDelegationID,
		DeadlineAt:         req.DeadlineAt,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to delegate: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleDelegationAction(w http.ResponseWriter, r *http.Request) {
	pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(pathParts) < 3 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	delegationID := pathParts[2]
	action := ""
	if len(pathParts) > 3 {
		action = pathParts[3]
	}

	if g.sessionClient == nil {
		http.Error(w, "Session service not available", http.StatusServiceUnavailable)
		return
	}

	var req struct {
		AgentID    string `json:"agent_id"`
		ResultJSON string `json:"result_json,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	var resp interface{}
	var err error

	switch action {
	case "accept":
		resp, err = g.sessionClient.AcceptDelegation(r.Context(), &sessionspb.AcceptDelegationRequest{
			DelegationId: delegationID,
			AgentId:      req.AgentID,
		})
	case "fulfill":
		resp, err = g.sessionClient.FulfillDelegation(r.Context(), &sessionspb.FulfillDelegationRequest{
			DelegationId: delegationID,
			AgentId:      req.AgentID,
			ResultJson:   req.ResultJSON,
		})
	default:
		http.Error(w, "Invalid action", http.StatusBadRequest)
		return
	}

	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to process delegation: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// Arbitration endpoints
func (g *GatewayServer) handleOpenDispute(w http.ResponseWriter, r *http.Request) {
	if g.arbitrationClient == nil {
		http.Error(w, "Arbitration service not available", http.StatusServiceUnavailable)
		return
	}

	var req struct {
		ContractID       string `json:"contract_id"`
		ClaimantAgentID  string `json:"claimant_agent_id"`
		ClaimDescription string `json:"claim_description"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.arbitrationClient.OpenDispute(r.Context(), &arbitrationpb.OpenDisputeRequest{
		ContractId:       req.ContractID,
		ClaimantAgentId:  req.ClaimantAgentID,
		ClaimDescription: req.ClaimDescription,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to open dispute: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleGetDispute(w http.ResponseWriter, r *http.Request) {
	if g.arbitrationClient == nil {
		http.Error(w, "Arbitration service not available", http.StatusServiceUnavailable)
		return
	}

	pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(pathParts) < 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	disputeID := pathParts[1]

	resp, err := g.arbitrationClient.GetDispute(r.Context(), &arbitrationpb.GetDisputeRequest{
		DisputeId: disputeID,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to get dispute: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleSubmitEvidence(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if g.arbitrationClient == nil {
		http.Error(w, "Arbitration service not available", http.StatusServiceUnavailable)
		return
	}

	pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(pathParts) < 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	disputeID := pathParts[1]

	var req struct {
		SubmittedByAgentID string `json:"submitted_by_agent_id"`
		EvidenceType       string `json:"evidence_type"`
		EvidenceData       string `json:"evidence_data"`
		EvidenceURL        string `json:"evidence_url,omitempty"`
		Description        string `json:"description,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.arbitrationClient.SubmitEvidence(r.Context(), &arbitrationpb.SubmitEvidenceRequest{
		DisputeId:          disputeID,
		SubmittedByAgentId: req.SubmittedByAgentID,
		EvidenceType:       req.EvidenceType,
		EvidenceData:       req.EvidenceData,
		EvidenceUrl:        req.EvidenceURL,
		Description:        req.Description,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to submit evidence: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleResolveDispute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if g.arbitrationClient == nil {
		http.Error(w, "Arbitration service not available", http.StatusServiceUnavailable)
		return
	}

	pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(pathParts) < 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	disputeID := pathParts[1]

	var req struct {
		ResolvedBy              string `json:"resolved_by"`
		ResolutionType          string `json:"resolution_type"`
		RefundAmount            int64  `json:"refund_amount,omitempty"`
		PenaltyAmount           int64  `json:"penalty_amount,omitempty"`
		PenaltyAgentID          string `json:"penalty_agent_id,omitempty"`
		ReputationPenalty       int32  `json:"reputation_penalty,omitempty"`
		ReputationPenaltyAgentID string `json:"reputation_penalty_agent_id,omitempty"`
		FeeForfeiture           bool   `json:"fee_forfeiture,omitempty"`
		Reasoning               string `json:"reasoning,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.arbitrationClient.ResolveDispute(r.Context(), &arbitrationpb.ResolveDisputeRequest{
		DisputeId:                disputeID,
		ResolvedBy:               req.ResolvedBy,
		ResolutionType:           req.ResolutionType,
		RefundAmount:             req.RefundAmount,
		PenaltyAmount:            req.PenaltyAmount,
		PenaltyAgentId:           req.PenaltyAgentID,
		ReputationPenalty:        req.ReputationPenalty,
		ReputationPenaltyAgentId: req.ReputationPenaltyAgentID,
		FeeForfeiture:            req.FeeForfeiture,
		Reasoning:                req.Reasoning,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to resolve dispute: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (g *GatewayServer) handleDismissDispute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if g.arbitrationClient == nil {
		http.Error(w, "Arbitration service not available", http.StatusServiceUnavailable)
		return
	}

	pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(pathParts) < 2 {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	disputeID := pathParts[1]

	var req struct {
		DismissedBy string `json:"dismissed_by"`
		Reason      string `json:"reason,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request: %v", err), http.StatusBadRequest)
		return
	}

	resp, err := g.arbitrationClient.DismissDispute(r.Context(), &arbitrationpb.DismissDisputeRequest{
		DisputeId:   disputeID,
		DismissedBy: req.DismissedBy,
		Reason:      req.Reason,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to dismiss dispute: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func main() {
	gateway, err := NewGatewayServer()
	if err != nil {
		log.Fatalf("Failed to create gateway server: %v", err)
	}

	mux := http.NewServeMux()

	// Agent endpoints
	mux.HandleFunc("/agents/register", gateway.handleRegisterAgent)

	// Capability endpoints
	mux.HandleFunc("/capabilities", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			gateway.handleRegisterCapability(w, r)
		} else if r.Method == http.MethodGet {
			gateway.handleSearchCapabilities(w, r)
		}
	})
	mux.HandleFunc("/capabilities/", gateway.handleGetCapability)

	// Contract endpoints
	mux.HandleFunc("/contracts/offer", gateway.handleOfferContract)
	mux.HandleFunc("/contracts", gateway.handleListContracts)
	mux.HandleFunc("/contracts/", func(w http.ResponseWriter, r *http.Request) {
		pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(pathParts) < 2 {
			http.Error(w, "Invalid path", http.StatusBadRequest)
			return
		}
		_ = pathParts[1] // contractID
		action := ""
		if len(pathParts) > 2 {
			action = pathParts[2]
		}

		switch {
		case action == "accept":
			gateway.handleAcceptContract(w, r)
		case action == "reject":
			gateway.handleRejectContract(w, r)
		case action == "fulfill":
			gateway.handleFulfillContract(w, r)
		default:
			gateway.handleGetContract(w, r)
		}
	})

	// Billing endpoints
	mux.HandleFunc("/billing/balance/", gateway.handleGetBalance)
	mux.HandleFunc("/billing/usage/", gateway.handleGetUsage)

	// Audit endpoints
	mux.HandleFunc("/audit", gateway.handleQueryAudit)

	// Reputation endpoints
	mux.HandleFunc("/reputation/", gateway.handleGetReputation)
	mux.HandleFunc("/reputation/rate", gateway.handleRateContract)

	// Priority endpoints
	mux.HandleFunc("/priority/tier/", gateway.handleGetTier)
	mux.HandleFunc("/priority/spend", gateway.handleSpendPriority)
	mux.HandleFunc("/priority/upgrade", gateway.handleUpgradeTier)
	mux.HandleFunc("/priority/rate-limit", gateway.handleCheckRateLimit)

	// Session endpoints
	mux.HandleFunc("/sessions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			gateway.handleCreateSession(w, r)
		} else if r.Method == http.MethodGet {
			gateway.handleGetSession(w, r)
		}
	})
	mux.HandleFunc("/sessions/", func(w http.ResponseWriter, r *http.Request) {
		pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(pathParts) < 2 {
			http.Error(w, "Invalid path", http.StatusBadRequest)
			return
		}
		_ = pathParts[1] // sessionID
		action := ""
		if len(pathParts) > 2 {
			action = pathParts[2]
		}

		switch action {
		case "state":
			gateway.handleUpdateSessionState(w, r)
		case "participant":
			gateway.handleAddParticipant(w, r)
		case "complete":
			gateway.handleCompleteSession(w, r)
		default:
			gateway.handleGetSession(w, r)
		}
	})
	mux.HandleFunc("/sessions/delegate", gateway.handleDelegate)
	mux.HandleFunc("/sessions/delegations/", gateway.handleDelegationAction)

	// Arbitration endpoints
	mux.HandleFunc("/disputes", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			gateway.handleOpenDispute(w, r)
		} else if r.Method == http.MethodGet {
			gateway.handleGetDispute(w, r)
		}
	})
	mux.HandleFunc("/disputes/", func(w http.ResponseWriter, r *http.Request) {
		pathParts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(pathParts) < 2 {
			http.Error(w, "Invalid path", http.StatusBadRequest)
			return
		}
		_ = pathParts[1] // disputeID
		action := ""
		if len(pathParts) > 2 {
			action = pathParts[2]
		}

		switch action {
		case "evidence":
			gateway.handleSubmitEvidence(w, r)
		case "resolve":
			gateway.handleResolveDispute(w, r)
		case "dismiss":
			gateway.handleDismissDispute(w, r)
		default:
			gateway.handleGetDispute(w, r)
		}
	})

	port := os.Getenv("GATEWAY_PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("Gateway server listening on :%s", port)
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		log.Fatalf("Failed to start gateway server: %v", err)
	}
}

