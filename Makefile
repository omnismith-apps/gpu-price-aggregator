BINARY   := gpu-price-aggregator
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  := -s -w -X main.version=$(VERSION)

CONFIG_DIR := $(HOME)/.config/gpu-price-aggregator
UNIT_DIR   := $(HOME)/.config/systemd/user

.PHONY: all build run test test-race lint vet fmt tidy install-service clean help

all: fmt vet lint test build ## Full local gate

build: ## Build ./bin/gpu-price-aggregator (static, CGO-free)
	@mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/$(BINARY) ./cmd/$(BINARY)

run: ## Run from source: make run ARGS="schema plan" (sources ./.env if present)
	@set -a; [ -f .env ] && . ./.env; set +a; go run ./cmd/$(BINARY) $(ARGS)

test: ## Unit tests
	go test ./...

test-race: ## Unit tests with the race detector and coverage
	go test -race -coverprofile=coverage.out -covermode=atomic ./...

lint: ## golangci-lint (install: https://golangci-lint.run/docs/welcome/install/)
	golangci-lint run ./...

vet: ## go vet
	go vet ./...

fmt: ## gofmt check (fails on unformatted files)
	@out=$$(gofmt -l . 2>/dev/null); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

tidy: ## go mod tidy and verify
	go mod tidy
	go mod verify

install-service: build ## Install the binary, ./.env and the systemd user unit (does not enable or start it)
	@[ -f .env ] || { echo ".env is missing: copy .env.example and fill it"; exit 1; }
	install -D -m 755 bin/$(BINARY) $(HOME)/.local/bin/$(BINARY)
	install -d -m 700 $(CONFIG_DIR)
	install -m 600 .env $(CONFIG_DIR)/env
	install -m 644 README.md $(CONFIG_DIR)/README.md
	install -D -m 644 deploy/$(BINARY).service $(UNIT_DIR)/$(BINARY).service
	systemctl --user daemon-reload
	@echo "installed; start with: systemctl --user enable --now $(BINARY)"

clean: ## Remove build output
	rm -rf bin coverage.out

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  %-14s %s\n", $$1, $$2}'
