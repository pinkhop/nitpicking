# Nitpicking — build, test, and quality automation.

###############################################################################
# MODULE SETTINGS

APPS          := nitpicking nit
ANALYSIS_TAG_SETS := untagged boundary blackbox
GENERATED_PATHSPECS :=
CI_EXTRA_CHECKS :=


###############################################################################
# COMMON SETTINGS

BUILD_DIR     := dist
HOST_ARCH     := $(shell go env GOARCH)

CGO_ENABLED   := 0
BUILD_TAGS    := netgo,osusergo
GO_BUILD_FLAGS := -buildmode=exe -buildvcs=true -ldflags='-s -w' -mod=readonly -tags='$(BUILD_TAGS)' -trimpath

GO_FILES       = git ls-files --cached --others --exclude-standard '*.go' \
	':(exclude,glob)**/vendor/**' ':(exclude,glob)**/testdata/**' \
	$(GENERATED_PATHSPECS)

INTEGRATION_FLAGS := -count=1 -timeout=30m -p 1

.DEFAULT_GOAL := help
.PHONY: build build-linux ci clean dependencies-upgrade format help lint security security-gosec security-govulncheck test test-all test-blackbox test-boundaries test-units verify-formal verify-formal-diff


###############################################################################
# TARGETS

## build: compile the binaries for this platform into dist/
build:
	@mkdir -p $(BUILD_DIR)
	@for app in $(APPS); do \
		CGO_ENABLED=$(CGO_ENABLED) go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/$$app ./cmd/$$app || exit 1; \
		echo "built $(BUILD_DIR)/$$app"; \
	done

## build-linux: cross-compile the binaries for Linux on the host architecture
build-linux:
	@mkdir -p $(BUILD_DIR)
	@for app in $(APPS); do \
		CGO_ENABLED=$(CGO_ENABLED) GOOS=linux GOARCH=$(HOST_ARCH) go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/$$app.linux-$(HOST_ARCH) ./cmd/$$app || exit 1; \
		echo "built $(BUILD_DIR)/$$app.linux-$(HOST_ARCH)"; \
	done

## ci: run the pull-request gate — lint, security, all tests, Linux build
ci: $(CI_EXTRA_CHECKS) lint security test-all build-linux

## clean: remove build artifacts and the test cache
clean:
	rm -rf $(BUILD_DIR)
	go clean -testcache

## dependencies-upgrade: upgrade every dependency to its latest version, then tidy
dependencies-upgrade:
	go get -u ./...
	go mod tidy

## format: rewrite the hand-written Go files with goimports, then gofumpt
format:
	@files=$$($(GO_FILES)); \
	if [ -n "$$files" ]; then goimports -w $$files && gofumpt -w $$files; fi

## help: list the available targets
help:
	@echo "nitpicking — available targets:"
	@echo
	@grep -hE '^## [a-z0-9-]+:' $(MAKEFILE_LIST) \
		| sed -e 's/^## //' \
		| awk -F': ' '{ printf "%s\t%s\n", $$1, $$2 }' \
		| sort \
		| awk -F'\t' '{ printf "  %-22s %s\n", $$1, $$2 }'

## lint: check formatting, run the analyzers per build-tag set, then check spelling
lint:
	@files=$$($(GO_FILES)); \
	for formatter in goimports gofumpt; do \
		echo "==> $$formatter"; \
		offenders=$$([ -z "$$files" ] || $$formatter -l $$files); \
		if [ -n "$$offenders" ]; then \
			echo "not $$formatter-formatted:"; echo "$$offenders"; \
			echo "run: make format"; exit 1; \
		fi; \
	done
	@for tags in $(ANALYSIS_TAG_SETS); do \
		if [ "$$tags" = "untagged" ]; then flag=""; goflags="$$GOFLAGS"; \
		else flag="-tags=$$tags"; goflags="$$GOFLAGS -tags=$$tags"; fi; \
		echo "==> go vet ($$tags)"; go vet $$flag ./... || exit 1; \
		echo "==> staticcheck ($$tags)"; staticcheck $$flag ./... || exit 1; \
		echo "==> errcheck ($$tags)"; errcheck -asserts $$flag ./... || exit 1; \
		echo "==> ineffassign ($$tags)"; GOFLAGS="$$goflags" ineffassign ./... || exit 1; \
		echo "==> exhaustive ($$tags)"; GOFLAGS="$$goflags" exhaustive -d ./... || exit 1; \
	done
	@echo "==> misspell"
	@files=$$($(GO_FILES)); [ -z "$$files" ] || misspell -locale US -source=go -error $$files
	@echo "==> typos"
	@typos --locale en-us

## security: run every security scanner — gosec, then govulncheck
security: security-gosec security-govulncheck

## security-gosec: scan for insecure code patterns per build-tag set
security-gosec:
	@for tags in $(ANALYSIS_TAG_SETS); do \
		if [ "$$tags" = "untagged" ]; then flag=""; else flag="-tags=$$tags"; fi; \
		echo "==> gosec ($$tags)"; \
		gosec -quiet -exclude-generated $$flag ./... || exit 1; \
	done

## security-govulncheck: check dependencies against the Go vulnerability database
security-govulncheck:
	@echo "==> govulncheck"
	govulncheck ./...

## test: run the unit tests (alias for test-units)
test: test-units
	@echo "unit tests only; run 'make test-all' to add the boundary and blackbox suites"

## test-all: run every suite — units, boundaries, then blackbox
test-all: test-units test-boundaries test-blackbox

## test-blackbox: run blackbox tests of the built process against real dependencies
test-blackbox: build
	go test -tags blackbox $(INTEGRATION_FLAGS) ./...

## test-boundaries: run boundary tests of the I/O adapters against real dependencies
test-boundaries:
	go test -tags boundary $(INTEGRATION_FLAGS) ./...

## test-units: run the in-process unit and collaboration tests under the race detector
test-units:
	go test -race ./...

## verify-formal: build and verify all Lean 4 formal proofs under formal/ (opt-in)
verify-formal:
	@sh ./formal/scripts/verify-formal.sh

## verify-formal-diff: build the Lean differential oracle and cross-check Go CRDT reduction and validation (opt-in)
verify-formal-diff:
	cd formal && lake build crdt-oracle
	go test -tags formal -count=1 ./internal/crdt
