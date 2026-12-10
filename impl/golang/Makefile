# Nitpicking Go Implementation — build, test, and quality automation.
#
# `make help` lists every public target alphabetically with its one-line
# description. The listing is generated from the `## target: description`
# comments below, so a new target documents itself by carrying one.
#
# MODULE SETTINGS holds what legitimately differs between Go modules that share
# this layout; COMMON SETTINGS and the targets are the same in every module,
# except for targets whose description comment begins "Module-specific.", and
# change in all of them together.
#
# Every target is phony; there are no file-based rules, because the Go toolchain
# already does its own staleness tracking and a second layer of it here would
# only ever be wrong.
#
# Every tool a target runs comes from PATH. The repository's mise.toml pins each
# one, together with the Go toolchain, and `mise install` provisions them all.


###############################################################################
# MODULE SETTINGS

PROJECT       := nitpicking
APPS          := np nitpicking

# The build-tag sets the type-checked analyses run under, one pass per set; the
# literal "untagged" names the default set, which has no -tags flag. A
# type-checked analysis sees only the packages its tags select, so list every
# build tag the module's files use.
ANALYSIS_TAG_SETS := untagged boundary blackbox

# Git pathspecs that exclude generated Go code from formatting and spelling
# checks, such as ':!:internal/gen/'. goimports rewrites generated files however
# it finds them, and gofumpt applies its stricter rules to any file handed to it
# by path.
GENERATED_PATHSPECS :=

# Checks `ci` runs before the common ones.
CI_EXTRA_CHECKS :=


###############################################################################
# COMMON SETTINGS

BUILD_DIR     := dist

# The Linux artifact is built for the host architecture. HOST_ARCH is asked of the
# toolchain rather than of uname, so it is already spelled the way Go, and therefore
# the container runtime and Kubernetes, spell it: `arm64`, never `aarch64`.
HOST_ARCH     := $(shell go env GOARCH)

# Static, cgo-free binaries. netgo and osusergo keep name and user resolution in
# Go, so the release image needs no libc. -buildvcs=true embeds the commit and
# whether the tree was modified, which the binary reads back at run time with
# debug.ReadBuildInfo; nothing is injected through -ldflags -X.
#
# -s  strip debugging symbols to make the executable smaller
# -w  strip DWARF debug info to make the executable smaller
CGO_ENABLED   := 0
BUILD_TAGS    := netgo,osusergo
GO_BUILD_FLAGS := -buildmode=exe -buildvcs=true -ldflags='-s -w' -mod=readonly -tags='$(BUILD_TAGS)' -trimpath

# The command that lists the hand-written Go files in this module: every Go file
# Git does not ignore, including new files not yet added, except vendored code,
# test fixtures under testdata, and the generated code GENERATED_PATHSPECS names.
GO_FILES       = git ls-files --cached --others --exclude-standard '*.go' \
	':(exclude,glob)**/vendor/**' ':(exclude,glob)**/testdata/**' \
	$(GENERATED_PATHSPECS)

# Boundary and blackbox suites start real dependencies, so they need a longer
# deadline than the default 10 minutes, run serially, and are never cached: a
# green run means the dependencies really came up just now.
INTEGRATION_FLAGS := -count=1 -timeout=30m -p 1

.DEFAULT_GOAL := help
.PHONY: build build-linux ci clean dependencies-upgrade format help lint security security-gosec security-govulncheck test test-all test-blackbox test-boundaries test-units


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
#
# The output file names carry their target platform, which keeps them from
# overwriting the host binaries `build` produces.
build-linux:
	@mkdir -p $(BUILD_DIR)
	@for app in $(APPS); do \
		CGO_ENABLED=$(CGO_ENABLED) GOOS=linux GOARCH=$(HOST_ARCH) go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/$$app.linux-$(HOST_ARCH) ./cmd/$$app || exit 1; \
		echo "built $(BUILD_DIR)/$$app.linux-$(HOST_ARCH)"; \
	done

## ci: run the pull-request gate — lint, security, unit tests, Linux build
#
# The boundary and blackbox suites are deliberately absent: they start real
# dependencies, and a build server that must pull images to decide whether a
# commit is sound fails for reasons having nothing to do with the commit.
ci: $(CI_EXTRA_CHECKS) lint security test-units build-linux

## clean: remove build artifacts and the test cache
clean:
	rm -rf $(BUILD_DIR)
	go clean -testcache

## dependencies-upgrade: upgrade every dependency to its latest version, then tidy
#
# Only this module's dependencies. The tools are pinned in mise.toml and upgraded
# there with `mise upgrade --bump --exclude go`.
dependencies-upgrade:
	go get -u ./...
	go mod tidy

## format: rewrite the hand-written Go files with goimports, then gofumpt
format:
	@files=$$($(GO_FILES)); \
	if [ -n "$$files" ]; then goimports -w $$files && gofumpt -w $$files; fi

## help: list the available targets
#
# Sorting happens on the target name alone, before the description is joined back
# on. Sorting the whole "name: description" line instead puts `test` after
# `test-units`, because ':' sorts above '-' in ASCII.
help:
	@echo "$(PROJECT) — available targets:"
	@echo
	@grep -hE '^## [a-z0-9-]+:' $(MAKEFILE_LIST) \
		| sed -e 's/^## //' \
		| awk -F': ' '{ printf "%s\t%s\n", $$1, $$2 }' \
		| sort \
		| awk -F'\t' '{ printf "  %-22s %s\n", $$1, $$2 }'

## lint: check formatting, run the analyzers per build-tag set, then check spelling
#
# The formatters run in check mode, so lint never mutates the tree and is safe in
# CI and in a pre-commit hook. The type-checked analyzers run once per entry in
# ANALYSIS_TAG_SETS. go vet, staticcheck, and errcheck take a -tags flag;
# ineffassign and exhaustive have none and read the tags from GOFLAGS instead.
# errcheck's -asserts catches unchecked type assertions, and -blank is
# deliberately not set, because a justified discard is written `_ = f()`.
# exhaustive's -d accepts a default case as exhaustive.
#
# go-errorlint is pinned but not run: v1.8.0 cannot load packages compiled by
# Go 1.27. Add `GOFLAGS="$$goflags" go-errorlint -errorf ./...` to the loop once
# a release can.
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
#
# Once per entry in ANALYSIS_TAG_SETS, because gosec analyzes only the files the
# tags select. gosec ignores GOFLAGS, so the tags go on its own -tags flag.
security-gosec:
	@for tags in $(ANALYSIS_TAG_SETS); do \
		if [ "$$tags" = "untagged" ]; then flag=""; else flag="-tags=$$tags"; fi; \
		echo "==> gosec ($$tags)"; \
		gosec -quiet -exclude-generated $$flag ./... || exit 1; \
	done

## security-govulncheck: check dependencies against the Go vulnerability database
#
# Kept separate from gosec because it is not hermetic: it needs network access and
# consults a database that changes independently of this repository, so an
# unchanged commit can begin failing the day a CVE is published against a
# dependency.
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
