#!/usr/bin/env bash
# The one gate every change must pass. Runs on Go 1.26.12 (the module floor), not the newer local Go.
# Set CHECK_GO to run it on another toolchain, for example CHECK_GO=go1.27.5 scripts/check.sh.
# Stops at the first failing check; the last "==>" header printed names it.
set -euo pipefail
cd "$(dirname "$0")/.."

STATICCHECK_VERSION=v0.8.2
GOVULNCHECK_VERSION=v1.11.0
DEADCODE_VERSION=v0.54.0

export GOTOOLCHAIN=${CHECK_GO:-go1.26.12}
got=$(go env GOVERSION)
if [ "$got" != "$GOTOOLCHAIN" ]; then
  echo "wrong Go toolchain: want $GOTOOLCHAIN, got $got" >&2
  exit 1
fi

echo "==> gofmt"
unformatted=$("$(go env GOROOT)/bin/gofmt" -l .)
if [ -n "$unformatted" ]; then
  echo "files need gofmt:" >&2
  echo "$unformatted" >&2
  exit 1
fi

# vet, staticcheck, test and tidy for one module directory ($1). Coverage is root only.
module_checks() {
  local dir=$1 cover=() tags=()
  # The root module also has the live suite behind -tags integration; vet and staticcheck must compile it.
  # Tests don't get the tag: the live suite never runs in the gate.
  if [ "$dir" = . ]; then
    cover=(-coverprofile=coverage.out)
    tags=(-tags integration)
  fi
  echo "==> vet ($dir)"
  (cd "$dir" && go vet "${tags[@]}" ./...)

  echo "==> staticcheck ($dir)"
  (cd "$dir" && go run "honnef.co/go/tools/cmd/staticcheck@${STATICCHECK_VERSION}" "${tags[@]}" ./...)

  echo "==> test ($dir)"
  (cd "$dir" && go test -race -shuffle=on -count=1 "${cover[@]}" ./...)
  if [ "$dir" = . ]; then
    go tool cover -func=coverage.out | tail -n 1
  fi

  echo "==> tidy ($dir)"
  (cd "$dir" && go mod tidy -diff)
}

module_checks .
module_checks contract

# Dead code: private code that only tests use, then anything no test or program reaches.
echo "==> dead code"
go run "honnef.co/go/tools/cmd/staticcheck@${STATICCHECK_VERSION}" -tests=false -checks U1000 ./...
dead=$(go run "golang.org/x/tools/cmd/deadcode@${DEADCODE_VERSION}" -test ./...)
if [ -n "$dead" ]; then
  echo "$dead" >&2
  exit 1
fi

for dir in . contract; do
  echo "==> govulncheck ($dir)"
  (cd "$dir" && go run "golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}" ./...)
done

echo "all checks passed"
