APP_NAME := traffic-app
BIN_DIR  := bin
CMD_PATH := ./cmd/app
COVER_OUT := coverage.out
COVER_HTML := coverage.html

.DEFAULT_GOAL := build
.PHONY: fmt vet lint build run test race cover bench fuzz clean

fmt:
	go fmt ./...

vet: fmt
	go vet ./...

lint:
	golangci-lint run

build: vet
	@mkdir -p $(BIN_DIR)
	go build -o $(BIN_DIR)/$(APP_NAME) $(CMD_PATH)

run:
	go run $(CMD_PATH)

test:
	go test -v ./...

race:
	go test -v -race ./...

cover:
	go test -v -race -coverprofile=$(COVER_OUT) ./...
	go tool cover -func=$(COVER_OUT)
	go tool cover -html=$(COVER_OUT) -o $(COVER_HTML)

bench:
	go test -bench=. -benchmem ./...

fuzz:
	go test -fuzz=Fuzz -fuzztime=10s ./internal/storage/binary/...

clean:
	rm -rf $(BIN_DIR) $(COVER_OUT) $(COVER_HTML)