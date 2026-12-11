# Build, check and package the virtdock "Alerts" plugin. `make help` lists the targets.
#
# The plugins share this Makefile; only NAME and the title above differ.

NAME := alerts

# bash, so recipes can use pipefail; -e stops a recipe at its first failure.
SHELL = /usr/bin/env bash -o pipefail
.SHELLFLAGS = -ec

RED    = \033[0;31m
GREEN  = \033[0;32m
BLUE   = \033[0;34m
CYAN   = \033[0;36m
BOLD   = \033[1m
RESET  = \033[0m

VERSION ?= $(shell sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' plugin.json | head -1)
GOOS    ?= $(shell go env GOOS)
GOARCH  ?= $(shell go env GOARCH)
LDFLAGS := -s -w -X main.version=$(VERSION)
PLATFORMS := linux/amd64 linux/arm64

# Tools live in bin/tools (git-ignored). Each is installed under a name with
# its version and the Go that built it (bin/tools/<tool> links to it): a
# scanner built by an older Go can fail on code built by a newer one, so a Go
# upgrade installs it afresh.
LOCALBIN ?= $(shell pwd)/bin/tools
$(LOCALBIN):
	@mkdir -p $(LOCALBIN)
GOLANGCI_LINT_VERSION ?= latest
GOSEC_VERSION ?= latest
GOVULNCHECK_VERSION ?= latest
GO_RUNNING      := $(shell go env GOVERSION)
GOLANGCI_LINT   := $(LOCALBIN)/golangci-lint
GOSEC           := $(LOCALBIN)/gosec
GOVULNCHECK     := $(LOCALBIN)/govulncheck
GOLANGCI_LINT_BIN := $(GOLANGCI_LINT)-$(GOLANGCI_LINT_VERSION)-$(GO_RUNNING)
GOSEC_BIN       := $(GOSEC)-$(GOSEC_VERSION)-$(GO_RUNNING)
GOVULNCHECK_BIN := $(GOVULNCHECK)-$(GOVULNCHECK_VERSION)-$(GO_RUNNING)

.DEFAULT_GOAL := help

##@ Help
.PHONY: help
help: ## Display this help.
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make $(CYAN)<target>$(RESET)\n"} /^[a-zA-Z_0-9-]+:.*?##/ { printf "  $(CYAN)%-14s$(RESET) %s\n", $$1, $$2 } /^##@/ { printf "\n$(BOLD)%s$(RESET)\n", substr($$0, 5) } ' $(MAKEFILE_LIST)

##@ Development
.PHONY: dev backend ui
dev: backend ui ## Backend for this machine + UI, for virtdock's plugins.dev.

backend: ## Build bin/<plugin>_<os>_<arch> for this machine.
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/$(NAME)_$(GOOS)_$(GOARCH) ./cmd/$(NAME)

ui/node_modules: ui/package.json ui/package-lock.json
	cd ui && npm ci --no-audit --no-fund
	touch $@

ui: ui/node_modules ## Build the UI bundle into ui/dist.
	cd ui && npm run build

##@ Checks
.PHONY: fmt fmt-check tidy-check vet lint check-ui go-test test
fmt: ## Format the Go code.
	@gofmt -w $$(go list -f '{{.Dir}}' ./...)
	@printf "$(GREEN)✓ Formatted$(RESET)\n"

fmt-check: ## Fail if any Go file is not gofmt-formatted (make fmt fixes it).
	@printf "$(CYAN)Checking Go formatting...$(RESET)\n"
	@unformatted=$$(gofmt -l $$(go list -e -f '{{.Dir}}' ./...)); \
	if [ -n "$$unformatted" ]; then \
		printf "$(RED)✗ Not gofmt-formatted -- run $(BOLD)make fmt$(RESET)$(RED):$(RESET)\n$$unformatted\n"; \
		exit 1; \
	fi
	@printf "$(GREEN)✓ Formatting OK$(RESET)\n"

tidy-check: ## Fail if go.mod/go.sum are not tidy (go mod tidy fixes it).
	@printf "$(CYAN)Checking go.mod...$(RESET)\n"
	@go mod tidy -diff || { printf "$(RED)✗ go.mod/go.sum are not tidy -- run $(BOLD)go mod tidy$(RESET)\n"; exit 1; }
	@printf "$(GREEN)✓ Modules tidy$(RESET)\n"

vet: ## Run go vet.
	@printf "$(CYAN)Running go vet...$(RESET)\n"
	@go vet ./...
	@printf "$(GREEN)✓ Vet complete$(RESET)\n"

lint: golangci-lint ## Run golangci-lint (.golangci.yml).
	@printf "$(CYAN)Running golangci-lint...$(RESET)\n"
	@$(GOLANGCI_LINT) run --timeout 5m ./...
	@printf "$(GREEN)✓ Lint complete$(RESET)\n"

go-test: ## Run the Go tests with the race detector.
	@printf "$(CYAN)Running Go tests...$(RESET)\n"
	@go test -race ./...
	@printf "$(GREEN)✓ Go tests passed$(RESET)\n"

check-ui: ui/node_modules ## Type-check the UI (svelte-check).
	@printf "$(CYAN)Running svelte-check...$(RESET)\n"
	@cd ui && npm run check
	@printf "$(GREEN)✓ UI type check clean$(RESET)\n"

test: vet go-test check-ui ## Vet, Go tests and UI type check (what CI runs).

##@ Security
.PHONY: audit gosec govulncheck npm-audit
audit: gosec govulncheck npm-audit ## Run all security scans (gosec, govulncheck, npm audit).
	@printf "$(GREEN)$(BOLD)✓ Audit complete$(RESET)\n"

gosec: install-gosec ## Static security analysis of the Go code (fails on findings).
	@printf "$(CYAN)Running gosec...$(RESET)\n"
	@$(GOSEC) -quiet -exclude=G104 ./...
	@printf "$(GREEN)✓ gosec clean$(RESET)\n"

govulncheck: install-govulncheck ## Known vulnerabilities in Go dependencies and stdlib (fails on findings).
	@printf "$(CYAN)Running govulncheck...$(RESET)\n"
	@$(GOVULNCHECK) ./...
	@printf "$(GREEN)✓ govulncheck clean$(RESET)\n"

npm-audit: ui/node_modules ## npm audit of the UI dependencies (fails on high and critical).
	@printf "$(CYAN)Running npm audit...$(RESET)\n"
	@cd ui && npm audit --audit-level=high
	@printf "$(GREEN)✓ npm audit clean$(RESET)\n"

##@ Before you push
# Everything CI checks and more, on this machine. Cheapest checks first, the
# scans (which need the network) last; stops at the first failure and says which.
PRECHECK_STEPS = fmt-check tidy-check vet lint go-test check-ui package audit

.PHONY: precheck
precheck: ## Run every check (Go, UI, packaging, security) -- use before commit and push.
	@start=$$SECONDS; \
	for step in $(PRECHECK_STEPS); do \
		printf "\n$(BOLD)$(BLUE)━━ precheck: $$step$(RESET)\n"; \
		$(MAKE) --no-print-directory $$step || { \
			printf "\n$(RED)$(BOLD)✗ precheck failed at: $$step$(RESET)\n"; \
			exit 1; \
		}; \
	done; \
	printf "\n$(GREEN)$(BOLD)✓ precheck passed in $$((SECONDS - start))s -- all %d checks green$(RESET)\n" $(words $(PRECHECK_STEPS))

##@ Dependencies
.PHONY: deps update-deps
deps: ## Download and verify Go modules, install UI packages.
	@go mod download
	@go mod verify
	@cd ui && npm ci --no-audit --no-fund
	@printf "$(GREEN)✓ Dependencies ready$(RESET)\n"

# Stays within the current major versions; MAJOR=1 also bumps npm majors (Go
# has none to bump: a new major is a new import path).
update-deps: ## Update Go modules and npm packages (MAJOR=1 for npm majors), then run the tests.
	@printf "$(CYAN)Updating Go modules...$(RESET)\n"
	@go get -u -t ./...
	@go mod tidy
	@printf "$(CYAN)Updating npm packages...$(RESET)\n"
ifeq ($(MAJOR),1)
	@cd ui && npx --yes npm-check-updates@latest -u && npm install --no-audit --no-fund
else
	@cd ui && npm update --save --no-audit --no-fund
endif
	@touch ui/node_modules
	@$(MAKE) --no-print-directory test ui
	@printf "$(GREEN)✓ Dependencies updated -- review: $(BOLD)git diff go.mod ui/package.json ui/package-lock.json$(RESET)\n"

##@ Release
.PHONY: package
package: ui ## Release archives for Linux amd64/arm64 + checksums.txt in dist/.
	rm -rf dist/stage dist/*.tar.gz dist/checksums.txt
	mkdir -p dist
	@set -e; for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		mkdir -p dist/stage/bin dist/stage/ui/dist; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags '$(LDFLAGS)' -o dist/stage/bin/$(NAME)_$${os}_$${arch} ./cmd/$(NAME); \
		cp plugin.json LICENSE README.md dist/stage/; \
		cp ui/dist/index.js dist/stage/ui/dist/; \
		tar -C dist/stage -czf dist/$(NAME)_$(VERSION)_$${os}_$${arch}.tar.gz .; \
		rm -rf dist/stage; \
		echo "built dist/$(NAME)_$(VERSION)_$${os}_$${arch}.tar.gz"; \
	done
	cd dist && (command -v sha256sum >/dev/null && sha256sum *.tar.gz || shasum -a 256 *.tar.gz) > checksums.txt
	@cat dist/checksums.txt

##@ Tools
.PHONY: golangci-lint install-gosec install-govulncheck
golangci-lint: $(GOLANGCI_LINT_BIN) ## Install golangci-lint into bin/tools.
	@ln -sf $(notdir $(GOLANGCI_LINT_BIN)) $(GOLANGCI_LINT)
install-gosec: $(GOSEC_BIN) ## Install gosec into bin/tools.
	@ln -sf $(notdir $(GOSEC_BIN)) $(GOSEC)
install-govulncheck: $(GOVULNCHECK_BIN) ## Install govulncheck into bin/tools.
	@ln -sf $(notdir $(GOVULNCHECK_BIN)) $(GOVULNCHECK)

# go-install: $(1) binary path to create, $(2) package, $(3) version.
define go-install
	@set -e; printf "$(CYAN)Installing $(2)@$(3) with $(GO_RUNNING)...$(RESET)\n"; \
	tmp=$$(mktemp -d); \
	GOBIN=$$tmp go install $(2)@$(3) || { rm -rf $$tmp; printf "$(RED)✗ installing $(2) failed$(RESET)\n"; exit 1; }; \
	mv $$tmp/$$(basename $(2)) $(1); rm -rf $$tmp; \
	printf "$(GREEN)✓ Installed $(BOLD)$(1)$(RESET)\n"
endef

$(GOLANGCI_LINT_BIN): | $(LOCALBIN)
	$(call go-install,$@,github.com/golangci/golangci-lint/v2/cmd/golangci-lint,$(GOLANGCI_LINT_VERSION))
$(GOSEC_BIN): | $(LOCALBIN)
	$(call go-install,$@,github.com/securego/gosec/v2/cmd/gosec,$(GOSEC_VERSION))
$(GOVULNCHECK_BIN): | $(LOCALBIN)
	$(call go-install,$@,golang.org/x/vuln/cmd/govulncheck,$(GOVULNCHECK_VERSION))

##@ Clean
.PHONY: clean clean-tools
clean: ## Remove build output (keeps bin/tools).
	@rm -rf bin/$(NAME)_* dist ui/dist
	@printf "$(GREEN)✓ Clean$(RESET)\n"

clean-tools: ## Remove the tools in bin/tools.
	@rm -rf $(LOCALBIN)
	@printf "$(GREEN)✓ Tools removed$(RESET)\n"
