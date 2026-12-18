# Handoff: payonify-go

Last updated: 2026-12-18, after 0.2 and 0.3 were committed (`a9c31a3`, `8efe244`).

Read this file first in every new session. It is the single source of truth for where the work stands. Update it at the end of every task.

## What this project is

A zero-dependency Go SDK for the Payonify payments API (Zimbabwe: EcoCash, OneMoney, InnBucks, O'mari, cards). Module `github.com/keithgang/payonify-go`, package `payonify`. Real money moves through it, so every line is tested and Keith must understand all of it before it is committed.

## Read in this order

1. `docs/HANDOFF.md` (this file): current state and next step.
2. `docs/PLAN.md`: the approved plan. It holds the decisions, the error design, the per-task workflow, the task brief format, and Sections 0 to 7.
3. `docs/SPEC.md`: the API spec (endpoints, rules, webhooks, SDK design).
4. `api/openapi.yaml`: the OpenAPI 3.1 spec, which wins wherever it disagrees with SPEC.md. It is about 5,400 lines, so read only the parts you need (`components.schemas` runs from line 93 to line 2642; `paths` starts at line 2889). Where it came from is recorded in `api/README.md`.
5. `CLAUDE.md`: the hard rules, which are loaded automatically.

## How we work

The full loop is in `docs/PLAN.md`, under "How every task runs". In short:

- The main session (Opus) orchestrates. It grills each task with Keith (`mattpocock-skills:grilling`), writes a brief in `docs/tasks/NN-name.md`, and hands it to a fresh Sonnet subagent (Agent tool, `subagent_type: general-purpose`, `model: sonnet`).
- The subagent writes failing tests first, then the code. It never commits.
- Opus reviews the diff and runs the checks itself. Then Keith walks the diff and explains it back.
- Only then: commit with no Claude attribution, and update this file.
- Keep tasks small: one test-first cycle and about 150 lines of production code at most.

## Decisions already made (do not re-open)

| Topic | Decision |
| --- | --- |
| Module path | `github.com/keithgang/payonify-go` |
| Go floor | `go 1.26` until about May 2027. Use `encoding/json` v1 for now, kept behind one file so the later move to json/v2 stays small. |
| Runtime dependencies | None |
| Test dependencies | Root module: standard library only. The OpenAPI contract test lives in a nested module `contract/` (its own `go.mod` with a `replace ../`), which may use a YAML parser and `go-cmp`. |
| HTTP | Accept a `Doer` interface. The 30 s timeout applies per attempt, through a context. |
| Errors | rustc-level clarity, with five error types: `ConfigError`, `ValidationError`, `Error`, `TransportError`, `DecodeError`. See "Error design" in `docs/PLAN.md`. |
| Webhook receiver | webhook.site for now; our own receiver behind cloudflared in Section 3 |
| Attribution | None on commits or PRs. `.claude/settings.local.json` enforces it. |

## Environment facts (checked 2026-12-17)

- The local toolchain is Go 1.27.3. `encoding/json/v2` and the standard `uuid` package exist only from Go 1.27, so they must not be used while the floor is 1.26. `go vet`'s stdversion check catches this.
- From Go 1.26 we can use `errors.AsType` and `new(expr)`. From 1.25 we can use `testing/synctest`.
- staticcheck, govulncheck and golangci-lint are not installed. Ask Keith before installing any of them.
- There is no GitHub remote yet. Once there is one, offer to add the repo to Keith's weekly CVE routine.

## Status

| Task | State |
| --- | --- |
| 0.1 Attribution off, memory saved | Done (2026-12-18). `.claude/settings.local.json` is local and gitignored. |
| 0.2 Layout | Done (2026-12-18), commit `a9c31a3`. Keith reviewed the walkthrough and chose to skip the explain-back for this scaffolding. |
| 0.3 `go.mod` and `doc.go` | Done (2026-12-18), commit `8efe244`. Vet and build pass. |
| 0.4 `scripts/check.sh` | Not started |
| 0.5 Contract harness in `contract/` | Not started |
| 0.6 webhook.site URL | Not started. Needs Keith's OK, because it's an external action. |
| 0.7 Live webhook signature check | Not started. Needs the webhook secret: **tell Keith when we reach it** (see "Open items"). |
| Sections 1 to 7 | Not started |

## Next step

Grill task 0.4 (`scripts/check.sh`) with Keith. Settle there:
- Whether to install staticcheck, govulncheck and golangci-lint v2 (pinned versions, advisories checked first).
- Whether `check.sh` loads `.env` when the file exists.

Settled in the 0.2 grilling:
- MIT licence.
- `.agent/` deleted.
- Opus did 0.2 and 0.3 directly, with no subagent.
- The docs are committed under `docs/`.
- Only `CLAUDE.md`, no `AGENTS.md`.
- Section 0 goes on `main`; each later section gets its own branch.
- The local OpenAPI copy had CRLF line endings. It was replaced with upstream's LF bytes, which are otherwise identical, and `.gitattributes` now forces LF.

## Open items waiting on Keith

- Permission to `go install` pinned versions of staticcheck, govulncheck and golangci-lint v2. Check advisories first, as his global CLAUDE.md requires.
- Permission to create the webhook.site URL (0.6).
- **Webhook secret: remind Keith when we reach 0.6.** Payonify issues the `whsec_…` secret, not webhook.site. The order is: we create the webhook.site URL, Keith sets it on his Payonify **test** project in the dashboard, Payonify gives him the secret, and he fills in `PAYONIFY_WEBHOOK_SECRET` in `.env`. Until a webhook URL is set, every API call returns 422 `invalid_webhook` (SPEC.md, cross-cutting rules).

## Secrets

- Keys live in `.env` at the repo root: gitignored, mode `600`, created 2026-12-18 with empty `PAYONIFY_TEST_PK`, `PAYONIFY_TEST_SK` and `PAYONIFY_WEBHOOK_SECRET` lines. Keith fills it in by hand.
- Claude never reads, prints or edits a filled-in `.env`, and never asks for keys in chat. Load it with `set -a && source .env && set +a`.
- The webhook.site token also goes in `.env` at 0.6. Ask Keith to add that line himself, or to close the file first.

## Prompt for a fresh session

> Read docs/HANDOFF.md, then docs/PLAN.md. We're continuing the payonify-go SDK. Start with the "Next step" section: grill task 0.4 with me using the mattpocock-skills:grilling skill before writing any brief or code.
