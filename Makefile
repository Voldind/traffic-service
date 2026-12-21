include .env
export

APP_NAME  := traffic-service
BIN_DIR   := bin
CMD_PATH  := ./cmd/app
COVER_OUT := coverage.out

.DEFAULT_GOAL := vet
.PHONY: up down logs migrate db-check fmt vet lint vuln test race integration cover clean fuzz

lint:
	golangci-lint run ./...

vuln:
	govulncheck ./...

fuzz:
	go test -fuzz=FuzzIngestPayload -fuzztime=10s ./internal/transport/api/...
	go test -fuzz=FuzzImportCSV -fuzztime=10s ./internal/service/...

# Поднять PostgreSQL 18.7 и дождаться статуса healthy
up:
	docker compose up -d --wait

# Остановить контейнеры (данные в volume сохраняются)
down:
	docker compose down

# Просмотр логов PostgreSQL
logs:
	docker compose logs -f postgres

# Применить SQL-миграции по порядку (идемпотентно)
migrate:
	docker compose exec -T postgres psql -U "$(POSTGRES_USER)" -d "$(POSTGRES_DB)" -v ON_ERROR_STOP=1 < migrations/001_init_schema.sql
	docker compose exec -T postgres psql -U "$(POSTGRES_USER)" -d "$(POSTGRES_DB)" -v ON_ERROR_STOP=1 < migrations/002_seed_defaults.sql

# Проверить версию PostgreSQL, список таблиц и базовые тарифы
db-check:
	docker compose exec -T postgres psql -U "$(POSTGRES_USER)" -d "$(POSTGRES_DB)" -v ON_ERROR_STOP=1 -c "SELECT version();"
	docker compose exec -T postgres psql -U "$(POSTGRES_USER)" -d "$(POSTGRES_DB)" -v ON_ERROR_STOP=1 -c "\dt"
	docker compose exec -T postgres psql -U "$(POSTGRES_USER)" -d "$(POSTGRES_DB)" -v ON_ERROR_STOP=1 -c "SELECT name, consumer_type, monthly_limit_gb, base_price, overage_price_per_gb FROM tariffs ORDER BY consumer_type, base_price;"

# Форматирование и статическая проверка
fmt:
	go fmt ./...

vet: fmt
	go vet ./...

# Юнит-тесты и проверка гонок
test:
	go test -v ./...

race:
	go test -v -race ./...

# Интеграционные тесты (с тегом integration, подключим в подшаге 1.3)
integration:
	go test -v -race -tags=integration ./internal/storage/postgres/...

cover:
	go test -v -race -coverprofile=$(COVER_OUT) ./...
	go tool cover -func=$(COVER_OUT)

clean:
	rm -rf $(BIN_DIR) $(COVER_OUT)