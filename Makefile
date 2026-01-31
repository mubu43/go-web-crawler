# Makefile for Go Web Crawler
#
# Common targets:
#   make build    - Build the crawler binary
#   make run      - Build and run with example URL
#   make test     - Run all tests
#   make clean    - Remove build artifacts
#   make lint     - Run linter

# Binary name and paths
BINARY_NAME=crawler
BINARY_PATH=./bin/$(BINARY_NAME)
CMD_PATH=./cmd/crawler

# Go parameters
GOCMD=go
GOBUILD=$(GOCMD) build
GOTEST=$(GOCMD) test
GOGET=$(GOCMD) get
GOMOD=$(GOCMD) mod
GOFMT=$(GOCMD) fmt
GOVET=$(GOCMD) vet

# Build flags
VERSION?=1.0.0
COMMIT?=$(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
BUILD_TIME?=$(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
LDFLAGS=-ldflags "-X main.version=$(VERSION) -X main.commit=$(COMMIT)"

# Default target
.PHONY: all
all: build

# Build the binary
.PHONY: build
build:
	@echo "Building $(BINARY_NAME)..."
	@mkdir -p bin
	$(GOBUILD) $(LDFLAGS) -o $(BINARY_PATH) $(CMD_PATH)
	@echo "Binary built at $(BINARY_PATH)"

# Build with race detector (for development/testing)
.PHONY: build-race
build-race:
	@echo "Building with race detector..."
	@mkdir -p bin
	$(GOBUILD) -race $(LDFLAGS) -o $(BINARY_PATH) $(CMD_PATH)

# Run the crawler with example URL
.PHONY: run
run: build
	@echo "Running crawler..."
	$(BINARY_PATH) -urls https://example.com -depth 2 -verbose

# Run tests
.PHONY: test
test:
	@echo "Running tests..."
	$(GOTEST) -v ./...

# Run tests with race detector
.PHONY: test-race
test-race:
	@echo "Running tests with race detector..."
	$(GOTEST) -race -v ./...

# Run tests with coverage
.PHONY: test-cover
test-cover:
	@echo "Running tests with coverage..."
	$(GOTEST) -coverprofile=coverage.out ./...
	$(GOCMD) tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

# Format code
.PHONY: fmt
fmt:
	@echo "Formatting code..."
	$(GOFMT) ./...

# Vet code (find suspicious constructs)
.PHONY: vet
vet:
	@echo "Vetting code..."
	$(GOVET) ./...

# Run linter (requires golangci-lint)
.PHONY: lint
lint:
	@echo "Running linter..."
	@which golangci-lint > /dev/null || (echo "Installing golangci-lint..." && go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest)
	golangci-lint run ./...

# Download dependencies
.PHONY: deps
deps:
	@echo "Downloading dependencies..."
	$(GOMOD) download
	$(GOMOD) tidy

# Clean build artifacts
.PHONY: clean
clean:
	@echo "Cleaning..."
	@rm -rf bin/
	@rm -f coverage.out coverage.html
	@rm -f crawl_results.json

# Install binary to GOPATH/bin
.PHONY: install
install:
	@echo "Installing $(BINARY_NAME)..."
	$(GOBUILD) $(LDFLAGS) -o $(GOPATH)/bin/$(BINARY_NAME) $(CMD_PATH)

# Show help
.PHONY: help
help:
	@echo "Go Web Crawler - Makefile targets:"
	@echo ""
	@echo "  build       - Build the crawler binary"
	@echo "  build-race  - Build with race detector enabled"
	@echo "  run         - Build and run with example.com"
	@echo "  test        - Run all tests"
	@echo "  test-race   - Run tests with race detector"
	@echo "  test-cover  - Run tests with coverage report"
	@echo "  fmt         - Format Go code"
	@echo "  vet         - Run go vet"
	@echo "  lint        - Run golangci-lint"
	@echo "  deps        - Download and tidy dependencies"
	@echo "  clean       - Remove build artifacts"
	@echo "  install     - Install binary to GOPATH/bin"
	@echo "  help        - Show this help message"
