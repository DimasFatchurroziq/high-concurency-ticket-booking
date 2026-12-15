.PHONY: all build run-api run-worker test test-race sqlc migrate-up migrate-down docker-up docker-down

DB_URL ?= postgres://postgres:postgres@localhost:5434/ticket_booking_db?sslmode=disable
MIGRATIONS_DIR ?= db/migrations

all: build

build:
	go build -v ./...

run-api:
	go run cmd/api/main.go

run-worker:
	go run cmd/worker/main.go

test:
	go test -v ./...

test-race:
	go test -race -v ./...

sqlc:
	sqlc generate

migrate-up:
	migrate -path $(MIGRATIONS_DIR) -database "$(DB_URL)" -verbose up

migrate-down:
	migrate -path $(MIGRATIONS_DIR) -database "$(DB_URL)" -verbose down 1

migrate-force:
	migrate -path $(MIGRATIONS_DIR) -database "$(DB_URL)" force $(version)

docker-up:
	docker-compose -f deployments/docker-compose.yml up -d

docker-down:
	docker-compose -f deployments/docker-compose.yml down
