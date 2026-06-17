BINARY  := nr-tf-scanner
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS := -ldflags "-X main.Version=$(VERSION) -s -w"
CMD     := ./cmd

.PHONY: all build clean dist dist-linux dist-mac dist-windows test vet lint help run

# ── Local build ───────────────────────────────────────────────────────────────

## all: build for the current platform
all: build

## build: compile into bin/
build:
	@mkdir -p bin
	go build $(LDFLAGS) -o bin/$(BINARY) $(CMD)
	@echo "Built → bin/$(BINARY)"

## run: build and run (pass args via ARGS="...")
run: build
	./bin/$(BINARY) $(ARGS)

# ── Cross-compile ─────────────────────────────────────────────────────────────

## dist: build release binaries for all platforms into dist/
dist: dist-linux dist-mac dist-windows
	@echo ""
	@echo "Release binaries:"
	@ls -lh dist/

## dist-linux: linux/amd64 and linux/arm64
dist-linux:
	@mkdir -p dist
	GOOS=linux  GOARCH=amd64 go build $(LDFLAGS) -o dist/$(BINARY)-linux-amd64   $(CMD)
	GOOS=linux  GOARCH=arm64 go build $(LDFLAGS) -o dist/$(BINARY)-linux-arm64   $(CMD)
	@echo "Built linux binaries"

## dist-mac: darwin/amd64 (Intel) and darwin/arm64 (Apple Silicon)
dist-mac:
	@mkdir -p dist
	GOOS=darwin GOARCH=amd64 go build $(LDFLAGS) -o dist/$(BINARY)-darwin-amd64  $(CMD)
	GOOS=darwin GOARCH=arm64 go build $(LDFLAGS) -o dist/$(BINARY)-darwin-arm64  $(CMD)
	@echo "Built macOS binaries"

## dist-windows: windows/amd64 and windows/arm64
dist-windows:
	@mkdir -p dist
	GOOS=windows GOARCH=amd64 go build $(LDFLAGS) -o dist/$(BINARY)-windows-amd64.exe $(CMD)
	GOOS=windows GOARCH=arm64 go build $(LDFLAGS) -o dist/$(BINARY)-windows-arm64.exe $(CMD)
	@echo "Built Windows binaries"

# ── Quality ───────────────────────────────────────────────────────────────────

## test: run all tests with race detector
test:
	go test -race -v ./...

## test-cover: run tests and produce a coverage report
test-cover:
	go test -race -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out

## vet: run go vet
vet:
	go vet ./...

## lint: run golangci-lint (must be installed separately: https://golangci-lint.run)
lint:
	golangci-lint run ./...

# ── Housekeeping ──────────────────────────────────────────────────────────────

## clean: remove build artefacts
clean:
	rm -rf bin/ dist/ coverage.out

## help: list available targets
help:
	@echo "Usage: make <target>"
	@echo ""
	@grep -E '^## ' Makefile | sed 's/## /  /'
