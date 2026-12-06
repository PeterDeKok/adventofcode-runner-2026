# aoc runner — see README.md (and RELEASING.md for release binaries).
GO      ?= go
BIN     ?= bin/aoc
PKGS    ?= ./...
FRESH   := bin/fresh-clone
# npm ci rewrites this file, so it stamps web/node_modules against the lockfile.
WEB_DEPS := web/node_modules/.package-lock.json
DIST    := bin/dist
PREFIX  ?= $(HOME)/.local

MODULE    := github.com/PeterDeKok/adventofcode-runner-2026
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT    ?= $(shell git rev-parse --short HEAD 2>/dev/null)
LDFLAGS   := -s -w -X $(MODULE)/internal/version.Version=$(VERSION) -X $(MODULE)/internal/version.Commit=$(COMMIT)
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64
# Release binaries may update themselves; their SHA256SUMS is signed with this
# key, whose public half is in internal/update/release.pub (RELEASING.md).
RELEASE_KEY ?= $(HOME)/.config/aoc-release/release.pub
DIST_LDFLAGS := $(LDFLAGS) -X $(MODULE)/internal/version.Channel=release

.PHONY: help build release install dist web web-test web-check web-node test vet fmt check fresh-clone cross perf-helper clean formats vm-agent vm test-vm test-vm-if-built
VM_ASSETS ?= $(HOME)/.cache/aoc/vm

help: ## list targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-12s %s\n", $$1, $$2}'

build: ## build the aoc binary into bin/
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN) ./cmd/aoc

web: ## build the dashboard into web/dist (needs Node; only for building)
	cd web && npm ci --no-audit --no-fund && npm run build
	@touch web/dist/.gitkeep

web-test: $(WEB_DEPS) ## dashboard unit tests (vitest, one run)
	cd web && npm run test

web-check: $(WEB_DEPS) ## dashboard type check (tsc) + unit tests (vitest)
	cd web && npm run typecheck && npm run test

# web/node_modules from the lockfile, only when it is missing or older than
# package.json/package-lock.json. Never adds or upgrades anything.
$(WEB_DEPS): web/package.json web/package-lock.json | web-node
	cd web && npm ci --no-audit --no-fund
	@touch $@

# check runs the dashboard checks, so no Node is a failure, not a skip.
web-node:
	@command -v npm >/dev/null 2>&1 || { echo "web: npm not found; make check runs the dashboard checks and needs Node (README: Requires)"; exit 1; }

release: web build ## dashboard + binary; the result runs without Node

# From a clone: one command to a working setup. SETUP= skips `aoc setup`.
SETUP ?= 1
install: release vm-agent ## install bin/aoc (and the VM guest agent) into $(PREFIX)/bin, then run `aoc setup`
	install -d $(PREFIX)/bin
	install -m 0755 $(BIN) $(PREFIX)/bin/aoc
	install -m 0755 bin/vm/aoc-agent $(PREFIX)/bin/aoc-agent  # the VM guest agent (linux/amd64); aoc finds it next to itself
	install -m 0755 scripts/aoc-bench-mode $(PREFIX)/bin/aoc-bench-mode  # optional helper, unprivileged copy (aoc vm bench-mode)
	@echo "installed $(PREFIX)/bin/aoc"
	@case ":$$PATH:" in *":$(PREFIX)/bin:"*) ;; *) echo "note: add $(PREFIX)/bin to your PATH";; esac
	@if [ -n "$(SETUP)" ]; then $(PREFIX)/bin/aoc setup; fi

# Release archives for GitHub, built by hand (you are the CI): one
# aoc_<os>_<arch>.tar.gz per platform (version-less names, so the install
# script can use releases/latest), SHA256SUMS, its signature and install.sh.
dist: web ## build signed release archives + SHA256SUMS(.sig) + install.sh into bin/dist
	@case "$(VERSION)" in *dirty*) [ -n "$(ALLOW_DIRTY)" ] || { echo "refusing a dirty tree ($(VERSION)); commit first or set ALLOW_DIRTY=1"; exit 1; };; esac
	@test -r "$(RELEASE_KEY)" || { echo "no release public key at $(RELEASE_KEY) (RELEASE_KEY=…; the private key stays in your SSH agent; see RELEASING.md)"; exit 1; }
	@rm -rf $(DIST) && mkdir -p $(DIST)
	@for p in $(PLATFORMS); do \
	  os=$$(dirname $$p); arch=$$(basename $$p); d=$(DIST)/aoc_$${os}_$${arch}; \
	  echo "build $$os/$$arch"; mkdir -p $$d; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build -trimpath -ldflags '$(DIST_LDFLAGS)' -o $$d/aoc ./cmd/aoc || exit 1; \
	  cp README.md LICENSE THIRD-PARTY-NOTICES.md $$d/; files="aoc README.md LICENSE THIRD-PARTY-NOTICES.md"; \
	  if [ $$os = linux ]; then CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build -trimpath -ldflags '-s -w' -o $$d/aoc-perf ./cmd/aoc-perf || exit 1; cp scripts/aoc-bench-mode $$d/; files="$$files aoc-perf aoc-bench-mode"; fi; \
	  tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -C $$d -cf - $$files | gzip -n > $$d.tar.gz; \
	  rm -rf $$d; \
	done
	cp scripts/install.sh $(DIST)/install.sh
	cp internal/vmimage/executors.toml $(DIST)/executors.toml
	@echo "VM kernel (Docker; linux/amd64) and its source; releases carry no executor images"
	$(MAKE) --no-print-directory vm-agent
	$(GO) run ./cmd/aoc vm build -agent bin/vm/aoc-agent -dir bin/vm/dist-assets -kernel-only
	$(GO) run ./cmd/aoc vm pack -dir bin/vm/dist-assets -out $(DIST)
	cd $(DIST) && sha256sum *.tar.gz *.gz *.tar install.sh executors.toml | sort -u -k2 > SHA256SUMS
	$(GO) run ./cmd/aoc dev sign-release -key $(RELEASE_KEY) $(DIST)/SHA256SUMS
	@echo "$(VERSION): $$(ls $(DIST) | tr '\n' ' ')"

perf-helper: ## build aoc-perf (instruction counts on hosts that restrict perf) into bin/
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '-s -w' -o bin/aoc-perf ./cmd/aoc-perf
	@echo "install it once: bin/aoc vm perf-helper"

vm-agent: ## build the guest agent (linux/amd64, static) into bin/vm/aoc-agent
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags '-s -w' -o bin/vm/aoc-agent ./cmd/aoc-agent

vm: build vm-agent ## build the VM kernel (Docker) and the executor images (from their recipes) into $(VM_ASSETS)
	$(BIN) vm build -agent bin/vm/aoc-agent -dir $(VM_ASSETS)

# One VM test run at a time per machine: they boot guests from the shared
# image dir on one /dev/kvm, and two at once (worktrees, or an agent's check
# next to yours) fail in ways that look like regressions. flock(1) queues
# them; without it (macOS) they run unlocked.
VM_TEST_LOCK ?= $(HOME)/.cache/aoc/test-vm.lock
VM_LOCK := $(shell command -v flock >/dev/null 2>&1 && echo "flock $(VM_TEST_LOCK)")

test-vm: ## the VM tests (KVM + assets from make vm): example repos in VMs, cookie and network invariants (one run at a time per machine)
	@mkdir -p $(dir $(VM_TEST_LOCK))
	AOC_VM_ASSETS=$(abspath $(VM_ASSETS)) $(VM_LOCK) $(GO) test -count=1 -run 'VM|Boot' ./internal/vm ./internal/runner

test: ## run all Go tests (never contacts adventofcode.com)
	$(GO) test -race -count=1 $(PKGS)

vet: ## go vet
	$(GO) vet $(PKGS)

fmt: ## fail if any Go file needs gofmt
	@test -z "$$(gofmt -l cmd internal web/*.go)" || { gofmt -l cmd internal web/*.go; exit 1; }

cross: ## vet every release platform (catches Linux-only code in shared packages)
	$(foreach p,$(PLATFORMS),GOOS=$(word 1,$(subst /, ,$(p))) GOARCH=$(word 2,$(subst /, ,$(p))) $(GO) vet ./... &&) true

check: fmt vet cross test web-check fresh-clone test-vm-if-built ## gofmt + vet + cross-platform vet + test + dashboard tsc/vitest + fresh-clone + VM tests when images are built

# The VM tests, when this machine can run them (images from `make vm`, a
# usable /dev/kvm); otherwise say why they were skipped. Images built for an
# older agent protocol fail the tests with the rebuild hint: run `make vm`.
test-vm-if-built:
	@if [ ! -f "$(VM_ASSETS)/vm.json" ]; then echo "test-vm: skipped (no VM images in $(VM_ASSETS); make vm builds them)"; \
	elif [ ! -w /dev/kvm ]; then echo "test-vm: skipped (/dev/kvm is not usable here)"; \
	else $(MAKE) --no-print-directory test-vm; fi

# What a fresh clone contains: the tracked files, including uncommitted edits
# to them (git stash create makes a commit object without touching anything),
# but no untracked or ignored files and no dashboard build. Catches files that
# were never git-added, like web/dist/.gitkeep once was. The dashboard gets a
# type check only, against the working tree's node_modules: tsc follows every
# import the tests make, and web-check already ran the tests themselves.
fresh-clone: $(WEB_DEPS) ## build + vet + test (+ dashboard tsc) from the tracked files only, as a clone would
	@rm -rf $(FRESH) && mkdir -p $(FRESH)
	@rev=$$(git stash create); git archive --format=tar $${rev:-HEAD} | tar -x -C $(FRESH)
	cd $(FRESH) && $(GO) build ./... && $(GO) vet ./... && { $(GO) test -count=1 ./... >test.log 2>&1 || { grep -E -- "--- FAIL|_test.go:|^FAIL|panic:" test.log | head -40; exit 1; }; }
	ln -s $(abspath web/node_modules) $(FRESH)/web/node_modules && cd $(FRESH)/web && npm run --silent typecheck
	@rm -rf $(FRESH)
	@echo "fresh-clone: ok"

formats: build ## print the generated FORMATS.md
	@$(BIN) formats

clean: ## remove build output
	rm -rf bin
