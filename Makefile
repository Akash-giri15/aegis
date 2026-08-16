APP_NAME := aegis
BIN_DIR  := bin

.PHONY: build run test lint fmt tidy docker-up docker-down clean

build:
	go build -o $(BIN_DIR)/$(APP_NAME) ./cmd/aegis

run: build
	./$(BIN_DIR)/$(APP_NAME)

test:
	go test ./... -v -race -cover

lint:
	golangci-lint run ./...

fmt:
	gofmt -w .
	goimports -w .

tidy:
	go mod tidy

docker-up:
	docker compose up -d

docker-down:
	docker compose down

clean:
	rm -rf $(BIN_DIR)
