# payonify-go

Go SDK for the Payonify payments API (Zimbabwe: EcoCash, OneMoney, InnBucks, O'mari, cards).
Module `github.com/KeithAGang/payonify-go`, package `payonify`. Pre-release v0.

## Read first

1. `docs/HANDOFF.md`: current state and the next step. Update it after every task.
2. `docs/PLAN.md`: decisions, error design, the per-task workflow, the task brief format, Sections 0 to 7.
3. `docs/SPEC.md`: endpoints, cross-cutting rules, webhooks, SDK design, open questions.
4. `GLOSSARY.md`: the domain language and the ERD. Use its terms in code, docs and chat, and update it when a term is settled.
5. `api/openapi.yaml`: Payonify's OpenAPI 3.1 spec (v1.0.0), the source of truth for field names, types and
   enums. Where it disagrees with SPEC.md, the YAML wins. Provenance is in `api/README.md`.

## Hard rules

- The Go floor is `go 1.26.0`. Don't use any API added in Go 1.27, such as `encoding/json/v2` or the `uuid` package. The local toolchain is newer, and `go vet` (stdversion) catches it. `scripts/check.sh` runs everything on Go 1.26.12 through `GOTOOLCHAIN`, so a bare `go test` in the shell (Go 1.27.3) is not the check that counts.
- The root module uses the standard library only: no `require` lines. Test-only third-party code lives in the nested `contract/` module.
- Money is always `int64` minor units. Never use floats.
- Write the types by hand; don't generate them from the YAML.
- Errors follow the rustc-style design in `docs/PLAN.md`: typed errors, golden-tested messages, and secrets never in any output.
- No Claude attribution on commits or PRs.
- Never commit keys, webhook secrets, or `.env`. Live tests use only `pk_test_`/`sk_test_` keys and refuse `*_live_`.
- Ask Keith before any external action (creating webhook URLs, network calls with keys) and before installing tools.

## Workflow

Opus orchestrates. For each task: grill it with Keith where a real decision is open, write a brief in `docs/tasks/`, and have a Sonnet subagent do the test-first work. Opus then verifies the result itself (`scripts/check.sh`, mutation checks that the right tests fail, every golden file read), commits, and updates `docs/HANDOFF.md`. Since task 1.2b, Keith doesn't review diffs, approve test lists or explain back: exhaustive tests are the gate. Ask him only real decisions and external actions. Details are in `docs/PLAN.md`, under "How every task runs".

## Layout

```
client.go transport.go send.go response.go           core: client, request building, retries, responses (Section 1)
error.go errfmt.go codes.go json.go                  errors, rustc-style %+v, error codes, thin JSON wrappers
internal/wire/                                       the only non-test encoding/json importer (encode, decode, scrubbed snippets)
types.go list.go pathid.go                           shared types, list paging, path ID checks
charge.go charge_params.go charge_service.go         charges (Section 2)
payment_method.go                                    EcoCash/OneMoney/InnBucks/O'mari helpers, LocalNumber
integration_test.go livekeys_test.go                 live test-mode suite (-tags integration), test-key guard
cmd/webhook-receiver/  compose.yaml                  webhook capture behind a Cloudflare tunnel (dev tool)
webhook/        signature verification, typed events (Section 3)
refund*.go checkout*.go                             refunds and checkout sessions (Section 4)
destination.go payout*.go transfer*.go reversal*.go  payouts, transfers, reversals (Section 5)
payonifytest/   test numbers, fake server for SDK users (Section 7)
contract/       nested module: OpenAPI contract tests (own go.mod)
testdata/       error goldens, error codes, charge fixtures
api/            openapi.yaml and its provenance
docs/           PLAN, HANDOFF, SPEC, tasks/
```

## Commands

```
scripts/check.sh                                     the gate; must pass before every commit
scripts/live.sh                                      live test-mode suite; ask Keith first
mkdir -p -m 700 webhooks && docker compose up -d --build   webhook receiver + tunnel; ask Keith first
docker compose down
```

## json/v2

Use `encoding/json` v1 for now. Move to `encoding/json/v2` when the floor goes to Go 1.27 (around May 2027). Keep every encode and decode behind `internal/wire/wire.go`, so that move stays one file. `imports_test.go` enforces it.
