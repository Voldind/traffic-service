include .env
export

.DEFAULT_GOAL := test
.PHONY: up down migrate run test integration check demo

up:
	docker compose up -d --wait

down:
	docker compose down

migrate:
	docker compose exec -T postgres psql -U "$(POSTGRES_USER)" -d "$(POSTGRES_DB)" -v ON_ERROR_STOP=1 < migrations/001_init_schema.sql
	docker compose exec -T postgres psql -U "$(POSTGRES_USER)" -d "$(POSTGRES_DB)" -v ON_ERROR_STOP=1 < migrations/002_seed_defaults.sql

run:
	go run ./cmd/app

test:
	go test -race ./...

integration:
	go test -race -tags=integration ./internal/storage/postgres/...

check:
	go vet ./...
	golangci-lint run ./...
	govulncheck ./...

demo:
	docker compose exec -T postgres psql -U "$(POSTGRES_USER)" -d "$(POSTGRES_DB)" -v ON_ERROR_STOP=1 < testdata/seed_demo.sql
	./scripts/send_demo.sh