---
name: sdk-audit
description: Audit this repo for leaked secrets, dead code, duplicated helpers and claims the code doesn't back up.
disable-model-invocation: true
---

Report first, fix second. The report is the deliverable; each fix lands on its own branch through `sdk-change`.

1. **Run both scripts at the same time**: `scripts/check.sh` and `scripts/audit.sh`. Done when each has exited and every failure is in the report. Treat a secret match as real until you've traced the value to a fake or to `api/openapi.yaml`. A real one gets revoked at Payonify first, because deleting it leaves it in the history.
2. **Look for duplication** the tools can't see: compare the six `*_params.go` and six `*_service.go` files, then helpers that do the same job under two names. Done when every pair is compared. Report a shared helper only if it makes the code shorter to read.
3. **Check every claim** in README "Limitations", `docs/REVIEW.md` and the comments on exported names against the code, the tests and the live findings in `docs/SPEC.md`. Done when each claim is backed, corrected or listed as unproven.
4. **Report** in a table: finding, file and line, evidence, and suggested fix, riskiest first. List what you checked and found clean, and what you couldn't check.
