# aoc runner — see README.md.
GO      ?= go
BIN     ?= bin/aoc
PKGS    ?= ./...

.PHONY: help build release web web-test test vet fmt check clean formats

help: ## list targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

build: ## build the aoc binary into bin/
	CGO_ENABLED=0 $(GO) build -trimpath -o $(BIN) ./cmd/aoc

web: ## build the dashboard into web/dist (needs Node; only for building)
	cd web && npm ci --no-audit --no-fund && npm run build
	@touch web/dist/.gitkeep

web-test: ## dashboard unit tests (vitest)
	cd web && npm run test

release: web build ## dashboard + binary; the result runs without Node

test: ## run all Go tests (never contacts adventofcode.com)
	$(GO) test -race -count=1 $(PKGS)

vet: ## go vet
	$(GO) vet $(PKGS)

fmt: ## fail if any Go file needs gofmt
	@test -z "$$(gofmt -l cmd internal web/*.go)" || { gofmt -l cmd internal web/*.go; exit 1; }

check: fmt vet test ## gofmt + vet + test

formats: build ## print the generated FORMATS.md
	@$(BIN) formats

clean: ## remove build output
	rm -rf bin
