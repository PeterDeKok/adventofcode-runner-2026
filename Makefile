# aoc runner — see README.md.
GO      ?= go
BIN     ?= bin/aoc
PKGS    ?= ./...

.PHONY: help build test vet check clean formats

help: ## list targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

build: ## build the aoc binary into bin/
	CGO_ENABLED=0 $(GO) build -trimpath -o $(BIN) ./cmd/aoc

test: ## run all Go tests (never contacts adventofcode.com)
	$(GO) test -race -count=1 $(PKGS)

vet: ## go vet
	$(GO) vet $(PKGS)

check: vet test ## vet + test

formats: build ## print the generated FORMATS.md
	@$(BIN) formats

clean: ## remove build output
	rm -rf bin
