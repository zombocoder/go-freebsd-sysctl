.PHONY: all build examples test test-unit test-race test-fuzz test-integration \
	fmt fmt-check vet lint bench clean freebsd-check remote help

# Works with both FreeBSD make and GNU make: no GNU-only functions.

GOCMD=go
GOTEST=$(GOCMD) test
TEST_FLAGS=
FUZZTIME=30s

# Remote FreeBSD test host used by `make remote T=<target>`.
TEST_HOST?=freebsd-test
REMOTE_DIR?=go-freebsd-sysctl
T?=test-unit

EXAMPLES=examples/osinfo

all: fmt-check vet build

##@ Build

build: ## Build all packages, the CLI and examples (no cgo needed)
	CGO_ENABLED=0 $(GOCMD) build ./...
	CGO_ENABLED=0 $(GOCMD) build -o sysctlctl ./cmd/sysctlctl
	@for d in $(EXAMPLES); do \
		if [ -d $$d ]; then CGO_ENABLED=0 $(GOCMD) build -o $$d/main ./$$d || exit 1; fi; \
	done

##@ Testing

test: test-unit ## Alias for test-unit

test-unit: ## Unit tests; on FreeBSD also native read-only tests and the ABI gate
	$(GOTEST) $(TEST_FLAGS) -count=1 ./...

# On FreeBSD the race detector refuses to run with ASLR enabled. The
# race-relevant code is pure Go and tested with -race on Linux/macOS.
test-race: ## Unit tests with the race detector (Linux/macOS)
	@if [ "$$(uname -s)" = FreeBSD ]; then \
		echo "test-race: the Go race detector needs ASLR disabled on FreeBSD; run it on Linux or macOS"; \
		exit 1; \
	fi
	$(GOTEST) $(TEST_FLAGS) -count=1 -race ./...

test-fuzz: ## Run every fuzz target for FUZZTIME each
	$(GOTEST) -run '^$$' -fuzz=FuzzParseOIDFmt -fuzztime=$(FUZZTIME) ./internal/abi
	$(GOTEST) -run '^$$' -fuzz=FuzzDecodeMIB -fuzztime=$(FUZZTIME) ./internal/abi
	$(GOTEST) -run '^$$' -fuzz=FuzzDecodeValue -fuzztime=$(FUZZTIME) .
	$(GOTEST) -run '^$$' -fuzz=FuzzValidateName -fuzztime=$(FUZZTIME) .
	$(GOTEST) -run '^$$' -fuzz=FuzzFormatConf -fuzztime=$(FUZZTIME) .

test-integration: freebsd-check ## Write tests against the real kernel (root; restores what it changes)
	@if [ "$$(id -u)" -ne 0 ]; then \
		echo "Error: integration tests require root. Run: doas make test-integration"; \
		exit 1; \
	fi
	$(GOTEST) -tags integration -count=1 -p 1 -v ./tests/integration

bench: ## Run benchmarks
	$(GOTEST) -run '^$$' -bench=. -benchmem ./...

##@ Code quality

fmt: ## Format Go sources
	gofmt -w .

fmt-check: ## Fail if any file is not gofmt-formatted
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "Not gofmt-formatted:"; echo "$$out"; exit 1; fi

vet: ## go vet for this OS and both FreeBSD architectures
	$(GOCMD) vet ./...
	GOOS=freebsd GOARCH=amd64 $(GOCMD) vet -tags integration ./...
	GOOS=freebsd GOARCH=arm64 $(GOCMD) vet ./...

lint: fmt-check vet ## fmt-check + vet (+ staticcheck when installed)
	@if command -v staticcheck >/dev/null 2>&1; then staticcheck ./...; fi

##@ Remote FreeBSD host

remote: ## Copy the tree to TEST_HOST and run `make T` there (T=test-integration runs under doas)
	git ls-files -z -co --exclude-standard | COPYFILE_DISABLE=1 tar --null -T - -cf - | \
		ssh $(TEST_HOST) sh -c "'rm -rf $(REMOTE_DIR) && mkdir -p $(REMOTE_DIR) && tar -xf - -C $(REMOTE_DIR) 2>/dev/null'"
	@if [ "$(T)" = "test-integration" ]; then \
		ssh $(TEST_HOST) sh -c "'cd $(REMOTE_DIR) && doas env PATH=\$$PATH:/usr/local/bin HOME=\$$HOME make $(T)'"; \
	else \
		ssh $(TEST_HOST) sh -c "'cd $(REMOTE_DIR) && make $(T)'"; \
	fi

##@ Maintenance

clean: ## Remove build artifacts
	$(GOCMD) clean
	rm -f coverage.out sysctlctl
	@for d in $(EXAMPLES); do rm -f $$d/main; done

freebsd-check:
	@test "$$(uname -s)" = "FreeBSD" || { echo "Error: requires FreeBSD"; exit 1; }

help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} \
		/^##@/ { printf "\n%s\n", substr($$0, 5) } \
		/^[a-zA-Z0-9_-]+:.*## / { printf "  %-18s %s\n", $$1, $$2 }' Makefile
