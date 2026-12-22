# payonify-go: build plan

## Context

Keith wants a Go SDK for the Payonify payments API: 24 endpoints and 13 signed webhook events, specified in `docs/SPEC.md` and `api/openapi.yaml`. Real money moves through it, so no hope-coding.

We go one section at a time. Each section breaks into small tasks. Every task is tested heavily, follows December 2026 Go practice, and is understood by Keith before we move on. When this plan was written (17 Dec 2026), the repo held only an untracked `.agent/` folder and no commits. Task 0.2 moved its contents into the current layout.

**Decisions made (17 Dec 2026)**

| Topic | Decision |
| --- | --- |
| Module | `github.com/KeithAGang/payonify-go`, package `payonify` |
| Go floor | `go 1.26` until about May 2027. `encoding/json` v1 for now; move to json/v2 when the floor goes to 1.27. All encoding and decoding goes through one file (`internal/wire` or `json.go`) so that move stays small. |
| Runtime deps | None (the root `go.mod` has no `require` lines) |
| Test deps | Root module: stdlib only (`testing`, `httptest`, `testing/synctest`, fuzzing, `errors.AsType`). The YAML contract test lives in a nested module `contract/` (own `go.mod`, with a `replace ../`) that may use a YAML parser and `go-cmp`. |
| HTTP | Accept a small `Doer` interface (`Do(*http.Request) (*http.Response, error)`). `*http.Client` already satisfies it. The 30 s timeout applies per attempt, through `context.WithTimeout`, not `http.Client.Timeout`. |
| Webhook receiver | webhook.site now. Keith watches it in the browser and Claude reads it with `curl` via its JSON API. Section 3 adds our own receiver behind a cloudflared tunnel. |
| Attribution | No `Co-Authored-By: Claude` on commits and no "Generated with Claude Code" on PRs |
| Errors | As clear as rustc diagnostics. Each failure category has its own type, so callers branch on types, never on strings. See "Error design" below. |

## Error design (applies to every section)

**What every error tells you.** Every error the SDK returns answers six questions:

| Question | Example |
| --- | --- |
| Which call failed | `Charges.Create` |
| What went wrong | the API code, or the rule that failed |
| Where | a param dot path matching the server's `param`, e.g. `shipping.address.country` |
| Expected vs got | `expected 1..100, got 250` |
| What to do about it | a hint |
| How to trace it | `doc_url`, `x-request-id`, HTTP status, which attempt out of how many |

**Error types.** Each failure category has its own type, the way a Rust enum has variants:

| Type | When | Notes |
| --- | --- | --- |
| `*ConfigError` | `New` / options are wrong (missing key, bad prefix, test/live mismatch, bad base URL) | Shows only the key's prefix (`sk_live_…`), never the key |
| `*ValidationError` | client-side check failed, request **never sent** | `Op` plus `Problems []Problem`, each `{Param, Rule, Got, Hint}`. Every failure comes back in one value, like rustc listing every error at once (settled 2026-12-19, replacing the earlier `Unwrap() []error` idea) |
| `*Error` | API returned non-2xx | `Op, Method, Path, HTTPStatus, Type, Code, Message, Param, DocURL, RequestID, Attempts`, plus a `Hint` looked up from the code |
| `*TransportError` | network failure or timeout after all retries | Says how many attempts ran. Tells apart three cases: the 30 s per-attempt timeout, the caller's ctx being cancelled, and a connection error. Wraps the cause, so `errors.Is(err, context.DeadlineExceeded)` works |
| `*DecodeError` | 2xx response, but the body doesn't match our struct (shape drift) | Field path, expected type, a truncated snippet of the body, and the request ID |
| `*PagingError` | an `All` walk met a page whose cursor can't be followed (section 6) | `Op, Page, Items, Reason, RequestID`; never a cursor; `errors.Is(err, ErrBrokenCursor)` |
| Sentinels | `ErrBrokenCursor` (section 6) and `webhook.ErrInvalidConfig` / `ErrMalformedHeader` / `ErrSignatureMismatch` / `ErrOutsideTolerance` / `ErrWrongType` (section 3), matched by `*webhook.Error`'s `Is` | `errors.Is` matches through `%w` wrapping |

**Two levels of detail.**
- `Error()` is one line, following Go conventions (lowercase, no trailing period):
  ```
  payonify: Charges.Create: 422 parameter_invalid at amount: must be at least 1
  ```
- `%+v` (a custom `fmt.Formatter`) prints the full rustc-style block:
  ```
  payonify: Charges.Create failed: invalid_request_error (422 parameter_invalid)
    --> param: amount
     = expected: integer ≥ 1 (minor units)
     = got: 0
     = help: amounts are minor units; 100 means $1.00
     = docs: https://docs.payonify.com/errors
     = request id: req_abc123 (attempt 1 of 3)
  ```
- `LogValue()` (`slog.LogValuer`) gives the same fields as structured attributes, with secrets redacted.

**Hint table.** `hints.go` maps each known error code to an actionable hint. Examples:
- `invalid_webhook`: "the project has no webhook endpoint, and Payonify refuses every request until one is set in the dashboard"
- `ip_not_allowed`: "this server's IP isn't on the project's allowlist"
- `relay_payout_not_allowed`: "Relay projects pay out with Transfers, not Payouts"

Unknown codes still decode; they just come without a hint.

**How we test errors.**
- **Golden files.** Every error message is a golden file (`testdata/errors/*.golden`, refreshed with `-update`), so the wording is reviewed in diffs like code.
- **Code coverage check.** A contract test checks that every error code in the YAML and SPEC has a const and either a hint or an explicit "no hint".
- **No-leak check.** A test runs every error path with a known secret key and webhook secret, and fails if either appears in `Error()`, `%+v` or `LogValue()`.
- **Type checks.** Every error type is checked with `errors.AsType` and `errors.Is` through `%w` wrapping.

## How every task runs (the working agreement)

**Who does what.** The main session (Opus) orchestrates: it grills, writes the brief, reviews, and talks to Keith. A Sonnet subagent writes the tests and the code. Use the Agent tool with `subagent_type: general-purpose` and `model: sonnet`, one fresh agent per task. The pstack `poteto-agent` needs the `poteto-mode` skill, which isn't installed, so don't use it.

1. **Grill**: Opus and Keith stress-test the task with the `mattpocock-skills:grilling` skill. The task doesn't start until the open questions are answered.
2. **Explain**: what the task does and why, in plain English, in under 10 lines.
3. **Brief**: Opus writes `docs/tasks/NN-name.md` (see "Task brief format" below). Keith approves the test list in it *before* any code.
4. **Red**: the Sonnet subagent writes the tests and runs them, showing they fail for the right reason. It follows `mattpocock-skills:tdd`.
5. **Green**: the subagent writes the smallest code that passes. Aim for about 150 lines of production code per task or fewer.
6. **Review**: Opus reviews the diff against the brief, using `mattpocock-skills:code-review`, and runs `scripts/check.sh` itself rather than trusting the subagent's report.
7. **Scrutinise**: walk the diff with Keith. For each test, ask "which line breaks if I delete it?"
**Since 2026-12-19, at 1.2b, Keith no longer reviews diffs, approves test lists or explains back.** Opus still grills each task where a real decision is open, writes the brief, and verifies the result itself: it runs `check.sh`, mutates key lines so the right tests fail, and reads every golden file. Exhaustive tests are the gate. Steps 3, 7 and 8 below are therefore Opus's job alone.

8. **Explain-back**: Keith says what it does in his own words. If he can't, we stop and fix the code or the explanation. This is for SDK code, so Keith can show he understands the design being built. Tooling and scaffolding tasks (Section 0) skip it: Opus walks him through them, and Keith decides when to commit.
9. **Commit**: one commit per task, conventional message, no Claude trailer.
10. **Handoff**: update `docs/HANDOFF.md`. Keith clears context often, so this file must be enough on its own for a fresh session to carry on.

**Task brief format** (`docs/tasks/NN-name.md`). The subagent sees only this brief and the files it names, not the chat, so the brief must stand alone:
- **Goal**: one paragraph.
- **Files**: which files to create or change, and which existing files to read first.
- **Decisions already made**: answers from the grilling. The subagent doesn't revisit them.
- **Test list**: the approved test names and cases.
- **Done when**: the exact commands that must pass.
- **Out of scope**: what the subagent must not touch.
- **Report back**: the files changed, the test output, and anything left unclear. The subagent never commits.

Nothing gets built that no section asks for. Open behaviour questions go into SPEC.md's Open questions list; we don't guess.

## Section 0: Bootstrap and guardrails (first)

- **0.1 Attribution.** DONE 2026-12-18.
  - Save a feedback memory: no Co-Authored-By and no PR footer, because Keith asked.
  - Set Claude Code `attribution` (commit and PR) to empty with the `update-config` skill, scoped to this project.
- **0.2 Layout.**
  - Move `.agent/api/openapi.yaml` to `api/openapi.yaml`.
  - Move `.agent/SPEC.md` to `docs/SPEC.md`.
  - Move `.agent/CLAUDE.md` to `./CLAUDE.md` and update it: Go 1.26, module path, the nested contract module, the json/v2 migration note, the no-attribution rule.
  - Add `.gitignore` (`.env`, `coverage.out`, `*.test`) and `doc.go` (package comment).
  - Ask Keith which licence he wants.
- **0.3 Module.** `go mod init github.com/KeithAGang/payonify-go`, then set `go 1.26`. `go vet`'s `stdversion` check catches any 1.27-only API, which matters because the local toolchain is 1.27.3.
- **0.4 `scripts/check.sh`.** Runs, in order:
  - `gofmt -l`
  - `go vet ./...`
  - `go test -race -shuffle=on -count=1 -coverprofile=coverage.out ./...`
  - the same in `contract/`
  - `go mod tidy -diff`
  
  staticcheck, govulncheck and golangci-lint v2 aren't installed. Ask before `go install`ing pinned versions.
- **0.5 Contract harness** (`contract/`).
  - Before adding the YAML parser (`go.yaml.in/yaml/v3`, the maintained fork) or `go-cmp`, check them with OSV, govulncheck or GHSA and report what turns up.
  - Write a helper `checkSchema(t, "Charge", payonify.Charge{})`. It resolves `$ref`s, walks every property, and checks that a matching `json` tag exists (exact case, since v1 matching is case-insensitive). It also reports struct fields that the schema doesn't have.
  - Each later section adds one line per schema.
- **0.6 Webhook receiver** (changed 2026-12-19 from webhook.site, Keith's choice: our own receiver behind a Cloudflare tunnel on his domain).
  - `cmd/webhook-receiver`: a standard-library Go server that saves each delivery's raw body and headers under a gitignored `webhooks/`. It accepts only `POST /hook/<RECEIVER_PATH_TOKEN>` and caps bodies at 1 MB. It verifies nothing; that is Section 3.
  - `compose.yaml` runs two services: the receiver, and the official `cloudflare/cloudflared` image with only `TUNNEL_TOKEN=${CLOUDFLARE_TUNNEL_TOKEN}` passed in.
  - Keith's part:
    - creates the tunnel in the Zero Trust dashboard, with the public hostname pointed at `http://receiver:8787`;
    - puts `CLOUDFLARE_TUNNEL_TOKEN` and `RECEIVER_PATH_TOKEN` in `.env`;
    - sets `https://<hostname>/hook/<token>` on the Payonify **test** project.
  - The domain never appears in the repo.
  - Starting the stack opens a public endpoint: Opus asks first.
- **0.7 Live sanity check** (test keys only; Keith runs the curl).
  - Create one EcoCash test charge (`771111111`) and capture the delivery.
  - Use webhook.site's raw `content` field. The signature is over the raw bytes, so re-encoded JSON will fail.
  - With `PAYONIFY_WEBHOOK_SECRET` from the env, a throwaway scratchpad script confirms that `t` is in nanoseconds and that the signature covers `t + "." + rawBody`.
  - Record the result in the SPEC. Secrets never go in chat, commits or the plan.

## Section 1: Transport, errors, shared types (detailed)

**Order (settled 2026-12-19):** 1.2a first, then 1.1, 1.2b, 1.2c, 1.3, 1.4, 1.5, 1.6. The 1.1 types report broken rules as `*ValidationError`, so the error types come first. Also settled for 1.1: `Timestamp` is `struct{ time.Time }` in UTC, marshals back to Unix seconds, and is `*Timestamp` when nullable. `Date` is a calendar date `{Year, Month, Day}`, with `DateOf(t)` converting an instant to its UTC+2 day. An impossible date is a `ValidationError`.

- **1.1 `types.go`**
  - **`Currency`**: typed string; `CurrencyUSD`, `CurrencyZWG`; unknown values decode fine.
  - **`Amount{Value int64; Currency}`**: response side only.
  - **`Bool`**: accepts `"true"`, `true`, `"false"`, `false`; `null` decodes to false. Anything else (`"yes"`, `1`) is an error.
  - **`Metadata`**: a string map with `validate()` (5 keys at most).
  - **`Timestamp`**: Unix seconds to `time.Time`.
  - **`Date`**: a filter date formatted `YYYY-MM-DD` in `time.FixedZone("CAT", 2h)`, so there's no tzdata dependency.
  - **Tests**: table tests; fuzz `Bool` and `Timestamp` unmarshalling (never panics, round-trips); the day boundary at 21:59 vs 22:00 UTC.
- **1.2 Errors**, split into three sub-tasks, each with its own red/green (see "Error design"):
  - **a. `error.go`**: the five error types and their one-line `Error()`.
    - `ErrorType` and `ErrorCode` are open-set typed strings with consts.
    - Helpers: `IsCode`, `IsNotFound` (`resource_missing` or `not_found`), `IsInvalidParam` (`parameter_invalid` or `invalid_param`).
    - A non-JSON error body (an HTML 502 from a proxy) still becomes an `*Error`, with the status and a truncated snippet.
  - **b. `errfmt.go`**: the rustc-style `%+v` formatter and `LogValue()`, with golden-file tests and the no-leak test.
  - **c. `hints.go`**: the code-to-hint table and the contract check that every code is covered.
  - **Tests**: `errors.AsType` and `errors.Is` through `%w`; a contract line for the `Error` schema.
- **1.3 `client.go`**
  - **`New(pk, sk string, opts ...Option) (*Client, error)`**: requires both keys with valid prefixes, and rejects a test/live mismatch.
    - Every failure is a `*ConfigError` with a golden message, e.g. "publishable key is a test key (pk_test_…) but secret key is a live key (sk_live_…); both must come from the same mode".
  - **Options**: `WithBaseURL`, `WithHTTPClient(Doer)`, `WithMaxRetries`, `WithAttemptTimeout`, `WithUserAgent`.
  - **Tests**: the client's `String()` and `%+v` output never contain the secret key.
- **1.4 `transport.go`**, split into four sub-tasks, each with its own red/green:
  - **a. Request building**:
    - the base URL plus path, the query string, the JSON body;
    - `SetBasicAuth`, `Content-Type`, `Accept`, `User-Agent: payonify-go/<v> <runtime.Version()>`;
    - one `Idempotency-Key` per POST: a UUIDv4 from `crypto/rand` with the RFC 9562 version and variant bits, which a test checks. A per-call `WithIdempotencyKey` RequestOption overrides it.
  - **b. Responses**:
    - any 2xx decodes into `out`; `LastResponse{StatusCode, Header, RequestID}` is recorded;
    - a non-2xx becomes an `*Error`;
    - bodies are capped at 10 MB with `LimitReader` and always drained and closed (a test uses a body that tracks `Close`).
  - **c. Retries**:
    - Default 2 retries.
    - Retry on network errors, 429, 500, 502, 503 and 504; never on any other 4xx, including the 403 account gates.
    - Honour `Retry-After` (with a cap). Otherwise back off 1 s, 2 s, 4 s with full jitter.
    - The same idempotency key and replayed body go out on every attempt, and a cancelled `ctx` stops the wait.
    - **Tests**: run inside `synctest.Test` with an in-memory scripted fake `Doer`, so fake time makes them instant and deterministic. Real sockets don't count as durably blocked; confirm that with `go doc testing/synctest`. Wire-format tests use `httptest.Server`.
  - **d. Path IDs**: `pathID(prefix, id)` rejects an empty ID or a wrong prefix, then applies `url.PathEscape`. Section 5 reuses it for the `Transfers.Get("balance")` guard.
- **1.5 `list.go` (types only)**
  - **`ListParams`**: First, After, Last, Before; page size 1 to 100; `first` and `last` are mutually exclusive, as are `after` and `before`, `after` with `last`, and `before` with `first`. `after` or `before` alone is allowed, because the API applies its default page size (changed 2026-12-19 from "after needs first").
  - **Response types**: `Paging` and `List[T]`. The `All()` iterator waits until section 6.
- **1.6 `example_test.go`**: runnable godoc examples for `New` and for error handling, which double as executable documentation.
- **Exit**:
  - `check.sh` passes.
  - Coverage is reviewed line by line rather than chased as a number.
  - Keith's explain-back for each file.

## Section 2: Charges (detailed)

**Settled with Keith on 2026-12-19** (all defaults accepted):

- **Nullable response fields:** plain values where null and empty mean the same thing. A nullable string decodes `null` to `""`. Pointers only where absence carries meaning a zero value can't express: `CancelledAt *Timestamp` (nil = not cancelled) and the nested objects (`*Shipping`, `*PaymentMethodDetails`, `*PaymentCode`, `*OTP`). This replaces SPEC's "nullable fields are pointers".
- **Typed enums** (open sets with consts; unknown values decode): `ChargeStatus` (8 values), `CancellationReason`, `Source`, `PaymentMethodType`. Display-only values (brand, network, card funding) stay plain strings.
- **Phone numbers:** the provider helpers normalise through `LocalNumber`, so `EcoCash("+263 77 211 1111")` sends `772111111`. Helpers return no error. `Create` and `Confirm` report a number that is still not `7` plus 8 digits as a `ValidationError` at `payment_method.mobile_money.<provider>.mobile_number`, and send nothing.
- **What `Create` checks before sending:** `amount >= 1`; required fields; `description` 4 to 150 characters and `statement_descriptor` 4 to 22; metadata at most 5 keys; exactly one provider in `payment_method`; `confirm: true` needs a payment method; the phone format; shipping's required fields, lengths and country `ZW`. **Not checked:** enum values (`currency`, `source`, which stay open) and email or URL formats; Payonify's own 422 and its `param` cover those.
- **Live suite:** written in 2.4 behind `//go:build integration`, refusing `*_live_` keys. It runs only after the webhook URL exists (0.6) and with Keith's OK. It reads `PAYONIFY_TEST_PK` and `PAYONIFY_TEST_SK` from the environment; Claude never reads `.env`. Test numbers: `771111111` succeeds after about 8 s, `771111113` fails.

**Tasks:**

- **2.1 `charge.go` response types:** `Charge` and its nested types, the enums, and contract checks for every Charge schema (the `contract/` module gains a `require` on the root module).
- **2.2 Params and validation:** `ChargeCreateParams`, `ChargeConfirmParams`, `ChargeCancelParams`, `ChargeListParams`, `PaymentMethod`, the provider helpers, `LocalNumber`, and every check above, with golden messages.
- **2.3 `ChargeService`:** `c.Charges.Create`, `Confirm`, `Cancel`, `Get` and `List`, tested against `httptest` with the spec's own example bodies.
- **List filters are closed** (Opus's default, told to Keith): `ChargeListParams` refuses a `status` or `currency` the spec's filter doesn't list. Live on 2026-12-19, Payonify answered `status=bogus_status` and `currency=eur` with 200 and an empty list (baseline: 5 charges), so a typo reads as "no charges". `processing` is a `ChargeStatus` but not a filter value.
- **2.4 live checklist:** send an unknown `status` filter and record whether Payonify ignores it or returns 422; confirm O'mari with `OmariOTP` and no number (the schema marks `mobile_number` required, the confirm example leaves it out). Update SPEC with both.
- **2.4 Integration suite:** written, plus `-tags integration` added to vet and staticcheck in `check.sh` (both skip files whose build tags aren't met, so without it the suite would never compile in the gate). Run only with Keith's OK.

Also settled for 2.1 (Opus's defaults, told to Keith):
- `client_secret` is a `ClientSecret` type. `String`, `Format` and `LogValue` print `[redacted]`; `MarshalJSON` passes the real value so it can reach a frontend; callers read it with `string(cs)`. A `DecodeError` snippet has any `client_secret` value scrubbed.
- `Charge.LogValue` logs only id, status, amount, currency, paid, livemode and failure_code: no customer data.
- `paid` is a `Bool`, as tolerant as `livemode`.
- The contract harness gains scalar type checks (spec integer → `int64` or `Timestamp`, boolean → `bool` or `Bool`, string → a string kind), recorded at 0.5 as "later, once the Section 1 types exist".

## Section 3: the `webhook` package (detailed)

**Settled with Keith on 2026-12-20.** Keith chose the first four; the rest are Opus's defaults, told to Keith.

- **JSON lives in `internal/wire`** (Keith). `json.go`'s encode, decode and `decodeFailure`, plus `snippet` and its `client_secret` scrubbing, move to `internal/wire`. Root and `webhook` both use it, so `internal/wire` is still the only non-test file in the module that imports `encoding/json`, and there is still only one `DecodeError` type. A test enforces the import rule.
- **Errors are `*webhook.Error` with a `Kind`** (Keith). The kinds are invalid config, malformed header, signature mismatch and outside tolerance. The sentinels `ErrInvalidConfig`, `ErrMalformedHeader`, `ErrSignatureMismatch` and `ErrOutsideTolerance` match through `errors.Is`. It follows the house design: a one-line `Error()`, a golden `%+v` with hints, `LogValue`, and a no-leak test covering the secret, the `v1` hex and the body. PLAN's old `ErrTimestampTooOld` is gone, because the check runs both ways. A body that verifies but doesn't decode is a `*payonify.DecodeError`.
- **No `http.Handler` helper** (Keith). A runnable example shows the pattern instead: cap the body at 1 MB, call `ConstructEvent`, answer 400 on a bad signature, deduplicate on the event `id`, answer 2xx within 3 s, and answer 500 when your own work fails so Payonify retries.
- **Tolerance** (Keith). `WithTolerance(d)` accepts 1 s to 1 h, with a default of 5 min. Zero, a negative value or anything out of range is an invalid-config error, so the replay check can't be switched off. The check is `|now − t| ≤ tolerance`, inclusive.
- **Live proof** (Keith). A `-tags integration` test verifies the real captures in `webhooks/` with `PAYONIFY_WEBHOOK_SECRET`. The receiver stays a dumb capturer.
- **API.**
  - `webhook.Verify(body, header, secret, opts...) error` checks only the signature.
  - `webhook.ConstructEvent(body, header, secret, opts...) (*Event, error)` verifies, then decodes.
  - The clock is an unexported field, so tests can set it.
- **Order of checks:**
  1. the secret and options;
  2. the header's shape;
  3. the signature;
  4. the tolerance.

  The signature comes before the tolerance, so a forged request always reports a mismatch.
- **Secret.** It must start with `whsec_`, have a body after the prefix and contain no whitespace. Errors show only `whsec_…`.
- **Header.**
  - Split on `,`, trim spaces, then split each part on its first `=`. Skip empty parts.
  - `t` must appear exactly once, as 1 to 19 ASCII digits. The raw string is kept for signing.
  - There must be at least one `v1`. Each `v1` must be 64 hex characters. A header passes if **any** `v1` matches, which allows for secret rotation.
  - Unknown schemes such as `v0` are ignored. A part with no `=` is malformed.
  - Each `v1` is hex-decoded and compared with `hmac.Equal`.
- **Event.**
  - `Event{ID, Type EventType, Object, Created payonify.Timestamp, Livemode payonify.Bool}`, with `data.object` kept raw and unexported.
  - `EventType` is an open set with consts for all 13 types.
  - `ev.Charge()` decodes `data.object` for `charge.*` types and returns an error for any other type.
  - `ev.RawObject()` returns a copy of the raw bytes, for resources the SDK doesn't model yet.
  - `ConstructEvent` refuses a verified body with no `id`, no `type` or no `data.object`.
  - The other accessors arrive with Sections 4 and 5.
- **No contract check.** `openapi.yaml` has no webhook or event schema. The hand-written fixtures and the 6 real captures, all of which decode strictly into `Charge` (checked 2026-12-20), are the source of truth.
- **Fixtures.**
  - Hand-written synthetic bodies in `webhook/testdata/`, using test numbers, `example.com` emails and made-up IDs.
  - They are signed at test time with a test secret.
  - Nothing is copied from `webhooks/`, and above all no `.headers` file, since those carry `Cf-Connecting-Ip` and `X-Forwarded-For`.
- **Deduplication** is documentation and an example only. The SDK stores nothing.

**Tasks:**

- **3.0 `internal/wire`:** a move with no behaviour change, plus the import-rule test.
- **3.1 `Verify`:** the secret and tolerance checks, the header parser (fuzzed), the HMAC, `*Error` with its kinds, `Is`, and a one-line `Error()`.
- **3.2 Formatting:** `%+v` goldens with hints, `LogValue`, and the no-leak test.
- **3.3 Events:** `Event`, `EventType`, `ConstructEvent`, `Charge()`, `RawObject()` and the fixtures.
- **3.4 Exit:**
  - the integration test over the captures;
  - the handler and deduplication examples;
  - fuzzing for 30 s;
  - updates to SPEC, GLOSSARY and HANDOFF.

## Section 4: refunds and checkout sessions (detailed)

**Settled with Keith on 2026-12-21.** Keith chose the first three; the rest are Opus's defaults, told to Keith.

- **The 404 straight after create** (Keith). `Checkout.Sessions.Get` retries a 404 only for a session ID this `Client` created in the last 10 s.
  - The remembered IDs live in a mutex-guarded map, pruned on every insert and capped at 1,000 entries.
  - The retry runs for at most about 2 s in total (waits of 250 ms, 500 ms, then 1 s), stops on the caller's `ctx`, and returns the last 404 if the session never appears.
  - Any other 404 returns at once.
  - The retry is a loop on `IsNotFound` around `request`. 404 is **not** added to `retryableStatus`, the Section 1 money-safety code. The tests use `testing/synctest` with a fake `Doer`.
  - `Expire` gets no such retry: a replay with the same key would only return the saved 404.
- **Live probe at section exit** (Keith). The Section 4 live suite records whether the 404 window shows up and how long it lasts. It runs with Keith's OK and the stack up.
- **Checkout `shipping` gets the same checks as a charge's** (Keith). It reuses `Shipping` and its `validate`, because Payonify stores the object as sent and checks nothing.
- **Names.**
  - `c.Refunds.Create/Get/List` and `c.Checkout.Sessions.Create/Get/List/Expire`, where `c.Checkout` is a small struct holding `Sessions`.
  - The types are `Refund`, `RefundDetails`, `RefundMobileMoneyDetails` and `RefundCardDetails`. They are separate from the charge's, because the refund card has `last4` (the charge's has `last`) and both refund details carry `original_reference` and `refund_reference`. The rest are `CheckoutSession` and `LineItem`.
  - The enums are `RefundStatus`, `CheckoutSessionStatus`, `CheckoutPaymentStatus`, `CheckoutPaymentMethod` (`ecocash` … `zimswitch`, distinct from the charge's `PaymentMethodType`) and `SubmitType`. Each is an open set, and a contract test pins its consts. `submit_type`'s literal `null` is skipped.
- **Amounts.**
  - A refund's `amount` is `Amount`. Its value can be **higher** than the charge's, because the customer's fee is included, so no test asserts that the two are equal.
  - A checkout session's `amount_total` and `amount_subtotal` are plain `int64`.
- **Validation** follows Section 2:
  - **Checked:** presence; counts; lengths in characters; numeric ranges; at most 5 metadata keys.
  - **Not checked:** URL and email formats; enum values; `card` being USD-only.
  - **Refunds:** `charge` is required with the `ch_` prefix, through `pathID`'s rules; `reason` is optional.
  - **Checkout:**
    - `line_items` must have 1 to 50 entries. Each needs `unit_amount` ≥ 1 and a `name` of 2 to 70 characters. `description` is 4 to 150 if set, `quantity` is 1 to 99 if set (0 means omitted), and `images` holds at most 2.
    - `success_url`, `cancel_url` and `currency` are required.
    - `payment_method_types` holds at most 8.
    - `mode` is set to `payment` when it's empty, since `payment` is its only value.
  - **Expansion** is `ExpandLineItems bool`, which encodes as `expand: ["line_items"]`. A nil `LineItems` means the items weren't included.
- **List filters are closed.** Refunds take `processing`, `succeeded` and `failed`; sessions take `open`, `complete` and `expired`; both take `usd`/`zwg` and the dates. The shared date and currency rules move into one helper that charges use too.
- **`collected_information`** is in SPEC but not in the YAML. It is left out: the YAML wins, and lenient decoding ignores it.
- **`LogValue` logs only safe fields.**
  - Refund: id, status, amount, currency, charge, failure_code. Not `reason` (free text) or `refund_details` (a customer number).
  - Session: id, status, payment_status, amount_total, currency, livemode, charge_reference. Not the email, client_reference_id, url, shipping or metadata.
  - `client_secret` is `ClientSecret`.
- **Money help.** `Refunds.Create`'s doc says:
  - a retry with a fresh key after an unknown outcome is safe, because Payonify answers 422 `charge_already_refunded`;
  - to find the refund, read `Charges.Get(id).RefundReference`, since `Refunds.List` has no `charge` filter.
- **Webhooks.**
  - `ev.Refund()` for `refund.*` and `ev.CheckoutSession()` for `checkout.*`, in the shape of `ev.Charge()`.
  - The `CheckoutSession()` doc says a `checkout.failed` can be followed by `checkout.succeeded` for the same session and that `created` is whole seconds, so it tells merchants to `Get` the session rather than trust event order.

**Tasks:**

- **4.1 Refunds:** the types, params, service, contract and the shared list-filter helper. `c.Refunds` is wired here.
- **4.2 Checkout session types:** the response types, enums and contract. This runs in parallel with 4.1; it touches neither `client.go` nor any list-filter code.
- **4.3 Checkout params:** create, expire and list params, with validation and goldens.
- **4.4 Checkout service:** `c.Checkout.Sessions`, plus the read-after-create 404 retry.
- **4.5 Webhook accessors:** `ev.Refund()` and `ev.CheckoutSession()`.
- **4.6 Live suite and exit:**
  - live tests for refunds and checkout, with the 404 probe;
  - fuzzing;
  - updates to SPEC, GLOSSARY and HANDOFF.

## Section 5: payouts, transfers and reversals (detailed)

**Settled with Keith on 2026-12-21.** Keith chose the first two; the rest are Opus's defaults, told to Keith.

- **Money going out is guarded like charges** (Keith).
  - The SDK generates one Idempotency-Key per call and puts it on every error (2.3b).
  - The `Payouts.Create` and `Transfers.Create` docs, plus an example, show a key made from the merchant's own payout ID. A second create with a fresh key **pays again**, and the doc says so plainly.
  - No key is required.
- **The live run probes the project type** (Keith).
  - `Transfers.Balance`: 200 means Relay; `relay_not_enabled` means standard.
  - It tests the side that applies and records it. B2C-gate codes (`payment_type_not_allowed`, `b2c_not_allowed`) are noted and skipped.
- **Destinations.**
  - `Destination{MobileMoney *DestinationMobileMoney{EcoCash *MobileMoneyAccount}}`, separate from the charge's `PaymentMethod`, which carries other providers.
  - `EcoCashDestination(n)` normalises the number through `LocalNumber`.
  - Create and validate check `7` plus 8 digits at `destination.mobile_money.ecocash.mobile_number`.
- **`ValidateRecipient(ctx, *Destination)`** works on both services and returns `*Recipient{Valid, FirstName, LastName, AccountStatus, MobileNumber}`. Transfers send `mobile_money` at the top level, with no `destination` wrapper. `Create` never validates implicitly.
- **Statuses**, each an open set and a closed list filter:
  - `PayoutStatus`: pending, paid, failed. A `payout.succeeded` event carries `paid`.
  - `TransferStatus`: pending, succeeded, failed.
  - `ReversalStatus`: processing, succeeded, failed.
- **The types follow the YAML exactly.**
  - The detail types are separate: payout `mobile_money` has `channel_number`; the transfer details are nullable with a plain-string `type`; reversal details have their own fields.
  - All three use `failure_message`, **not** `failure_reason`.
  - A transfer's `application_fee_amount` is `int64` and its `net_amount` is an `Amount`.
  - The schema is named `TransferReversal`; the Go type is `Reversal`.
  - The balance types are `RelayBalance` and `RelayBalancePool`, with `int64` pools.
- **Validation states only what the YAML says.**
  - **Payout:** amount ≥ 1; currency and destination required; `description` at most 150 characters; metadata free-form, with no key limit in the YAML.
  - **Transfer:** amount ≥ 1; currency and destination required; `application_fee_amount` ≥ 0. There is no `metadata` in the request.
  - **Reversal:** exactly one of `payout` (`po_`) and `transfer` (`tr_`), with each prefix checked through `pathID`. Both or neither gives one problem.
- **Paths.**
  - `Transfers.Balance` sends a GET to `/transfers/balance`.
  - `pathID` refuses `Transfers.Get("balance")`, which a test proves.
  - Creates answer 201, and any 2xx decodes.
  - `not_found` (transfers, reversals) and `resource_missing` both satisfy `IsNotFound`.
- **`LogValue`** never logs recipient or customer names and numbers, `description`, `reason` or `metadata`. `Recipient` logs only `valid` and `account_status`.
- **Contract harness** (task 5.0):
  - A bare object, with neither `properties` nor `additionalProperties`, is free-form under JSON Schema, so it must be a Go map. It occurs once: `Transfer.metadata` at YAML line 2243, the 0.5 snag.
  - A helper checks inline path schemas, for transfer validate's request and response.
- **Every brief carries Section 4's misses up front:**
  - an escaped-ID test on every `Get`;
  - the `List` error path;
  - a 201 create decodes;
  - `IsNotFound` on `not_found`;
  - nothing sent when validation finds a problem.

**Tasks:**

- **5.0** Contract harness: free-form bare objects, inline path schemas. Runs in parallel with 5.1.
- **5.1** Payouts: `Destination` and its helper, `Payout`, `Recipient`, the params, `ValidateRecipient`, the service and the contract tests.
- **5.2** Transfers and balance.
- **5.3** Reversals.
- **5.4** `ev.Payout()`, `ev.Transfer()` and `ev.Reversal()`, and decoding them in the capture test. Runs in parallel with 5.3.
- **5.5** Live suite and section exit.

5.1, 5.2 and 5.3 run one after another, because they share `client.go`, the golden map and `example_test.go`.

## Section 6: `All()` iterators (detailed)

**Settled with Keith on 2026-12-21.** Keith chose all four answers below; the rest are Opus's defaults.

- **A broken cursor is a typed error** (Keith).
  - `*PagingError{Op, Page, Items, Reason, RequestID}`, where `Page` counts from 1 and `Items` is how many items the loop has already received.
  - `errors.Is(err, ErrBrokenCursor)` matches it through `Is`.
  - Like the other error types, it has a one-line `Error()`, a rustc `%+v` block with a `help:` line, goldens, `LogValue`, and a no-leak test.
  - It never prints a cursor.
- **Forward only** (Keith).
  - `All` refuses `Last` and `Before` with a `*ValidationError`, Op `<Service>.All`, sending nothing.
  - `List` still pages backward by hand.
- **Two broken states stop the walk with `ErrBrokenCursor`** (Keith):
  - `has_next_page: true` with a null or empty `end_cursor` (`PagingCursorMissing`);
  - an `end_cursor` equal to the `after` that was just sent (`PagingCursorRepeated`).
  - Both checks run after that page's items reach the loop.
- **Page size 100 when `First` is unset** (Keith). An explicit `First` is kept.
- **Shape.**
  - `All(ctx, params, opts...) iter.Seq2[*T, error]` on all six services: Charges, Refunds, Checkout.Sessions, Payouts, Transfers and Reversals.
  - Pointers go to the elements of each page's slice.
- **Iterator rules.**
  - It is lazy: nothing is sent until the loop starts.
  - Each `range` starts again from the params copied at the `All` call.
  - The walk stops when `has_next_page` is false, without one more request.
  - Any error is yielded once as `(nil, err)`, unwrapped, and the walk stops.
  - A `break` sends nothing more.
  - An empty page that has a new cursor is followed.
- **Ops** are `Charges.All`, `Refunds.All`, `Checkout.Sessions.All`, `Payouts.All`, `Transfers.All` and `Reversals.All`, on every error.

**Tasks:**

- **6.1** `PagingError`, the shared walker and `All` on all six services, with examples.
- **6.2** Live suite and section exit. A walk to the last page records what the last page's `paging` holds, which answers the SPEC open question.

## Section 7: `payonifytest` (detailed)

**Settled with Keith on 2026-12-21.** Keith chose all four answers below; the rest are Opus's defaults.

- **A scripted fake, not a simulator** (Keith).
  - `payonifytest.NewServer(t)` starts an `httptest` server, and the test's cleanup closes it.
  - Scripting: `srv.On(method, path)` returns a `*Route`. Each `Reply(status, body)`, `ReplyError(status, code, param, message)` or `ReplyFunc(h)` answers one request, in order.
  - It holds no business rules, so it can't drift from Payonify.
  - **An unscripted request** gets a 501 carrying code `payonifytest_unscripted`, and the test fails.
  - **A reply never used** fails the test at cleanup.
  - `srv.Requests()` returns every request it received, in order.
- **Webhook helpers** (Keith).
  - `SignWebhook(body, secret, at)` returns a valid `Payonify-Signature` value.
  - `NewWebhookRequest(t, secret, body)` returns a signed `*http.Request` for an `http.Handler`.
  - `EventBody(type, object)` builds an envelope.
  - The tests prove all three against `webhook.Verify` and `webhook.ConstructEvent`.
- **`srv.Client(opts...)` doesn't retry** (Keith).
  - It is the SDK client pointed at the fake, with `WithMaxRetries(0)` and fixed fake test keys.
  - The caller's opts come after those, so `WithMaxRetries(n)` overrides them.
- **Every documented test number, marked** (Keith).
  - The charge numbers, the OneMoney numbers, the payout and transfer numbers, and O'mari's OTP.
  - Each doc comment says "seen live" (`771111111`, `771111113`, `713111111`) or "documented only".
- **Root module, standard library only.**
  - Any JSON goes through `internal/wire`, and `imports_test.go` already walks into `payonifytest/`.
  - The signer is written in `payonifytest`, not imported from `webhook`. `webhook` is imported only by its tests.

**Tasks:**

- **7.1** The `payonifytest` package: server, numbers and webhook helpers, with examples.
- **7.2** Section exit: docs, fuzzers, and the final gate. Opus does this one.

## Sections 2 to 7 (detailed when we reach each one)

2. **Charges**: detailed in "Section 2" below.
3. **`webhook` package**: detailed in "Section 3" above (done 2026-12-20). Tolerance is tested through an unexported clock option, not synctest.
4. **Refunds and checkout sessions**: detailed in "Section 4" above (done 2026-12-21).
5. **Payouts, transfers (with balance) and reversals**: detailed in "Section 5" above (done 2026-12-21; not yet proven live, B2C off).
6. **`All()` iterators** (`iter.Seq2`): detailed in "Section 6" above (done 2026-12-21; proven live on charges, B2C off).
7. **`payonifytest`**: detailed in "Section 7" above (done 2026-12-21).

## Verification (each section)

- `scripts/check.sh` passes: gofmt, vet (including stdversion), `-race -shuffle=on` tests, the contract module, `go mod tidy -diff`.
- The contract test covers every schema the section touched.
- Every new error path in the section has a golden message, is in the no-leak test, and has a hint or an explicit "no hint".
- Fuzz targets run for 30 s or more locally (`go test -fuzz=. -fuzztime=30s`) before the section closes.
- Live check against the test project where the section has a live behaviour, with the webhook seen on webhook.site.
- Keith's explain-back is done and the SPEC's Open questions are updated.
- Later, once a GitHub remote exists: offer to add the repo to the weekly CVE routine, and add CI for Go 1.26 and 1.27.
