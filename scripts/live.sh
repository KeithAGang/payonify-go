#!/usr/bin/env bash
# Runs the live test-mode suite. Needs .env with PAYONIFY_TEST_PK and PAYONIFY_TEST_SK, and the webhook
# URL set on the Payonify test project. Refuses live keys (see liveKeys).
set -euo pipefail
cd "$(dirname "$0")/.."
set -a && source .env && set +a
export GOTOOLCHAIN=go1.26.12
go test -tags integration -run '^TestLive' -v -count=1 -timeout 10m . 2>&1 | tee live.out
