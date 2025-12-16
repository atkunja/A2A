.PHONY: proto build services up down clean test

proto:
	@echo "Generating proto files..."
	@which protoc > /dev/null || (echo "protoc not found. Install: https://grpc.io/docs/protoc-installation/" && exit 1)
	@mkdir -p proto/gen
	@protoc --go_out=. --go_opt=paths=source_relative \
		--go-grpc_out=. --go-grpc_opt=paths=source_relative \
		proto/*.proto

build:
	@echo "Building services..."
	@cd control-plane/identity && go build -o ../../bin/identity .
	@cd control-plane/registry && go build -o ../../bin/registry .
	@cd control-plane/contracts && go build -o ../../bin/contracts .
	@cd control-plane/billing && go build -o ../../bin/billing .
	@cd control-plane/audit && go build -o ../../bin/audit .
	@cd control-plane/gateway && go build -o ../../bin/gateway .

services: build
	@echo "Services built in bin/"

up:
	@echo "Starting infrastructure..."
	@docker-compose -f deploy/docker-compose.yml up -d postgres redis nats
	@echo "Waiting for services to be ready..."
	@sleep 5

down:
	@docker-compose -f deploy/docker-compose.yml down

clean:
	@rm -rf bin/
	@docker-compose -f deploy/docker-compose.yml down -v

test:
	@echo "Running tests..."
	@go test ./...

