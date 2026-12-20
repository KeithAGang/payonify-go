#!/usr/bin/env bash
# Checks the local webhook captures in webhooks/ against PAYONIFY_WEBHOOK_SECRET (from .env).
# Makes no Payonify calls. Output names only capture numbers and error kinds, never contents.
set -euo pipefail
cd "$(dirname "$0")/.."
set -a && source .env && set +a
GOTOOLCHAIN=go1.26.12 go test -tags integration -run '^TestCaptures$' -v -count=1 ./webhook/
