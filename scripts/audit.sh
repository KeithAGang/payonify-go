#!/usr/bin/env bash
# Checks what scripts/check.sh can't see in the code alone: secrets in the whole git history, files that
# shouldn't be tracked, and test data nothing uses. Makes no Payonify calls.
# Exits 1 if any check fails, after running them all.
set -euo pipefail
cd "$(dirname "$0")/.."

GITLEAKS_VERSION=v8.30.1
export GOTOOLCHAIN=${CHECK_GO:-go1.26.12}
failed=0

echo "==> secrets in every commit"
if [ "$(git rev-parse --is-shallow-repository)" = true ]; then
  echo "this clone has no full history; run: git fetch --unshallow" >&2
  failed=1
fi
go run "github.com/zricethezav/gitleaks/v8@${GITLEAKS_VERSION}" git --log-opts=HEAD --redact --verbose --no-banner . || failed=1

echo "==> files that should not be tracked"
if git ls-files | grep -E '(^|/)(\.env(\..*)?|webhooks/.*|live\.out|coverage\.out|.*\.(pem|key|test|exe))$'; then
  failed=1
fi

echo "==> test data nothing uses"
while read -r f; do
  name=$(basename "$f")
  if ! git grep -q -F -e "$name" -e "\"${name%.*}\"" -- '*.go'; then
    echo "$f"
    failed=1
  fi
done < <(git ls-files | grep '/\?testdata/')

[ "$failed" = 0 ] && echo "audit passed" || { echo "audit failed" >&2; exit 1; }
