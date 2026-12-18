#!/usr/bin/env bash
# The one gate every task must pass. Runs on Go 1.26.12 (the module floor), not the newer local Go.
# Stops at the first failing check; the last "==>" header printed names it.
set -euo pipefail
cd "$(dirname "$0")/.."

STATICCHECK_VERSION=v0.8.2
GOVULNCHECK_VERSION=v1.11.0

export GOTOOLCHAIN=go1.26.12
got=$(go env GOVERSION)
if [ "$got" != "go1.26.12" ]; then
  echo "wrong Go toolchain: want go1.26.12, got $got" >&2
  exit 1
fi

echo "==> gofmt"
unformatted=$("$(go env GOROOT)/bin/gofmt" -l .)
if [ -n "$unformatted" ]; then
  echo "files need gofmt:" >&2
  echo "$unformatted" >&2
  exit 1
fi

echo "==> vet"
go vet ./...

echo "==> staticcheck"
go run "honnef.co/go/tools/cmd/staticcheck@${STATICCHECK_VERSION}" ./...

echo "==> test"
go test -race -shuffle=on -count=1 -coverprofile=coverage.out ./...
go tool cover -func=coverage.out | tail -n 1

echo "==> tidy"
go mod tidy -diff

echo "==> govulncheck"
go run "golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}" ./...

echo "all checks passed"
