# Keep GO_VERSION in sync with .go-version and go.mod.
GO_VERSION := 1.27.4
GOLANGCI_LINT_VERSION := v2.15.0
export GOTOOLCHAIN := go$(GO_VERSION)

.PHONY: check check-toolchain lint vet test workflow-test integration-smoke

check: lint vet test workflow-test

check-toolchain:
	@read pinned < .go-version; test "$$pinned" = "$(GO_VERSION)"
	@test "$$(go list -m -f '{{.GoVersion}}')" = "$(GO_VERSION)"
	@test "$$(go env GOVERSION)" = "go$(GO_VERSION)"

# go run pins the linter without changing the application module or PATH tools.
lint: check-toolchain
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run ./...

vet: check-toolchain
	go vet ./...

test: check-toolchain
	go test -race ./...

workflow-test:
	PYTHONDONTWRITEBYTECODE=1 python3 -m unittest scripts/test_openspec_gate.py scripts/test_workflow_paths.py
	PYTHONDONTWRITEBYTECODE=1 python3 scripts/workflow_paths.py
