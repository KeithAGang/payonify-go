---
name: sdk-change
description: Make one small, tracked change to this SDK. Use when fixing a bug, adding a feature or cleaning up code here.
---

One branch, one purpose, one reviewable diff: aim for under 150 lines outside tests, and split anything larger.

1. **Branch from `main`.** State the problem in one sentence. For a bug, prove it with a failing test before you touch the code.
2. **Make the smallest change that passes.** Remove what it replaces in the same commit.
3. **Plant faults.** In a scratch copy, break each line you changed, one at a time. Done when a test fails for every one; a fault nothing catches needs a new test.
4. **Run the checks** at the same time: `scripts/check.sh`, `CHECK_GO=go1.27.5 scripts/check.sh` in a second copy, and `scripts/audit.sh`. Done when all three exit 0. Go 1.27 words some JSON errors differently.
5. **Update the claims.** If the change affects README "Limitations", `docs/SPEC.md` or `docs/REVIEW.md`, change them on the same branch. A changed part goes back to "Nobody yet" in `docs/REVIEW.md`.
6. **Hand over** the branch with the pull request template filled in: what changed, how it was tested, whether it has run against Payonify, and that AI wrote it.

Get the owner's go-ahead before pushing, before `scripts/live.sh`, and before starting the webhook receiver: they reach the outside world.
