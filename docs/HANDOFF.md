# Handoff: payonify-go

Last updated: 2026-12-19, Section 2 started on branch `section-2-charges` (Section 1 merged into `main`).

Read this file first in every new session. It is the single source of truth for where the work stands. Update it at the end of every task.

## What this project is

A zero-dependency Go SDK for the Payonify payments API (Zimbabwe: EcoCash, OneMoney, InnBucks, O'mari, cards). Module `github.com/keithgang/payonify-go`, package `payonify`. Real money moves through it, so every line is tested and Keith must understand all of it before it is committed.

## Read in this order

1. `docs/HANDOFF.md` (this file): current state and next step.
2. `docs/PLAN.md`: the approved plan. It holds the decisions, the error design, the per-task workflow, the task brief format, and Sections 0 to 7.
3. `docs/SPEC.md`: the API spec (endpoints, rules, webhooks, SDK design).
4. `api/openapi.yaml`: the OpenAPI 3.1 spec, which wins wherever it disagrees with SPEC.md. It is about 5,400 lines, so read only the parts you need (`components.schemas` runs from line 93 to line 2642; `paths` starts at line 2889). Where it came from is recorded in `api/README.md`.
5. `GLOSSARY.md`: the domain language and the ERD.
6. `CLAUDE.md`: the hard rules, which are loaded automatically.

## How we work

The full loop is in `docs/PLAN.md`, under "How every task runs". In short:

- The main session (Opus) orchestrates. It grills each task with Keith (`mattpocock-skills:grilling`), writes a brief in `docs/tasks/NN-name.md`, and hands it to a fresh Sonnet subagent (Agent tool, `subagent_type: general-purpose`, `model: sonnet`).
- The subagent writes failing tests first, then the code. It never commits.
- Opus reviews the diff and runs `scripts/check.sh` itself, plus mutation checks. **Since 1.2b, Keith doesn't review diffs, approve test lists or explain back: exhaustive tests are the gate.** Ask him only real decisions and external actions. The explain-back is there to show Keith understands the SDK design. Tooling and scaffolding (Section 0) skip it, and Keith says when to commit.
- Only then: commit with no Claude attribution, and update this file.
- Keep tasks small: one test-first cycle and about 150 lines of production code at most.

## Decisions already made (do not re-open)

| Topic | Decision |
| --- | --- |
| Module path | `github.com/keithgang/payonify-go` |
| Go floor | `go 1.26` until about May 2027. Use `encoding/json` v1 for now, kept behind one file so the later move to json/v2 stays small. |
| Runtime dependencies | None |
| Test dependencies | Root module: standard library only. The nested module `contract/` holds the OpenAPI contract tests. Its only dependency is `go.yaml.in/yaml/v3 v3.0.6`. go-cmp was dropped; add it only when a test needs struct diffs. |
| HTTP | Accept a `Doer` interface. The 30 s timeout applies per attempt, through a context. |
| Errors | rustc-level clarity, with five error types: `ConfigError`, `ValidationError`, `Error`, `TransportError`, `DecodeError`. See "Error design" in `docs/PLAN.md`. |
| Webhook receiver | Our own receiver (`cmd/webhook-receiver`) behind a dashboard-managed Cloudflare tunnel on Keith's domain, run with `docker compose` (changed 2026-12-19; replaces webhook.site). The domain stays out of the repo. |
| Attribution | None on commits or PRs. `.claude/settings.local.json` enforces it. |
| The gate | `scripts/check.sh`, on Go 1.26.12 through `GOTOOLCHAIN`. Steps: version check, gofmt (the 1.26 copy), vet, staticcheck, `go test -race -shuffle=on` plus a coverage total (no threshold), `go mod tidy -diff`, govulncheck. It stops at the first failure, never reads `.env`, and has no skip paths: offline means it fails. |
| Lint tools | staticcheck `v0.8.2` and govulncheck `v1.11.0`, run with `go run pkg@version` (no install, no `tools.mod`). No golangci-lint, no govm. Before bumping a version, check OSV. |

## Environment facts (checked 2026-12-18)

- The local toolchain is Go 1.27.3 in `/usr/local/go`. `check.sh` switches to Go 1.26.12, which is cached in the module cache. A bare `go test` in the shell still runs 1.27.3. `encoding/json/v2` and the standard `uuid` package exist only from Go 1.27, and under 1.26.12 they fail to compile.
- `GOPATH=~/go_workspace` is set through `go env -w` (`~/.config/go/env`), so Keith's shell and Claude's share one module cache. Keith's own tools are listed with versions in `~/go_workspace/tools-2026-12-18.txt`.
- OSV on 2026-12-18 listed no advisories for Go 1.26.12, staticcheck v0.8.2, govulncheck v1.11.0 or their dependencies. Go 1.26.0 has 53, so keep the patch version current.
- From Go 1.26 we can use `errors.AsType` and `new(expr)`. From 1.25 we can use `testing/synctest`.
- `check.sh` needs the network on every run: `go run pkg@version` asks the module proxy, and govulncheck fetches `vuln.go.dev`. The first run takes about 45 s, later runs about 3 s.
- There is no GitHub remote yet. Once there is one, offer to add the repo to Keith's weekly CVE routine.

## Status

| Task | State |
| --- | --- |
| 0.1 Attribution off, memory saved | Done (2026-12-18). `.claude/settings.local.json` is local and gitignored. |
| 0.2 Layout | Done (2026-12-18), commit `a9c31a3`. Keith reviewed the walkthrough and chose to skip the explain-back for this scaffolding. |
| 0.3 `go.mod` and `doc.go` | Done (2026-12-18), commit `8efe244`. Vet and build pass. |
| 0.4 `scripts/check.sh` | Done (2026-12-18), commit `7602eef`. Brief: `docs/tasks/0.4-check-sh.md`. All 12 planted-fault cases behaved as listed. Case 9 (offline) used a variant: the module proxy was served from the local cache and only `vuln.go.dev` was blocked, because blocking all HTTPS fails earlier, at staticcheck. |
| 0.5 Contract harness in `contract/` | Done (2026-12-19). Brief: `docs/tasks/0.5-contract-harness.md`. `checkSchema(t, spec, "Name", T{})` compares names only (both directions, exact case, every field tagged), plus a no-floats rule. The spec's sha256 is pinned to `api/README.md`. `check.sh` runs vet, staticcheck, test, tidy and govulncheck for `.` and `contract`. `schema.go` is 188 production lines, over the 150 budget, and Keith accepted that. **Known snag:** `Transfer.metadata` is a bare `type: object` (no properties, no additionalProperties), so the harness reports it as an unsupported shape. Decide in Section 5, probably by treating it as a free-form map. Type checking (int64, nullability, `omitempty`) is a later task, once the Section 1 types exist. |
| 0.6 Webhook receiver | Built (2026-12-19), not yet started. Brief: `docs/tasks/0.6-webhook-receiver.md`. `cmd/webhook-receiver` saves each `POST /hook/<RECEIVER_PATH_TOKEN>` as an exact `.body` plus a `.headers` file (atomic, 0600) in `webhooks/`; everything else gets an empty 404, unlogged; over 1 MB gets 413; a failed save gets 500 so Payonify retries. Logs never carry the body, header values or the token. `compose.yaml` runs it with `cloudflare/cloudflared:2026.12.2` (OSV: only installer advisories fixed by 2023); only the two needed variables enter the containers. 12 mutations caught. Keith created the dashboard tunnel and filled `.env`. **Running since 2026-12-19** (Keith's OK): the tunnel registered 4 connections (jnb01/jnb06). The first local POST got 500 because Docker had created `webhooks/` as root; fixed by creating it first (`mkdir -p -m 700 webhooks`) and `create_host_path: false` in compose. A local POST then saved a byte-identical body. The public route is verified end to end (wrong paths 404, the real path 200 with a byte-identical body; the route's service must be `http://receiver:8787`, not `localhost`). Cloudflare adds `Cf-*`, `Cdn-Loop` and `X-Forwarded-*` headers; `Payonify-Signature` passes through untouched. Next: Keith sets `https://<hostname>/hook/<RECEIVER_PATH_TOKEN>` on the Payonify test project. Stop with `docker compose down`. |
| 0.7 Live webhook signature check | Done (2026-12-19). A scratchpad script verified all 6 captured deliveries: the key is the whole `whsec_…` string, `t` is nanoseconds, the payload is `t + "." + rawBody`. The local WSL clock ran 4 s behind Payonify's and Cloudflare's, so Section 3's tolerance must be symmetric. See SPEC "Webhooks". |
| Section 1 order | 1.2a, 1.1, 1.2b, 1.2c, 1.3, 1.4, 1.5, 1.6 (settled 2026-12-19; see PLAN) |
| 1.2a Error types | Done (2026-12-19), on `section-1-core`. Brief: `docs/tasks/1.2a-error-types.md`. Five types: `ConfigError`, `ValidationError` (`Op` plus `Problems []Problem`), `Error`, `TransportError`, `DecodeError`, with one-line `Error()` messages, `IsCode`, `IsNotFound` and `IsInvalidParam`. `json.go` is the only `encoding/json` importer. In review, `redactKey` was tightened to show only a known key prefix, because the first rule leaked up to 7 characters of a malformed key. 180 production lines. Keith chose to skip the explain-back. |
| 1.1 Shared types | Done (2026-12-19). Brief: `docs/tasks/1.1-shared-types.md`. `Currency`, `Amount`, `Bool` (livemode, accepts strings or bools), `Timestamp` (`struct{ time.Time }`, Unix seconds, UTC, zero encodes as `null`), `Metadata` (at most 5 keys), `Date` (a calendar day in UTC+2, with `DateOf`). The validators return `[]Problem`. 77 production lines. Both fuzzers ran clean for 30 s. |
| 1.2b Formatter | Done (2026-12-19). Brief: `docs/tasks/1.2b-error-format.md`. `%+v` prints a rustc-style block (15 golden files in `testdata/errors/`), `LogValue()` feeds slog, and the no-leak test covers every verb and slog text and JSON. **Logs never carry response bodies or a `Problem.Got`**, because those can hold customers' personal data (tightened in review). Known: wrapping with `%w` loses `%+v` and `LogValue`; 1.6's example should show `errors.AsType` first. 206 production lines. |
| 1.2c Hints and codes | Done (2026-12-19). Brief: `docs/tasks/1.2c-codes-and-hints.md`. All 38 codes are consts in `codes.go`, each with a hint or a deliberate "no hint". `newAPIError` attaches the hint. Transport and decode errors carry fixed hints in `%+v`. A chain of tests keeps the spec = `testdata/error_codes.txt` = consts = hint keys; a new upstream code fails `check.sh`. |
| 1.3 Client | Done (2026-12-19). Brief: `docs/tasks/1.3-client.md`. `New(pk, sk, opts...)` refuses missing, whitespace-tainted, swapped, malformed or mixed-mode keys. Options: `WithBaseURL` (https only; http just for localhost), `WithHTTPClient`, `WithMaxRetries` (0 to 10), `WithAttemptTimeout` (1 s to 10 min), `WithUserAgent`. The secret key is a `secret` type that prints `[redacted]`, and `Client`/`config` print only the mode and base URL; seven security mutations were each caught. `Client` holds `*config`; `Mode()` reports test or live. Note for 1.4: a base URL may carry a path. 167 production lines. |
| 1.4a Request building | Done (2026-12-19). Brief: `docs/tasks/1.4a-request-building.md`. `newCall` encodes params once and fixes one UUIDv4 `Idempotency-Key` per POST (or `WithIdempotencyKey`'s, validated); `httpRequest` rebuilds an identical `*http.Request` per attempt (URL `base + /v1 + path`, Basic auth, Accept, User-Agent, Content-Type only with a body). In review, typed-nil params now send no body instead of `null`, and a redundant `GetBody` line was removed. |
| 1.4b Responses | Done (2026-12-19). Brief: `docs/tasks/1.4b-responses.md`. `readResponse` caps bodies at 10 MB, always drains (at most 1 MB more) and closes exactly once, decodes 2xx into `out` with a `LastResponse`, turns non-2xx into `*Error`, and turns decode failures into `*DecodeError` with field/want/got from `decodeFailure` in `json.go`. In review the 199/300 status edges were added to the tests after a boundary mutation survived. 48 production lines. |
| 1.4c Retries | Done (2026-12-19). Brief: `docs/tasks/1.4c-retries.md`. `c.request(...)` = `newCall` + `do`. `do` retries only connection errors, attempt timeouts and 429/500/502/503/504, reusing one call (same key and body); per-attempt `context.WithTimeout`; full-jitter backoff 1 s, 2 s, 4 s… capped at 30 s; `Retry-After` honoured up to 60 s, beyond that no retry; the caller's cancel or deadline stops everything as `TransportCanceled`. Tests run in `testing/synctest` with exact fake-clock timings; six money-safety mutations (new key per attempt, retrying 409, check order, cancel during wait, HTTP-date Retry-After, connection retries) were each caught; race passes three runs. 115 production lines. |
| 1.4d Path IDs, 1.5 List types | Done (2026-12-19). Brief: `docs/tasks/1.4d-1.5-path-ids-and-lists.md`. `pathID(param, prefix, id)` returns `[]Problem` for an empty, wrongly prefixed or bare-prefix ID (so `Transfers.Get("balance")` is refused) and `url.PathEscape`s a valid one; prefixes `ch_ cs_ re_ po_ tr_ rev_`. `ListParams` validates page size 1 to 100 and contradictory cursor combinations, collecting every problem; `Paging` and `List[T]` decode a page. 102 production lines. |
| 1.6 Examples, Section 1 exit | Done (2026-12-19). `example_test.go` holds five runnable examples (`New`, mixed modes, `%+v` after `errors.AsType`, a type-switch error handler, `DateOf`). Exit: both fuzzers ran 30 s clean; the line-by-line coverage review found four untested paths (the production jitter, a Doer returning nil/nil, cancel during a body read, cutting a Got inside a character), now covered in `edge_test.go` and each proven by a mutation. Two unreachable defensive branches remain uncovered (request-build errors after validated input). |
| Section 1 | **Complete** and merged into `main` (fast-forward to `880427c`). |
| Section 2 grilling | Done (2026-12-19). Decisions and the 2.1 to 2.4 split are in PLAN, "Section 2". |
| 2.1 Charge response types | Done (2026-12-19), commits `d35e9ad` (harness) and `a4b49ee`. Brief: `docs/tasks/2.1-charge-types.md`. `Charge` and its nested types (`Shipping`, `Address`, `PaymentMethodDetails`, `MobileMoneyDetails`, `PaymentCode`, `OTP`, `CardDetails`), open-set enums (`ChargeStatus`, `CancellationReason`, `PaymentMethodType`). `ClientSecret` prints `[redacted]` everywhere but JSON-encodes the real value; `snippet` scrubs `client_secret` values before the cut; `Charge.LogValue` logs 7 safe fields only. The harness now checks scalar types (integer → `int64`/`Timestamp`, boolean → bool kind, string → string kind; a bool kind may hold the `"true"`/`"false"` string enum, for `livemode`), so `Paging.PageSize` became `int64`. Six hand-written fixtures (the spec has no charge response examples) decode exactly, five strictly. A contract test pins the enum consts to the spec. 19 mutations each caught. `charge.go` is 164 lines, mostly types and doc comments. |
| 2.2 Params and validation | Done (2026-12-19). Brief: `docs/tasks/2.2-charge-params.md`. `PaymentMethod`/`MobileMoney`/`MobileMoneyAccount`/`OmariAccount`; helpers `EcoCash`, `OneMoney`, `InnBucks`, `InnBucksWithNumber`, `Omari`, `OmariOTP`; `LocalNumber` (drops whitespace incl. NBSP, `-.()`, then one prefix of `+263`/`00263`/`263`/`0`; fuzzed 30 s clean). `ChargeCreateParams`, `ChargeConfirmParams`, `ChargeCancelParams`, `ChargeListParams` (embeds `ListParams`) each have `validate() []Problem` collecting every problem; list `status`/`currency` filters are closed (`processing` refused with a hint). The OTP never appears in a Problem (no-leak canary). Contract checks all four request schemas plus the `source`, `cancellation_reason` and list-filter enums. Opus changed counts to say "1 character". 22 mutations each caught, both modules run per mutation. `charge_params.go` 210 and `payment_method.go` 161 lines, over budget. |
| 2.3 `ChargeService` | Done (2026-12-19). Brief: `docs/tasks/2.3-charge-service.md`. `c.Charges.Create/Confirm/Cancel/Get/List`; id problems then params problems go in one `ValidationError` and nothing is sent; nil Cancel params send `{}`; errors pass through unwrapped; `LastResponse` is set. `Create` and `Confirm` doc comments carry the cross-call double-charge warning, and `ExampleChargeService_Create` uses `WithIdempotencyKey("order-1042")`. The subagent wrote code before tests; 14 mutations were each caught anyway. Concurrency test passes `-race -count=3`. 110 lines. |
| 2.3b Key on errors | Done (2026-12-19), Keith's choice. Brief: `docs/tasks/2.3b-error-idempotency-key.md`. `Error`, `TransportError` and `DecodeError` gain `IdempotencyKey`, set only in `request` for POSTs, so a caller can retry an unknown-outcome call with `WithIdempotencyKey(err.IdempotencyKey)`. `%+v` adds `= idempotency key: … (pass it to WithIdempotencyKey to retry safely)`; `LogValue` adds `idempotency_key`. Existing goldens unchanged; three new ones. `ExampleTransportError_retry` shows the pattern. 7 of 8 mutations caught; the survivor (set on GETs too) is equivalent, since the key is empty there. |
| 2.4 Live suite | **Run live 2026-12-19** with Keith's OK: 10 pass, InnBucks and O'mari skipped (not enabled on his test project); findings are in SPEC "Live findings". The failure test now notes `failure_code` instead of asserting it, since `Get` leaves it empty and only the webhook carries it; the filter probe gained a baseline. Written Brief: `docs/tasks/2.4-integration-suite.md`. `integration_test.go` (`//go:build integration`, package `payonify`) holds 12 `TestLive*` tests: EcoCash success and failure, OneMoney, confirm later, cancel, idempotent create, InnBucks, O'mari OTP without a number, list paging, a raw unknown-filter probe, strict decode of live bodies, not found. `NOTE:` lines are findings for SPEC. `liveKeys` (untagged, in the normal gate) refuses anything but `pk_test_`/`sk_test_` and never shows a key body; 4 mutations caught. `check.sh` vets and staticchecks with `-tags integration` (proven by a planted type error). `scripts/live.sh` sources `.env` itself and tees to gitignored `live.out`. Opus changed the `HasPreviousPage` assertion into a note and used the code consts. |
| Sections 3 to 7 | Not started |

## Next step

Section 2 (Charges) on `section-2-charges`: 2.1 to 2.3 are done. 2.4 has run live and 0.7 is done. Next: close Section 2 (exit checklist in PLAN "Verification") and start Section 3. Earlier steps, for reference: (1) Keith gets a webhook.site URL (0.6) and sets it on the Payonify **test** project, (2) Keith fills `PAYONIFY_TEST_PK`, `PAYONIFY_TEST_SK` and `PAYONIFY_WEBHOOK_SECRET` in `.env`, (3) with Keith's OK, run `scripts/live.sh`, then fold its `NOTE:` lines and the two open questions into SPEC. Then 0.7 and Section 3. The rest of this paragraph is the earlier plan: 2.4 (integration suite) as listed in PLAN; before any live run, remind Keith about the webhook URL and secret (0.6, 0.7). Before any live call (2.4), remind Keith about the webhook secret (0.6, 0.7).

Settled in the 0.2 grilling:
- MIT licence.
- `.agent/` deleted.
- Opus did 0.2 and 0.3 directly, with no subagent.
- The docs are committed under `docs/`.
- Only `CLAUDE.md`, no `AGENTS.md`.
- Section 0 goes on `main`; each later section gets its own branch.
- The local OpenAPI copy had CRLF line endings. It was replaced with upstream's LF bytes, which are otherwise identical, and `.gitattributes` now forces LF.

## Open items waiting on Keith

- Permission to create the webhook.site URL (0.6).
- **Webhook secret: remind Keith when we reach 0.6.** Payonify issues the `whsec_…` secret, not webhook.site. The order is: we create the webhook.site URL, Keith sets it on his Payonify **test** project in the dashboard, Payonify gives him the secret, and he fills in `PAYONIFY_WEBHOOK_SECRET` in `.env`. Until a webhook URL is set, every API call returns 422 `invalid_webhook` (SPEC.md, cross-cutting rules).

## Secrets

- Keys live in `.env` at the repo root: gitignored, mode `600`, created 2026-12-18 with empty `PAYONIFY_TEST_PK`, `PAYONIFY_TEST_SK` and `PAYONIFY_WEBHOOK_SECRET` lines. Keith fills it in by hand.
- Claude never reads, prints or edits a filled-in `.env`, and never asks for keys in chat. Load it with `set -a && source .env && set +a`.
- The webhook.site token also goes in `.env` at 0.6. Ask Keith to add that line himself, or to close the file first.

## Prompt for a fresh session

> Read docs/HANDOFF.md, then docs/PLAN.md. We're continuing the payonify-go SDK. Start with the "Next step" section: continue Section 2 on branch section-2-charges.
