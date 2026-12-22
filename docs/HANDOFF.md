# Handoff: payonify-go

Last updated: 2026-12-22. **Section 7 (`payonifytest`) is complete and merged into `main`.** With it, every section in PLAN is built. Section 6 (`All()` iterators) is merged into `main` and proven live on charges. Section 5 is merged into `main` but **isn't proven live: B2C isn't enabled on Keith's test project.** The receiver and tunnel are stopped.

Read this file first in every new session. It is the single source of truth for where the work stands. Update it at the end of every task.

## What this project is

A zero-dependency Go SDK for the Payonify payments API (Zimbabwe: EcoCash, OneMoney, InnBucks, O'mari, cards).
- Module `github.com/KeithAGang/payonify-go`, package `payonify`. Pre-release v0.
- Real money moves through it, so every line is tested.
- Keith is the owner. He makes the decisions and the external actions; Claude does the rest.

## Read in this order

1. `docs/HANDOFF.md` (this file): current state and next step.
2. `docs/PLAN.md`: the approved plan. It holds the decisions, the error design, the per-task workflow, the task brief format, and Sections 0 to 7. Sections 1 and 2 are written out in detail.
3. `docs/SPEC.md`: the API spec (endpoints, rules, webhooks, SDK design, **Live findings**, open questions).
4. `api/openapi.yaml`: the OpenAPI 3.1 spec, which wins wherever it disagrees with SPEC.md. It is about 5,400 lines, so read only the parts you need (`components.schemas` runs from line 93 to line 2642; `paths` starts at line 2889). Where it came from is recorded in `api/README.md`.
5. `GLOSSARY.md`: the domain language and the ERD. Use its terms.
6. `CLAUDE.md`: the hard rules, which are loaded automatically.
7. `docs/tasks/*.md`: one brief per finished task. They are the best record of why the code looks the way it does.

## How the SDK works today

This is the walk-through to give Keith at the start of a session, in this order, pointing at the files.

1. **The client** (`client.go`).
   - `payonify.New(pk, sk, opts...)` checks both keys before anything can be sent: empty, whitespace, swapped, malformed, or test and live mixed. Each failure is a `*ConfigError`.
   - The options are `WithBaseURL`, `WithHTTPClient`, `WithMaxRetries`, `WithAttemptTimeout` and `WithUserAgent`.
   - The secret key is a `secret` type that prints `[redacted]` everywhere.
   - `c.Charges` is the first resource service.
2. **A call, end to end** (`charge_service.go` → `send.go` → `transport.go` → `response.go`).
   1. `c.Charges.Create(ctx, params, opts...)` first runs `pathID` and `params.validate()` (`pathid.go`, `charge_params.go`, `payment_method.go`). Any problems come back together in one `*ValidationError`, and **nothing is sent**.
   2. `c.request` → `newCall` encodes the body once and fixes one UUIDv4 `Idempotency-Key` per POST.
   3. `do` sends it through the `Doer`. Only connection errors, attempt timeouts and 429/500/502/503/504 are retried, always with the **same** key and body. The backoff is jittered (1 s, 2 s, 4 s…, capped at 30 s), and `Retry-After` is honoured up to 60 s.
   4. `readResponse` caps the body at 10 MB. It decodes a 2xx into the result (with `LastResponse` and the request ID), and turns anything else into `*Error`, `*TransportError` or `*DecodeError`.
   5. A failed POST's error carries `IdempotencyKey`, so a caller can retry an unknown-outcome charge without paying twice.
3. **Errors** (`error.go`, `errfmt.go`, `codes.go`).
   - There are five types, each with a one-line `Error()`, a rustc-style `%+v` block with `help:` hints, and a `LogValue` for slog.
   - The expected outputs are 23 golden files in `testdata/errors/`.
   - Secrets and customer data never appear in any output, and a no-leak test checks every verb and both slog handlers.
4. **Types** (`types.go`, `charge.go`, `list.go`).
   - Money is `int64` minor units, and `Amount` is `{Value, Currency}`.
   - `Bool` accepts `"true"` or `true`, and `Timestamp` is Unix seconds.
   - Nullable strings decode to `""`; pointers are used only where absence means something.
   - The enums are open sets: unknown values still decode.
   - `ClientSecret` prints `[redacted]`, but JSON-encodes its real value for the frontend.
5. **Payment methods** (`payment_method.go`).
   - The helpers `EcoCash(n)`, `OneMoney(n)`, `InnBucks()`, `InnBucksWithNumber(n)`, `Omari(n)` and `OmariOTP(otp, ref)` normalise numbers through `LocalNumber`. For example, `+263 77 211 1111` becomes `772111111`.
6. **The safety net.**
   - `scripts/check.sh` is the gate.
   - `contract/` checks every hand-written type against `api/openapi.yaml`: names, scalar types and enums.
   - Runnable examples live in `example_test.go`.
7. **Live test mode** (`integration_test.go`, `scripts/live.sh`).
   - 12 `TestLive*` tests behind `//go:build integration`. They refuse anything but `pk_test_`/`sk_test_` keys.
   - First run on 2026-12-19: 10 pass, and InnBucks and O'mari skip because they aren't enabled on Keith's project.
8. **The webhook receiver** (`cmd/webhook-receiver`, `compose.yaml`).
   - Our receiver saves each delivery byte for byte to the gitignored `webhooks/` folder. It verifies nothing.
   - A Cloudflare tunnel (dashboard-managed, on Keith's domain) exposes it. The hostname is deliberately not in the repo; Keith knows it.
9. **The `webhook` package** (`webhook/`, Section 3).
   - `webhook.Verify(body, header, secret, opts...)` checks things in this order:
     1. the secret (`whsec_…`) and the options;
     2. the `Payonify-Signature` header's shape;
     3. the HMAC-SHA256 of `t + "." + rawBody`, keyed with the whole secret (any `v1` may match);
     4. `|now − t| ≤ tolerance`, where `t` is nanoseconds, the default is 5 min, and the range is 1 s to 1 h with no way to switch it off.
   - `webhook.ConstructEvent` verifies, then decodes the envelope into an `*Event`. `ev.Charge()` decodes a `charge.*` event's object, and `ev.RawObject()` returns a copy of the object for everything else.
   - Failures are `*webhook.Error` with a `Kind` and `errors.Is` sentinels (`ErrInvalidConfig`, `ErrMalformedHeader`, `ErrSignatureMismatch`, `ErrOutsideTolerance`, `ErrWrongType`). They come with rustc-style goldens in `webhook/testdata/errors/`. A verified body that doesn't decode is a `*payonify.DecodeError`.
   - All JSON goes through `internal/wire`, the only non-test `encoding/json` importer, as `imports_test.go` enforces. It also scrubs `client_secret` out of snippets.
   - `webhook/example_test.go` shows a correct receiver handler.
   - `scripts/captures.sh` verifies the real captures in `webhooks/`: 15 of 15 passed on 2026-12-21, including 2 refunds.
10. **Refunds and checkout** (Section 4: `refund*.go`, `checkout*.go`).
   - `c.Refunds.Create/Get/List` follow the charge pattern. A refund's amount includes the customer's fee, and a repeat create is refused with `charge_already_refunded`.
   - `c.Checkout.Sessions.Create/Get/List/Expire`:
     - Create validates every line-item rule and checks shipping like a charge's.
     - `ExpandLineItems` becomes `expand: ["line_items"]`.
     - Get retries a 404 only for sessions this Client created in the last 10 s (`recentSessions` in `checkout_service.go`).
   - The list filters for charges, refunds and sessions share `dateCurrencyProblems` in `charge_params.go`.
11. **Payouts, transfers and reversals** (Section 5: `destination.go`, `payout*.go`, `transfer*.go`, `reversal*.go`).
   - `EcoCashDestination(n)` builds the shared `Destination`.
   - `c.Payouts` and `c.Transfers` have `ValidateRecipient`, `Create`, `Get` and `List`, and `Transfers` also has `Balance`. Transfers' validate sends `mobile_money` at the top level.
   - `c.Reversals.Create` takes exactly one of payout and transfer.
   - The webhook accessors are `ev.Payout()`, `ev.Transfer()` and `ev.Reversal()`.
   - **None of it is proven live yet (B2C off).**
12. **`All()` iterators** (Section 6: `walkAll` in `list.go`, `PagingError` in `error.go`).
   - Each of the six services with a `List` has `All(ctx, params, opts...) iter.Seq2[*T, error]`.
   - It walks forward, newest first, at 100 per page unless `First` is set, and refuses `Last` and `Before`.
   - It snapshots the query at the call, so each `range` starts again from page 1.
   - Any error is yielded once, and then the walk stops.
   - It stops with `*PagingError` (`errors.Is(err, ErrBrokenCursor)`) when a page says there is a next page but has no cursor, or sends back the cursor it was given. It never prints a cursor.
13. **`payonifytest`** (Section 7), for merchants' own tests.
   - `NewServer(t)` is a scripted fake: `srv.On(method, path)` then `Reply`, `ReplyError` or `ReplyFunc`. Each reply answers one request, in order.
   - An unscripted request (a 501 with code `payonifytest_unscripted`) or a reply never used fails the test.
   - `srv.Client(opts...)` uses fake test keys and no retries; the caller's opts override. `srv.Requests()` returns copies of everything received.
   - `SignWebhook`, `NewWebhookRequest` and `EventBody` make signed deliveries for a merchant's handler.
   - The test numbers are consts, each marked `Seen live 2026-12-19.` or `Documented only.`

## How to run things

| What | Command | Notes |
| --- | --- | --- |
| The gate | `scripts/check.sh` | Go 1.26.12 via `GOTOOLCHAIN`. It needs the network (module proxy, `vuln.go.dev`). It must exit 0 before every commit. |
| Fuzzers | `GOTOOLCHAIN=go1.26.12 go test -run '^$' -fuzz '^FuzzLocalNumber$' -fuzztime 30s .` | Also `FuzzBoolUnmarshal` and `FuzzTimestampUnmarshal` in root, and `FuzzParseHeader` in `./webhook/`. |
| Capture check | `scripts/captures.sh` | Local only: verifies `webhooks/*.body` with `PAYONIFY_WEBHOOK_SECRET` from `.env`. It makes no Payonify calls and prints only capture numbers and counts. |
| Webhook stack up | `mkdir -p -m 700 webhooks && docker compose up -d --build` | **This opens a public endpoint: ask Keith first.** Compose reads only `RECEIVER_PATH_TOKEN` and `CLOUDFLARE_TUNNEL_TOKEN` from `.env`. |
| Watch deliveries | `docker compose logs -f receiver` | One line per saved delivery. Files go in `webhooks/`. |
| Webhook stack down | `docker compose down` | Saved deliveries stay in `webhooks/`. |
| Live suite | `scripts/live.sh` | **Real test-mode calls with Keith's keys: ask Keith first.** It needs the stack up, since Payonify refuses calls without a webhook URL. The output goes to the gitignored `live.out`. |

## Next step

1. **Keith asks team@payonify.com to enable B2C** on the test project, and whether it is standard or Relay. Then re-run `scripts/live.sh` with his OK: the 10 Section 5 tests and the three B2C rows of `TestLiveAllOtherServices` stop skipping.
2. **Every PLAN section is built and merged, and the README is written** (2026-12-22: usage, limitations, "Help wanted"). Keith's plan is to find Go developers in Zimbabwe to try the SDK and review it.
3. **The repo is public at `github.com/KeithAGang/payonify-go`** (Keith's call, 2026-12-22). Only `main` is pushed. His own email stays on the commits. The module path changed from `keithgang` to `KeithAGang` before the first push, because `keithgang` is a different GitHub account. Imports must match the capitals.
4. **Then, before a v0.1.0 tag:** CI on Go 1.26 and 1.27, the weekly CVE routine, and the small gaps listed in the README's "Limitations". When a limitation is closed or proven live, update the README and `doc.go` too.

## Open items waiting on Keith (or on Payonify)

- **Not yet exercised live**, all covered by synthetic tests only:
  - `ev.CheckoutSession()`, because no checkout was ever paid;
  - refund card details;
  - the read-after-create retry, since the window was 0 ms.

  Also, when `Get` gives up after 4 GETs, the returned 404 says `Attempts: 1`, so its `%+v` understates what happened.
- **B2C is off on the test project:** Keith asks team@payonify.com to enable it (and to say whether the project is standard or Relay), then re-runs the live suite for Section 5.
- **Refund metadata limit:** `RefundCreateRequest.metadata` has no `maxProperties` in the YAML, but `RefundCreateParams` applies the 5-key rule (found 2026-12-21, while checking payouts). It is stricter than the spec; decide later whether to drop it.
- **Changed outside Section 4:** a coded `*Error` with an empty message no longer ends its one-line `Error()` with `: ` (`0be944a`).
- **`"message":{}` on a 422:** ask team@payonify.com why (SPEC open questions). The SDK tolerates it.
- **Known gaps from Section 3**, small and not blocking:
  - The root `DecodeError` hint and its one-line message say "response" and "request id", which reads oddly for a webhook body. Fixing it means a `DecodeError` field or a hint per op.
  - `Timestamp` and `Bool` report their own decode errors, so such a `DecodeError` has no Field, Want or Got; only the cause and the snippet. This is true in root too.
- **InnBucks and O'mari** aren't enabled on Keith's test project (422 `invalid_payment_method`). There is no self-serve switch, so Keith asks team@payonify.com. Once they are enabled, re-run `scripts/live.sh`: `TestLiveInnBucks` and `TestLiveOmari` then answer SPEC's O'mari open question.
- **`failure_code` on `Get`:** it stays empty for a failed charge, while the webhook carries it. This is a question for Payonify (SPEC open questions).
- **Optional:** Keith can fix the WSL clock drift with `sudo hwclock -s`.
- **Weekly CVE routine:** offer to add the repo to it, now that it is on GitHub.

## How we work

The full loop is in `docs/PLAN.md`, under "How every task runs". In short:

- The main session (Opus) orchestrates. It grills each task with Keith (`mattpocock-skills:grilling`), writes a brief in `docs/tasks/NN-name.md`, and hands it to a fresh Sonnet subagent (Agent tool, `subagent_type: general-purpose`, `model: sonnet`).
- The subagent writes failing tests first, then the code. It never commits.
- Opus verifies the result itself:
  - it runs `scripts/check.sh`;
  - it reads every new golden file;
  - it runs **mutation checks** in a throwaway copy: `git ls-files -co --exclude-standard | grep -v '^\.env' | tar -cf - -T - | tar -xf - -C <tmp>`, plant one fault, run the tests of **both** modules, and expect a failure. Use `go test -timeout 60s`, so a mutation that hangs counts as caught quickly.
- **Since 1.2b, Keith doesn't review diffs, approve test lists or explain back: exhaustive tests are the gate.** Ask him only real decisions and external actions.
- Then commit, with no Claude attribution, and update this file.
- Keep tasks small: one test-first cycle and about 150 lines of production code. Going over is fine when it's mostly types or doc comments; say so.
- Call the advisor before writing each brief. It caught real money and secret risks in Section 2.

## Decisions already made (do not re-open)

| Topic | Decision |
| --- | --- |
| Module path | `github.com/KeithAGang/payonify-go` (Keith, 2026-12-22; it was `keithgang`, which isn't his GitHub login) |
| Go floor | `go 1.26` until about May 2027. Use `encoding/json` v1 for now, kept behind `json.go` so the later move to json/v2 stays small. |
| Runtime dependencies | None |
| Test dependencies | Root module: standard library only. The nested module `contract/` holds the OpenAPI contract tests. Its only third-party dependency is `go.yaml.in/yaml/v3 v3.0.6`, and it requires the root module through a `replace`. |
| HTTP | Accept a `Doer` interface. The 30 s timeout applies per attempt, through a context. |
| Errors | rustc-level clarity, with five error types: `ConfigError`, `ValidationError`, `Error`, `TransportError`, `DecodeError`. See "Error design" in `docs/PLAN.md`. Failed POSTs carry `IdempotencyKey` (Keith, 2.3b). |
| Nullable fields | Plain values (`""`) unless absence means something (`*Timestamp`, nested objects). This replaces SPEC's earlier "pointers everywhere". |
| Enums | Open sets with consts. The exception is list filters, which are **closed**, because the API answers an unknown filter value with 200 and an empty list. |
| JSON | Only `internal/wire/wire.go` imports `encoding/json` (non-test files). Root and `webhook` go through it (Keith, 2026-12-20). |
| Webhook verification | `*webhook.Error` with a `Kind`; tolerance 1 s to 1 h, default 5 min, symmetric, never off; any `v1` may match; signature checked before tolerance; no `http.Handler` helper, an example instead (Keith, 2026-12-20). |
| Checkout read-after-create | `Checkout.Sessions.Get` retries a 404 only for sessions this Client created in the last 10 s (waits of 250 ms, 500 ms and 1 s). The live probe at the Section 4 exit saw no 404 window; the retry stays as a safety net (Keith, 2026-12-21). |
| Checkout shipping | Checked exactly like a charge's shipping, because Payonify checks nothing (Keith, 2026-12-21). |
| Webhook receiver | Our own receiver (`cmd/webhook-receiver`) behind a dashboard-managed Cloudflare tunnel on Keith's domain, run with `docker compose` (2026-12-19; replaces webhook.site). The domain stays out of the repo. |
| Attribution | None on commits or PRs. `.claude/settings.local.json` enforces it. |
| The gate | `scripts/check.sh`, on Go 1.26.12 through `GOTOOLCHAIN`. Steps: version check, gofmt (the 1.26 copy), vet and staticcheck (the root with `-tags integration`), `go test -race -shuffle=on` plus a coverage total (no threshold), `go mod tidy -diff`, govulncheck, for `.` and `contract`. It stops at the first failure, never reads `.env`, and has no skip paths: offline means it fails. |
| Lint tools | staticcheck `v0.8.2` and govulncheck `v1.11.0`, run with `go run pkg@version`. No golangci-lint, no govm. Before bumping a version, check OSV. |
| Images | `golang:1.26.12`, `gcr.io/distroless/static-debian12:nonroot`, `cloudflare/cloudflared:2026.12.2`. OSV was clean on 2026-12-19: cloudflared's only advisories are installer bugs fixed by 2023. |

## Environment facts

- The local toolchain is Go 1.27.3 in `/usr/local/go`. `check.sh` switches to Go 1.26.12, which is cached in the module cache. A bare `go test` in the shell still runs 1.27.3. `encoding/json/v2` and the standard `uuid` package exist only from Go 1.27, and under 1.26.12 they fail to compile.
- `GOPATH=~/go_workspace` is set through `go env -w` (`~/.config/go/env`). Keith's own tools are listed with versions in `~/go_workspace/tools-2026-12-18.txt`.
- From Go 1.26 we can use `errors.AsType` and `new(expr)`. From 1.25 we can use `testing/synctest`, but **never with `httptest`**: real network goroutines keep its fake clock from advancing.
- Docker 29.10.2 and cloudflared 2026.12.2 are installed. Keith's uid and gid are 1000. If `webhooks/` doesn't exist, Docker creates it as root, so create it first; compose refuses otherwise (`create_host_path: false`).
- The editor's LSP diagnostics are often stale (for example "c.Charges undefined"). Trust `check.sh`.

## Secrets

- `.env` at the repo root is gitignored and mode `600`. Keith fills it in by hand. It holds `PAYONIFY_TEST_PK`, `PAYONIFY_TEST_SK`, `PAYONIFY_WEBHOOK_SECRET`, `CLOUDFLARE_TUNNEL_TOKEN` and `RECEIVER_PATH_TOKEN`.
- Claude never reads, prints or edits `.env`, and never asks for keys in chat.
  - Scripts and subshells may load it to *use* a value without printing it: `(set -a && . ./.env && set +a && …)`.
  - Opening it in Keith's editor, when he asks, is fine.
- Live tests use only test keys; `liveKeys` refuses anything else.
- `webhooks/` holds real test-mode deliveries. It is gitignored; keep it that way.

## Status

| Task | State |
| --- | --- |
| 0.1 Attribution off, memory saved | Done (2026-12-18). `.claude/settings.local.json` is local and gitignored. |
| 0.2 Layout | Done (2026-12-18), commit `a9c31a3`. Keith reviewed the walkthrough and chose to skip the explain-back for this scaffolding. |
| 0.3 `go.mod` and `doc.go` | Done (2026-12-18), commit `8efe244`. Vet and build pass. |
| 0.4 `scripts/check.sh` | Done (2026-12-18), commit `7602eef`. Brief: `docs/tasks/0.4-check-sh.md`. All 12 planted-fault cases behaved as listed. Case 9 (offline) used a variant: the module proxy was served from the local cache and only `vuln.go.dev` was blocked, because blocking all HTTPS fails earlier, at staticcheck. |
| 0.5 Contract harness in `contract/` | Done (2026-12-19). Brief: `docs/tasks/0.5-contract-harness.md`. `checkSchema(t, spec, "Name", T{})` compares names only (both directions, exact case, every field tagged), plus a no-floats rule. The spec's sha256 is pinned to `api/README.md`. `check.sh` runs vet, staticcheck, test, tidy and govulncheck for `.` and `contract`. `schema.go` is 188 production lines, over the 150 budget, and Keith accepted that. **Known snag:** `Transfer.metadata` is a bare `type: object` (no properties, no additionalProperties), so the harness reports it as an unsupported shape. Decide in Section 5, probably by treating it as a free-form map. Type checking (int64, nullability, `omitempty`) is a later task, once the Section 1 types exist. |
| 0.6 Webhook receiver | Done (2026-12-19). Brief: `docs/tasks/0.6-webhook-receiver.md`. `cmd/webhook-receiver` saves each `POST /hook/<RECEIVER_PATH_TOKEN>` as an exact `.body` plus a `.headers` file (atomic, 0600) in `webhooks/`; everything else gets an empty 404, unlogged; over 1 MB gets 413; a failed save gets 500 so Payonify retries. Logs never carry the body, header values or the token. `compose.yaml` runs it with `cloudflare/cloudflared:2026.12.2` (OSV: only installer advisories fixed by 2023); only the two needed variables enter the containers. 12 mutations caught. Keith created the dashboard tunnel and filled `.env`. Ran 2026-12-19 (Keith's OK): the tunnel registered 4 connections (jnb01/jnb06). The first local POST got 500 because Docker had created `webhooks/` as root; fixed by creating it first (`mkdir -p -m 700 webhooks`) and `create_host_path: false` in compose. A local POST then saved a byte-identical body. The public route is verified end to end (wrong paths 404, the real path 200 with a byte-identical body; the route's service must be `http://receiver:8787`, not `localhost`). Cloudflare adds `Cf-*`, `Cdn-Loop` and `X-Forwarded-*` headers; `Payonify-Signature` passes through untouched. Keith set the webhook URL and secret; stopped with `docker compose down` at the end of the day. |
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
| 2.4 Live suite | **Run live 2026-12-19** with Keith's OK: 10 pass, InnBucks and O'mari skipped (not enabled on his test project); findings are in SPEC "Live findings". The failure test now notes `failure_code` instead of asserting it, since `Get` leaves it empty and only the webhook carries it; the filter probe gained a baseline. Brief: `docs/tasks/2.4-integration-suite.md`. `integration_test.go` (`//go:build integration`, package `payonify`) holds 12 `TestLive*` tests: EcoCash success and failure, OneMoney, confirm later, cancel, idempotent create, InnBucks, O'mari OTP without a number, list paging, a raw unknown-filter probe, strict decode of live bodies, not found. `NOTE:` lines are findings for SPEC. `liveKeys` (untagged, in the normal gate) refuses anything but `pk_test_`/`sk_test_` and never shows a key body; 4 mutations caught. `check.sh` vets and staticchecks with `-tags integration` (proven by a planted type error). `scripts/live.sh` sources `.env` itself and tees to gitignored `live.out`. Opus changed the `HasPreviousPage` assertion into a note and used the code consts. |
| Section 2 exit | Done (2026-12-19): `check.sh` passes (root 99.6%), all three fuzzers (`LocalNumber`, `Bool`, `Timestamp`) ran 30 s clean, the contract covers every schema Section 2 touched, every new error path has a golden, and SPEC's open questions are updated. Keith's explain-back is waived since 1.2b. |
| Section 2 | **Complete** and merged into `main` (fast-forward to `3bf9889`, 2026-12-20, Keith's OK). |
| Section 3 grilling | Done (2026-12-20). Keith chose: `internal/wire` for JSON, `*webhook.Error` with a `Kind`, an example in place of an `http.Handler` helper, refusing a zero tolerance, and an integration test over the captures. The rest are Opus's defaults. All are in PLAN, "Section 3". |
| 3.0 `internal/wire` | Done (2026-12-20), `35996a0`. Brief: `docs/tasks/3.0-internal-wire.md`. `json.go`'s helpers and `snippet` moved to `internal/wire`; root keeps one-line wrappers. `imports_test.go` fails if any other non-test file imports `encoding/json` (or `encoding/json/...`). 7 of 7 mutations caught. 55 production lines, 46 of them moved. |
| 3.1 `Verify` | Done (2026-12-20), `fec1adb`. Brief: `docs/tasks/3.1-webhook-verify.md`. The secret, tolerance, header parser, HMAC and symmetric tolerance checks; `*Error` with `Kind`, `Is` and a one-line `Error()`. The subagent wrote tests first (red with stubs). It found a bug in the brief: `"0"+t` is 20 digits; the test now uses `"0"+t[1:]`. 14 of 14 mutations caught. `FuzzParseHeader` ran 30 s clean. About 150 production lines. |
| 3.2 Formatting | Done (2026-12-20), `41745f3`. Brief: `docs/tasks/3.2-webhook-error-format.md`. `%+v` block with a fixed help line per `Kind`, `LogValue`, 7 goldens built through `Verify`, and a no-leak test (secret, `v1` hex, body, header; every verb and both slog handlers). 8 of 8 mutations caught, 3 of them planted leaks. One plant (`*e` in `%#v`) was equivalent; re-planted as `e`, it was caught (stack overflow). 80 lines. |
| 3.3 Events | Done (2026-12-20), `03954ca`. Brief: `docs/tasks/3.3-webhook-events.md`. `Event`, 13 `EventType` consts, `ConstructEvent` (verify, then decode; required `id` starting `evt_`, `type`, and `data.object` as an object), `Charge()` (`KindWrongType` for other types), `RawObject()` (a copy). Six synthetic fixtures. Opus changes: `[]` no longer shows the unexported `webhook.envelope` in Want. Opus added `TestEventDoesNotAliasBody` after the no-copy `UnmarshalJSON` mutation survived. 12 of 12 caught after that. 120 lines. |
| 3.4 Exit | Done (2026-12-20), `f1a45a6`. Brief: `docs/tasks/3.4-webhook-exit.md`. `TestCaptures` (`-tags integration`) via `scripts/captures.sh`: **6 of 6 real deliveries verify and decode** (4 `charge.succeeded`, 2 `charge.failed`), and the tampered, unprefixed, wrong-secret and real-clock variants are each refused. Two planted faults (key without prefix, `t` read as seconds) make it fail on the real data. Examples: `ExampleVerify` and `ExampleConstructEvent`. Opus fixed the handler to record the event id only **after** the work succeeds; the brief's `LoadOrStore` first would have lost an event whose processing failed. The example now sends an unprocessable event twice (500, 500), and reverting to `LoadOrStore` fails it. After the advisor review, the capture test checks the tolerance with a fixed clock (±(5 min + 1 s)) instead of the real clock, so a fresh capture can't make it fail. The 413 path of the example handler is never driven (known). All four fuzzers ran 30 s clean. `check.sh`: root 99.6%, `webhook` and `internal/wire` 100%, total 98.5%. |
| Section 3 | **Complete** and merged into `main` (fast-forward to `d990725`, 2026-12-20, Keith's OK). |
| Section 4 grilling | Done (2026-12-21). Keith chose: retry a fresh 404 only for session IDs this Client created in the last 10 s; probe the window live at the exit; check checkout shipping like a charge's. The rest are in PLAN, "Section 4". |
| 4.1 Refunds | Done, `51a48c2`. Types, params and service; the shared list date/currency helper (charge lists now report status before dates). Opus added 3 tests (the List error path, the cross-year date order, id escaping) after the coverage drop and a surviving mutation. 16 of 16 caught. |
| 4.2 Checkout types | Done, `a860c58`. `CheckoutSession`, `LineItem` and five open-set enums pinned by the contract. Nothing in the YAML surprised the subagent. |
| 4.3 Checkout params | Done, `ec80144`. Create and list params; `MarshalJSON` adds `expand` and the default `mode`. An explicit contract exception for `expand`. 13 of 13 caught. **The server's array index style is unverified**; the live probe answers it. |
| 4.4 Checkout service | Done, `ef3b80d`. `c.Checkout.Sessions` with the read-after-create retry (250 ms, 500 ms, 1 s; IDs remembered for 10 s, capped at 1,000). 13 planted; retrying non-404 errors survived, so Opus added a test, and it is now caught. Root coverage is 99.8%. |
| 4.5 Webhook accessors | Done, `07a7809`. `ev.Refund()` and `ev.CheckoutSession()` on a shared `decodeObject`. `webhook` coverage is 100%. |
| 4.6 Live suite | **Run live 2026-12-21** with Keith's OK: 21 pass; InnBucks and O'mari skipped. Findings are in SPEC, "Live findings, Section 4": the refund fee (100 gives 102), refunds settling in about 2.3 s, **no** read-after-create 404 in 3 probes (the retry stays as a safety net), array params reported unindexed (`line_items`), and `failure_code` now set on `Get`. **Bug found and fixed (`0be944a`):** a 422 with `"message":{}` lost its code, so `IsCode` and `IsInvalidParam` failed; `message` now decodes leniently, and 4 mutations were caught. 15 of 15 real captures verify, including 2 real `refund.succeeded` events, which decode strictly. |
| Section 4 exit | Done (2026-12-21). `check.sh` passes: root 99.8%, `webhook` and `internal/wire` 100%, 98.8% in total. All four fuzzers ran 30 s clean. SPEC and GLOSSARY are updated (a checkout session creates its charge up front). |
| Section 4 | **Complete** and merged into `main` (fast-forward to `48c267a`, 2026-12-21, Keith's OK). |
| Section 5 grilling | Done (2026-12-21). Keith chose: warn on money going out, like charges (no key required); the live run probes the project kind. The rest are in PLAN, "Section 5". |
| 5.0 Contract harness | Done, `b28aa11`. A bare object is free-form and must be a Go map (this resolves the 0.5 `Transfer.metadata` snag); `PathSchema` and `checkInlineSchema` reach schemas defined inline under paths. |
| 5.1 Payouts | Done, `cd10672`. `Destination` and `EcoCashDestination`, `Payout`, `RecipientCheck`, and the service. 12 of 12 caught. **Brief correction:** payout metadata does have `maxProperties: 5`. |
| 5.2 Transfers and balance | Done, `095d4d5`. Top-level `mobile_money` on validate, `Balance`, and `Get("balance")` refused. 9 of 9 caught. |
| 5.3 Reversals | Done, `979301d`. Exactly one of payout and transfer, each prefix checked; `already_reversed` is named. 8 of 8 caught. |
| 5.4 Webhook accessors | Done, `445fc0a`. `ev.Payout()`, `ev.Transfer()` and `ev.Reversal()`; the capture test checks their statuses. 4 of 4 caught. |
| 5.5 Live suite | **Run 2026-12-21** with Keith's OK: 30 tests passed and 2 skipped (InnBucks, O'mari), then the Section 5 tests were fixed to skip on the B2C gate. **B2C is off:** every payout, transfer and reversal call, even `GET /transfers/balance` and `GET /reversals/{id}`, gets 403 `payment_type_not_allowed`. My probe brief had made that fatal; now it skips. **Finding:** a repeat refund with a fresh key got a 2xx once and `charge_already_refunded` twice. A read-only list showed one refund per charge, so no double refund. The `Refunds.Create` doc no longer promises a 422. 26 of 26 captures verify. |
| Section 5 exit | Done (2026-12-21). `check.sh` passes: root 99.8%, 99.0% in total. All four fuzzers ran 30 s clean. SPEC is updated. **Not proven live:** every Section 5 call (B2C off). |
| Section 5 | **Complete in code** and merged into `main` (fast-forward to `8e64943`, 2026-12-21, Keith's OK). Not proven live (B2C off). |
| Section 6 grilling | Done (2026-12-21). Keith chose: a typed `*PagingError`; forward only; also stop on a repeated cursor; 100 per page by default. The rest are in PLAN, "Section 6". |
| 6.1 `All()` iterators | Done (2026-12-21, `19d0745`). Brief: `docs/tasks/6.1-all-iterators.md`. 21 of 21 planted faults caught. The advisor fixed three gaps in the brief before it went out: the cancel test's contradiction, cloning the query for each range, and exact query checks. |
| 6.2 Live `All()` | **Run 2026-12-21** with Keith's OK, read-only, filtered to up to yesterday. `All()` matched `List` on 6 charges. The last page, reached through two cursors, is a clean end (`has_next_page: false`, non-null `end_cursor`), so the SPEC question is answered. Refunds and sessions had no items up to yesterday; the B2C rows skip. |
| Section 6 | **Complete** and merged into `main` (fast-forward to `ad3799b`, 2026-12-21, Keith's OK). |
| Section 7 grilling | Done (2026-12-21). Keith chose: a scripted fake, not a simulator; the webhook signer plus a signed request; no retries on `srv.Client()`; every documented test number, marked. The rest are in PLAN, "Section 7". |
| 7.1 `payonifytest` | Done (2026-12-21). Brief: `docs/tasks/7.1-payonifytest.md`. Coverage 100%; 23 of 23 planted faults caught. Before it went out, the advisor found three gaps: examples can't take a TB, markers that overlapped, and the fake TB's `Helper`. A probe confirmed that all six response types survive encode then decode, so no root change was needed. |
| Section 7 exit | Done (2026-12-21). `check.sh` passes, and all four fuzzers ran 30 s clean. GLOSSARY has "Test number", and the README status is updated. There is no live part: `payonifytest` makes no Payonify calls. |
| Section 7 | **Complete** and merged into `main` (fast-forward to `144804f`, 2026-12-21, Keith's OK). |

Settled in the 0.2 grilling:
- MIT licence.
- `.agent/` deleted.
- Only `CLAUDE.md`, no `AGENTS.md`.
- Section 0 goes on `main`; each later section gets its own branch.
- `.gitattributes` forces LF (the OpenAPI copy once had CRLF).

## Prompt for a fresh session

> We're continuing the payonify-go SDK (Go, repo at ~/OSC/payonify-go-sdk). Read docs/HANDOFF.md first, then docs/PLAN.md, and skim docs/SPEC.md and GLOSSARY.md. Before any new work, walk me through how the SDK runs today, following HANDOFF's "How the SDK works today" and pointing at the real files. Keep it short and stop for my questions. Then take "Next step": ask me what comes before a v0.1.0 tag. Be explicit about successes and failures. Don't start the docker stack or run the live suite without asking me.
