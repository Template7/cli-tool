.PHONY: build test lint vulncheck check image

# tool versions (keep in sync with .github/workflows/test.yaml)
GOLANGCI_LINT = go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
GOVULNCHECK   = go run golang.org/x/vuln/cmd/govulncheck@v1.9.0
VERSION      ?= $(shell git describe --tags --always --dirty)

build:
	go build -ldflags="-X main.version=$(VERSION)" -o ./bin/template7-cli ./cmd/template7-cli

test:
	go test -race -count=1 ./...

lint:
	$(GOLANGCI_LINT) run ./...

vulncheck:
	$(GOVULNCHECK) ./...

# everything CI runs
check: test lint vulncheck

image:
	docker build -f build/Dockerfile --build-arg VERSION=$(VERSION) -t template7-cli:$(VERSION) .
