export GOFLAGS := -p=2

BINARY := aemarket
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build frontend backend lint test test-web fmt tidy run clean

all: build

## build: build the UI then the single self-contained binary
build: frontend backend

## frontend: build the UI into web/dist (embedded into the Go binary)
frontend:
	cd web && npm run build

## backend: build only the Go binary (expects web/dist to exist)
backend:
	CGO_ENABLED=0 nice go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/aemarket

## lint: run golangci-lint (CI pins v2.13.2, .golangci.yaml)
lint:
	nice golangci-lint run
	hack/check-portal-imports.sh

## test: run the Go tests
test:
	nice go test -race ./...

## test-web: typecheck and run the UI tests
test-web:
	cd web && npm run typecheck && TZ=UTC npx vitest run

## fmt: format Go code
fmt:
	golangci-lint fmt

## tidy: tidy go modules
tidy:
	go mod tidy

## run: a local demo without aeman (needs AEMARKET_REPO; the UI built once)
run:
	go run ./cmd/aemarket serve --dev-login $${USER}

## clean: remove build artifacts
clean:
	rm -f $(BINARY)
	rm -rf web/dist/assets web/dist/index.html
