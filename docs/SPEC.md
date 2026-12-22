# Payonify API spec for the Go SDK

Dec 17, 2026 · @Keith Anesu Gangarahwe

## Overview

Payonify’s public API has 24 REST endpoints across six resources, plus 13 webhook events it sends to you. All of it is server-side, authenticated with a key pair, and in scope for a zero-dependency Go SDK built on `net/http`. Payment links and settlements are dashboard-only and stay out of scope.

This spec comes from a page-by-page read of [docs.payonify.com](https://docs.payonify.com) (the authentication page was last modified 6 Dec 2026). The pages Payonify changed since were read again on 2026-12-22, and the OpenAPI file was fetched again that day. The official [Node SDK](https://github.com/payonify/payonify-node) served as a cross-check. The OpenAPI 3.1 file (API version 1.0.0) filled the schema gaps, and it wins wherever it disagrees with the prose pages. Where the docs contradict themselves, the spec says so. It does not guess.

**Roles**: what an endpoint is for in a merchant’s flow.

| Role | Meaning |
| --- | --- |
| Collect | Take money from a customer (charges, checkout) |
| Refund | Return a collected charge to the customer |
| Disburse | Send money from your B2C wallet to a recipient |
| Marketplace | Relay: pay sellers out of collected funds and keep a commission |
| Correct | Undo a completed payout or transfer |
| Inspect | Read state; moves nothing |

**Profile flags**: how an endpoint behaves. The SDK encodes these.

| Flag | Meaning for the SDK |
| --- | --- |
| `read` / `write` | GET with no side effects / POST that changes state |
| `money` | Moves real funds with live keys; never retry blindly |
| `async` | Final outcome arrives by webhook; the response is interim |
| `idem` | Accepts an `Idempotency-Key` header |
| `paged` | Cursor list using `first`/`after`/`last`/`before` |
| `gated` | Needs account enablement (B2C approval or a Relay project) |

## Cross-cutting rules

Every request goes to `https://api.payonify.com/v1` over HTTP Basic auth, with the publishable key as the username and the secret key as the password. Test and live share one base URL: the key prefix picks the mode.

| Concern | What the docs say | SDK consequence |
| --- | --- | --- |
| Base URL | Server is `https://api.payonify.com`; every path starts with `/v1`. There is no version header | `WithBaseURL` option, mainly for `httptest` |
| Auth | `Authorization: Basic base64(pk:sk)`. Keys are `pk_test_`/`sk_test_` or `pk_live_`/`sk_live_` | Require both keys; reject a test/live mismatch at construction |
| Account gates | 403 for `account_suspended`, `email_unconfirmed`, `business_not_approved`, `project_pending_approval` and `payment_type_not_allowed` (C2B or B2C not enabled) | Typed codes, never retried |
| Webhook endpoint | With no webhook endpoint configured on the project, **every** request is refused: 422 `invalid_webhook` | Spell this out in the README quick-start |
| Content type | Requests are `application/json`; responses are JSON | Always set the header; decode strictly enough to catch shape drift |
| IP allowlist | Optional per project, up to 10 entries. A blocked call returns 401 `ip_not_allowed` even with valid keys | Surface as a typed auth error, not a retryable one |
| Idempotency | `Idempotency-Key` on every POST. A replay returns the saved status and body, errors included, and ignores changed params. Keys never expire. The spec scopes them to the project; the idempotency page says the API key | Auto-generate a UUID per POST when the caller gives none, and reuse it on retries |
| Errors | Body is `{"error":{type, code, message, param?, doc_url}}`. `param` is a dot path such as `shipping.address`. Types by status: `invalid_request_error` 400/404/422, `authentication_error` 401/403, `api_error` 500, `gateway_error` 502, `provider_unavailable` 503. The errors page also lists `idempotency_error`, `authentication_error` and `rate_limit_error` | One `*Error` type with the HTTP status and `x-request-id`; treat `type` as an open set |
| Pagination | `first`+`after` forward, `last`+`before` backward, 1–100 per page (default 10); `limit`/`offset` are ignored. Results are newest first. Response `paging` = `has_previous_page`, `has_next_page`, `start_cursor` and `end_cursor` (both nullable), `page_size`. Cursors last about 24 h | Generic iterator; stop with an error if `has_next_page` is true but `end_cursor` is null |
| Filters | `status`, `currency`, `start_date`, `end_date` (`YYYY-MM-DD`, read as UTC+2). Both are documented as inclusive, but `end_date` leaves its day out (live, 2026-12-22). Bad values are not rejected: unknown enums give an empty list, bad dates are silently dropped | Typed enums plus a date type, so a list can never silently come back unfiltered |
| Rate limits | 600 req/min live and 120 req/min test, per project, plus an unspecified per-IP burst limit. 429 has type `rate_limit_error` and code `rate_limit_exceeded`; over the per-minute limit it sends `Retry-After` in seconds | Honour `Retry-After`; otherwise exponential backoff |
| Limits | 10 MB body, 30 s server timeout | Default per-attempt timeout of 30 s |
| Error codes | The OpenAPI examples have 38 codes, and the errors page adds others, such as payment outcomes (`payment_declined`, `incorrect_pin`, `otp_expired`) and provider faults. Nine more can only come from a payment link's own page | Constants for all but those nine; `code` stays an open set, and a charge's `failure_code` may hold one |
| Request ID | `x-request-id` on every response | Keep it on errors and response metadata |
| Money | Integer minor units (100 = $1.00 or ZWG 1.00). Currency is `usd` or `zwg` (lowercase). Requests send `amount` as an integer; responses return `{value, currency}` | Separate request and response amount types |
| `livemode` | A string `"true"`/`"false"`. It reflects the API environment, not the key or the object | A tolerant bool type; document that it can’t tell test objects from live ones |

## Endpoint catalogue

The 24 endpoints fall into five categories. Collections and Disbursements carry most of the risk, because their writes move money and finish asynchronously. All paths are relative to `/v1`.

### 1. Collections

| Method | Path | Go method | Role | Profile | Note |
| --- | --- | --- | --- | --- | --- |
| POST | `/charges` | `Charges.Create` | Collect | write, money, async, idem | Mobile money only (EcoCash, OneMoney, InnBucks, O’mari). Cards go through checkout |
| POST | `/charges/{id}/confirm` | `Charges.Confirm` | Collect | write, money, async, idem | Valid in `requires_payment_method`, `requires_confirmation`, or O’mari `requires_authorization` (OTP submit or resend). Returns `processing` |
| POST | `/charges/{id}/cancel` | `Charges.Cancel` | Collect | write, idem | Valid only before confirmation |
| GET | `/charges/{id}` | `Charges.Get` | Inspect | read |  |
| GET | `/charges` | `Charges.List` | Inspect | read, paged | Filters: status, currency, dates |
| POST | `/checkout/sessions` | `Checkout.Sessions.Create` | Collect | write, idem | Hosted or embedded page for all methods, cards included (live mode only). Expires after 24 h by default. Saved in the background, so a `Get` straight after create can 404 for a moment |
| POST | `/checkout/sessions/{id}/expire` | `Checkout.Sessions.Expire` | Collect | write, idem | Returns 422 if already expired |
| GET | `/checkout/sessions/{id}` | `Checkout.Sessions.Get` | Inspect | read | Always includes `line_items` |
| GET | `/checkout/sessions` | `Checkout.Sessions.List` | Inspect | read, paged |  |

### 2. Refunds

| Method | Path | Go method | Role | Profile | Note |
| --- | --- | --- | --- | --- | --- |
| POST | `/refunds` | `Refunds.Create` | Refund | write, money, async, idem | Full amount only, once per charge. Only EcoCash and O’mari payments can be refunded through the API |
| GET | `/refunds/{id}` | `Refunds.Get` | Inspect | read |  |
| GET | `/refunds` | `Refunds.List` | Inspect | read, paged |  |

### 3. Disbursements (payouts)

| Method | Path | Go method | Role | Profile | Note |
| --- | --- | --- | --- | --- | --- |
| POST | `/payouts/validate` | `Payouts.ValidateRecipient` | Disburse | write, idem, gated | Name check before sending. A bad recipient returns 422; a provider fault returns 502 `gateway_error` |
| POST | `/payouts` | `Payouts.Create` | Disburse | write, money, async, idem, gated | Paid from your own B2C wallet. EcoCash only. Returns 201 `pending` |
| GET | `/payouts/{id}` | `Payouts.Get` | Inspect | read |  |
| GET | `/payouts` | `Payouts.List` | Inspect | read, paged |  |

### 4. Marketplace (Relay transfers)

| Method | Path | Go method | Role | Profile | Note |
| --- | --- | --- | --- | --- | --- |
| POST | `/transfers/validate` | `Transfers.ValidateRecipient` | Marketplace | write, idem, gated | Body is `mobile_money` at the top level, with no `destination` wrapper |
| POST | `/transfers` | `Transfers.Create` | Marketplace | write, money, async, idem, gated | Paid from collected `available` funds. `application_fee_amount` is your commission. Returns 201 |
| GET | `/transfers/balance` | `Transfers.Balance` | Inspect | read, gated | `available`, `pending` and `reserved`, per provider and currency |
| GET | `/transfers/{id}` | `Transfers.Get` | Inspect | read | Shares a prefix with `/balance` |
| GET | `/transfers` | `Transfers.List` | Inspect | read, paged |  |

### 5. Corrections (reversals)

| Method | Path | Go method | Role | Profile | Note |
| --- | --- | --- | --- | --- | --- |
| POST | `/reversals` | `Reversals.Create` | Correct | write, money, async, idem | Exactly one of `payout` or `transfer`. The target must have succeeded and not been reversed. Returns 201 `processing` |
| GET | `/reversals/{id}` | `Reversals.Get` | Inspect | read | Only this endpoint returns `failure_code`/`failure_message` |
| GET | `/reversals` | `Reversals.List` | Inspect | read, paged |  |

Create calls return 200 for charges, refunds and checkout, but 201 for payouts, transfers and reversals. The SDK should accept any 2xx.

## Resource detail

Every object has `id`, `object`, `created` (Unix seconds), `livemode` (a string) and a nullable `metadata`. Metadata is a string map of at most 5 keys, except on refunds, where the spec sets no limit. Fields below are as documented. Bold means required.

### Charge (`ch_`)

| Create / confirm param | Type | Rule |
| --- | --- | --- |
| **`amount`** | int | ≥ 1, minor units (create only). Excludes any fee the customer pays on top |
| **`currency`** | enum | `usd`, `zwg` (create only) |
| **`source`** | enum | `pos`, `web`, `mobile`, `ussd` (create only) |
| `payment_method` | object | Required on confirm, and on create when `confirm=true`. Shapes are in the provider table below |
| `confirm` | bool | Default `false` (create only) |
| `description` | string | 4–150 chars |
| `statement_descriptor` | string | 4–22 chars |
| `receipt_email` | email |  |
| `return_url` | URI |  |
| `shipping` | object | Needs **`name`** (≤ 100) and **`address`** with **`line1`** (≤ 220), **`city`** (≤ 150) and **`country`** (only `ZW`). Optional: `carrier` (≤ 100), `tracking_number` (≤ 120), `phone` (≤ 50), `address.line2` (≤ 220), `address.province` (≤ 150) |
| `metadata` | map | ≤ 5 keys |
| `cancellation_reason` | enum | Cancel only: `duplicate`, `fraudulent`, `abandoned`, `requested_by_customer` |

Payment method by provider. All sit under `payment_method.mobile_money.<provider>`, with numbers in local format and no country code.

| Provider key | Fields | Flow |
| --- | --- | --- |
| `ecocash` | **`mobile_number`** | Prompt on the customer’s phone |
| `onemoney` | **`mobile_number`** | Prompt on the customer’s phone |
| `innbucks` | `mobile_number` (optional) | No prompt. The charge returns `requires_authorization` with `payment_code`; the customer pays the code in the InnBucks app or by USSD. It ends `failed` if the code expires |
| `omari` | **`mobile_number`**; on confirm, `otp` and optional `otp_reference` | An SMS OTP is sent. Confirm with `otp`; confirming without `otp` sends a new code. A wrong code keeps `requires_authorization` and fires `charge.requires_action` again |

A provider not enabled on the account is refused with 422 `invalid_payment_method`. On Relay projects it’s `payment_method_not_supported`.

Response adds: `amount{value,currency}`, `paid`, `status`, `client_secret`, `payment_method` (`mobile_money` or `card`), `payment_method_details.mobile_money{type, reference, brand, customer_number, merchant_code, merchant_number, merchant_name, head_name, network}`, `refund_reference` (`re_`), `failure_code`, `failure_reason`, `cancelled_at` and `cancellation_reason` (`duplicate`, `fraudulent`, `abandoned`, `requested_by_customer`).

Status lifecycle:

| From | To | Trigger |
| --- | --- | --- |
| (create, `confirm=false`) | `requires_payment_method` | No method given yet |
| `requires_payment_method` | `requires_confirmation` | Method supplied |
| `requires_confirmation` | `processing` | `Confirm` called |
| create with `confirm=true` | `requires_authorization` | Customer must approve: a phone prompt, InnBucks code or O’mari OTP |
| `requires_authorization` | `pending` → `succeeded` or `failed` | Provider result, sent as a webhook (order inferred, not documented) |
| `requires_payment_method` / `requires_confirmation` | `cancelled` | `Cancel` called |

While a charge is in `requires_authorization`, `payment_method_details.mobile_money` carries the step’s data. InnBucks adds `payment_code{value, qr_image (PNG data URI), app_url, expires_at}`. O’mari adds `otp{reference, sent_at}`. The OTP itself is never returned; pass `otp.reference` back as `otp_reference`. Sending an OTP before one was requested returns 422 with `param` `payment_method.mobile_money.omari.otp`. Merchant fields (`merchant_code`, `merchant_number`, `merchant_name`, `head_name`) appear only for EcoCash and OneMoney. They describe the line that was paid: through Payonify’s line, the names are `Payonify` and `merchant_code` and `merchant_number` are `null`. `network` is `Econet`, `Netone`, `InnBucks` or `O'mari`. Card details (`brand`, `last4`, `exp_month`, `exp_year`, `holder`, `country`, `network`, `funding`, `issuer`, `three_d_secure`, `reference`, `customer_email`) appear only on checkout charges. Visa and Mastercard carry just `reference`, `customer_email` and `network`.

### Checkout session (`cs_`)

| Create param | Type | Rule |
| --- | --- | --- |
| **`line_items`** | object\[\] | 1–50 items, each with **`unit_amount`** (int ≥ 1), **`name`** (2–70), `description` (4–150), `quantity` (1–99) and `images` (≤ 2 URIs). All items share the session currency |
| **`mode`** | enum | `payment` |
| **`success_url`** | URI | May contain `{CHECKOUT_SESSION_ID}`, which is replaced in the response |
| **`cancel_url`** | URI |  |
| **`currency`** | enum | `usd`, `zwg` |
| `payment_method_types` | string\[\] | ≤ 8 of `ecocash`, `onemoney`, `innbucks`, `omari`, `card` (USD only), `zimswitch`. Defaults to all active methods. A method not on the account is refused. A method switched off for the project is left out silently; the request is refused only when none of the listed methods is on. Cards run only in live mode |
| `submit_type` | enum | `pay`, `donate`, `book`; `null` in the response if omitted |
| `customer_email`, `client_reference_id` | string |  |
| `source` | enum | `pos`, `web`, `mobile`, `ussd` |
| `expand` | string\[\] | Only `line_items`. Without it, the create response omits `line_items` |
| `shipping` | object | Same shape as a charge’s, but its fields aren’t checked |
| `metadata` | map | ≤ 5 keys |

Response: `status` is `open`, `complete` or `expired`. `payment_status` is `requires_payment_method`, `requires_authorization`, `pending`, `succeeded`, `failed` or `cancelled`. Also returned: `url`, `client_secret`, `amount_total`, `amount_subtotal`, `expires_at`, `charge_reference`, `payment_link` (`plink_` or null), `failure_code`, `failure_reason`. Payment-link sessions add `collected_information{email, name, custom, consent}`.

Each session creates a charge, whose ID is `charge_reference`; `client_secret` belongs to that charge. Line items in responses have a nullable `id`. `payment_link` is always `null` in the create response, and the create response leaves out `failure_code` and `failure_reason`.

### Refund (`re_`)

Params: **`charge`** (charge ID), `reason`, `metadata`. Response: `amount`, `charge`, `reason`, `status` (`processing`, `succeeded`, `failed`), `failure_code`, `failure_reason`, and `refund_details.mobile_money` or `.card`. `refund_details` is null for O’mari. In Relay projects, refunds draw on `available` funds.

A refund returns everything the customer paid, fee included, so `amount.value` can exceed the charge’s amount. Only charges that collected money qualify (otherwise `charge_invalid_state`). Only EcoCash and O’mari payments can be refunded through the API: OneMoney, InnBucks and card payments get `refund_not_supported`. O’mari charges must have succeeded. A repeat returns `charge_already_refunded`. On Relay, a refund needs enough `available` funds (`insufficient_funds`), and a charge that didn’t credit the relay balance returns `no_refundable_credit`.

### Payout (`po_`)

Params: **`amount`**, **`currency`**, **`destination`** = `{"mobile_money":{"ecocash":{"mobile_number":"…"}}}`, `description` (≤ 150), `metadata`. Response: `status` (`pending`, `paid`, `failed`), `destination_details.mobile_money{brand, reference, recipient_number, recipient_name, channel_number, network}`, `failure_code`, `failure_message`. Validate returns `valid` (always true on 200) and `recipient{first_name, last_name, account_status, mobile_number}`.

Destination numbers must match `^(\+?263|0)?7[0-9]{8}$`, so `+263…`, `0…` and the 9-digit local form are all accepted. Charges, by contrast, want the local form without a country code. Payout `metadata` comes back as `{}`, not `null`. A Relay project calling the Payouts API gets 403 `relay_payout_not_allowed`. Validate errors: 422 `recipient_not_found`, `recipient_not_registered`, `channel_partner_not_found` or `b2c_not_allowed`; 502 `gateway_error` when EcoCash can’t be reached.

### Transfer (`tr_`)

Params: **`amount`** (must cover the fee plus tax), **`currency`**, **`destination`** (same shape as a payout), `application_fee_amount` (≥ 0, default 0), `description`. Response adds `net_amount{value,currency}` (what the recipient gets), `status` (`pending`, `succeeded`, `failed`), `destination_details`, `failure_code` and `failure_message`. `metadata` is always null for now. Balance is `{object:"balance", livemode, balances:[{provider, currency, available, pending, reserved}]}`.

`net_amount` depends on the project’s fee setting. Platform pays (the default): it equals `amount`. Recipient pays: `amount` minus fee and tax. Split: `amount` minus half. Your available funds must cover the recipient’s share, the fee and tax, and `application_fee_amount`. Balance pool values are integers in minor units, and `provider` is lowercase (`ecocash`); funds collected on a provider pay out on the same provider. Create errors include `insufficient_funds`, `parameter_invalid` (amount below the fee), `provider_not_supported`, `relay_not_enabled` and `channel_partner_not_found`. Validate reports an unreachable EcoCash as **422** `gateway_error` with type `api_error`, unlike payouts’ 502.

### Reversal (`rev_`)

Params: exactly one of `payout` (`po_`) or `transfer` (`tr_`), plus an optional `reason`. Response: `amount` (the full payout amount, or the transfer’s `net_amount`), `payout` or `transfer`, `status` (`processing`, `succeeded`, `failed`), `reason`, `reversal_details.mobile_money{brand, original_reference, reference, customer_number, customer_name, network}`. A Relay commission is reversed too. The original payout fee isn’t refunded.

### Test values

| Flow | Number | Result |
| --- | --- | --- |
| Charge, EcoCash | 771111111 / 771111112 | Succeeds in about 8 s / 30 s |
| Charge, EcoCash | 771111113 / 771111114 | Fails in about 8 s / times out with no callback |
| Charge, OneMoney | 713111111 / 713111112 / 713111113 | Succeeds 8 s / succeeds 30 s / fails 8 s |
| Charge, O’mari | Any mobile number, OTP `123456` | Succeeds |
| Charge, O’mari | Any other OTP | `incorrect_otp`; the charge stays open |
| Charge, O’mari | No OTP for 3 minutes | Fails with `otp_expired` |
| Charge, O’mari | A number ending in 9999, such as 771119999 | Fails with `invalid_payment_info` |
| Charge, InnBucks | Total ending in .13, such as 5.13 | Fails with `payment_code_expired` after about 1 minute |
| Charge, InnBucks | Total ending in .09, such as 5.09 | Fails with `provider_unavailable` straight away |
| Charge, InnBucks | Any other total | Succeeds in about 30 s |
| Payout or transfer, EcoCash | 772111111 / 772111112 | Succeeds (John Doe / Jane Smith) |
| Payout or transfer, EcoCash | 772111113 / 772111114 / 772111115 / 772111116 | Insufficient balance (Relay page: can’t receive funds) / timeout / number doesn’t exist / unregistered |

The O’mari and InnBucks values are documented only. InnBucks has no test numbers: the total the customer pays, fees included, picks the result, and any mobile number works. In test mode the payment code pays itself. Cards can’t be tested, because they run only in live mode.

### Live findings (test mode, 2026-12-19)

From the first run of the 2.4 suite (`scripts/live.sh`):

- **Status flow.** EcoCash (`771111111`) and OneMoney (`713111111`) succeeded in about 14 s. Create with `confirm=true` returns `requires_authorization`. Confirm returns `processing`, as documented.
- **Failures.** `771111113` ends `failed`, but `Get` shows an empty `failure_code` and `failure_reason`, even 10 s later. The `charge.failed` webhook carries `failure_code: "payment_failed"` and a null `failure_reason`. For now, read failure details from the webhook.
- **Idempotency replay.** It returns the identical body and the **same** `X-Request-Id`, with no replay header.
- **Not found.** `GET /charges/ch_doesnotexist…` returns 404 `resource_missing` (`invalid_request_error`).
- **Paging.** `first=1`, then `after=<end_cursor>`, reaches page 2 with `has_previous_page: true` and `has_next_page: true`.
- **Unknown filters.** These return 200 with an empty list, as above.
- **Strict decode.** Live charge and list bodies have no field our types lack.
- **Providers.** InnBucks and O'mari return 422 `invalid_payment_method` on the test project, so their flows are untested. Neither the spec nor the dashboard shows a self-serve switch; the error says "isn't available on your account yet", and approvals go through team@payonify.com.
- **Webhooks.** Five deliveries arrived (4 `charge.succeeded`, 1 `charge.failed`), each with a `Payonify-Signature` header. The envelope keys are `id`, `object`, `type`, `created`, `livemode` and `data`.

### Live findings, Section 4 (test mode, 2026-12-21)

From the Section 4 run of `scripts/live.sh`: 21 tests passed, and InnBucks and O'mari were skipped (still not enabled).

- **Refunds.**
  - A refund of a 100 USD-cent EcoCash charge came back as **102**: what the customer paid, fee included.
  - It started `processing` and was `succeeded` within about 2.3 s.
  - The charge's `refund_reference` then held the refund ID.
  - A second refund with a fresh key got 422 `charge_already_refunded`. A charge that collected nothing got `charge_invalid_state`.
  - Two real `refund.succeeded` webhooks decode strictly into `Refund`, with `refund_details` present.
- **`failure_code` on `Charges.Get` is now set.** A failed EcoCash charge (`771111113`) showed `payment_failed` both on first sight and 10 s later; on 2026-12-19 it was empty. The open question is closed for now.
- **Checkout sessions.**
  - Create, Get, Expire and List behave as documented.
  - The success URL's `{CHECKOUT_SESSION_ID}` is replaced.
  - A second Expire is 422 `checkout_session_already_expired`.
  - Without `expand`, the create response has **no `line_items` key at all**.
  - After the session expired, its charge was still `requires_payment_method` (not `cancelled`).
- **No 404 straight after create.** In 3 probes, raw GETs straight after create succeeded at once (the first 200 at 400 to 1,400 ms, which is just the request's own latency). The SDK's 10 s retry stays as a cheap safety net, because SPEC's "saved in the background" note comes from Payonify's docs.
- **A validation 422 can carry `"message":{}`, an object instead of a string.** Example: a checkout create with a 1-character line-item name got `{"error":{"code":"parameter_invalid","message":{},"type":"invalid_request_error","param":"line_items",…}}`. The SDK first treated that body as unreadable and lost the code. It now decodes a non-string `message` as `""`, so `IsCode` and `IsInvalidParam` still work.
- **Array params aren't indexed.** In the same 422, `param` was just `line_items`, not `line_items[1].name`. The SDK's own validation, which runs first, names the item (`line_items[1].name`).

### Live findings, Section 5 (test mode, 2026-12-21)

- **B2C isn't enabled on the test project.** Every payout, transfer and reversal call was refused with 403 `payment_type_not_allowed` at `payment_type`: "This project is not authorized for B2C (Business to Customer) transactions."
  - That includes the read-only `GET /transfers/balance` and `GET /reversals/{id}`.
  - So the project kind (standard or Relay) can't be told, and **none of the Section 5 calls is proven live yet**. The 10 Section 5 live tests skip with a note.
  - Ask team@payonify.com to enable B2C, then re-run `scripts/live.sh`.
- **A repeat refund isn't always refused.** With the first refund still `processing`, a second `Refunds.Create` for the same charge with a fresh key was answered:
  - with a 2xx in one run;
  - with 422 `charge_already_refunded` in two others.

  A read-only list afterwards showed exactly one refund per charge, so no second refund was made. The `Refunds.Create` doc now says not to treat a 2xx on a repeat as a new refund. `TestLiveRefundTwice` fails only if a different refund ID comes back.
- **Captures:** 26 of 26 real deliveries verify (17 `charge.succeeded`, 4 `charge.failed`, 5 `refund.succeeded`).

### Live findings, Section 6 (test mode, 2026-12-21)

The three read-only `All()` tests ran filtered to charges created up to yesterday (UTC+2).
- **`All()` follows cursors correctly.** At 2 per page it gave the same 6 charges, in the same order, as one `List` page of 6.
- **The last page is a clean end.** A walk at 3 per page reached its last page through two cursors: 2 items, `has_next_page: false`, `has_previous_page: true`, and a non-null `end_cursor`. A single last page is the same, apart from `has_previous_page: false`. `All()` gave the same 8 charges with no error.
- **Refunds and checkout sessions** had no items up to yesterday, so only their empty walk is proven live.
- **Payouts, transfers and reversals:** `All()` gets 403 `payment_type_not_allowed` on the first page (B2C is off), and the tests skip.

### Live findings (test mode, 2026-12-22)

`scripts/live.sh`: 24 tests passed, none failed, and 12 were skipped (B2C, InnBucks and O'mari are still not enabled).

- **`end_date` leaves its day out.** The filtering page and the OpenAPI file say it is included. With `end_date=2026-12-21`, `Refunds` gave no items although 5 refunds were created that day (UTC+2), and `Charges` gave only the 8 from earlier days. So a range that starts and ends on the same day is probably always empty. The SDK sends the date unchanged: adding a day would return too much if Payonify fixes this. Not checked for payouts, transfers and reversals.
- **A repeat refund** was refused with 422 `charge_already_refunded`, as in most earlier runs.
- **Captures:** 35 of 35 real deliveries verify (23 `charge.succeeded`, 5 `charge.failed`, 7 `refund.succeeded`).

## Webhooks

Payonify sends 13 event types to your project’s webhook URL, signed with HMAC-SHA256. For every `async` call in the catalogue, the webhook is the only source of the final status.

| Resource | Events | Notes |
| --- | --- | --- |
| Charge | `charge.succeeded`, `charge.failed`, `charge.requires_action` | `requires_action` = status `requires_authorization`. A wrong O’mari OTP fires it again |
| Checkout | `checkout.succeeded`, `checkout.failed` | A `failed` can be followed by a `succeeded` for the same session: the latest event wins |
| Refund | `refund.succeeded`, `refund.failed` |  |
| Payout | `payout.succeeded`, `payout.failed` | The object’s status is `paid`, not `succeeded` |
| Transfer | `transfer.succeeded`, `transfer.failed` |  |
| Reversal | `reversal.succeeded`, `reversal.failed` |  |

The envelope is `{id: "evt_…", type, object: "event", created, livemode, data: {object: <resource>}}`.

Payonify documents two shapes for a checkout event’s `data.object`, and no real one has been seen:

- The webhooks page (read 2026-12-22) shows `status: "succeeded"`, `checkout_status: "complete"`, `paid`, `amount{value,currency}`, `payment_method`, `payment_link`, `collected_information` and `metadata`, and says it leaves out fields that are the same as for any checkout.
- The hosted checkout guide’s handler reads `session.payment_status`, as on the API’s session object.

The SDK reads both into `CheckoutSession` with the meanings `Checkout.Sessions.Get` gives: with `checkout_status`, `status` is the payment status; `amount` fills `amount_total` and `currency` when they are absent.

Verification, exactly as documented:

1. Read the `Payonify-Signature` header: `t=<ts>, v1=<hex>`. Split on `,`, trim spaces, then split each part on `=`.
2. `t` is a Unix timestamp in **nanoseconds**. Keep the raw string for signing.
3. Signed payload = `t + "." + rawBody`, using the raw bytes and never re-encoded JSON.
4. Compute HMAC-SHA256 with the `whsec_…` secret, hex-encode it, and compare to `v1` with `hmac.Equal`.
5. Reject if `now − t/1e9` is over the tolerance (5 minutes recommended). The SDK checks both directions, `|now − t| ≤ tolerance`, because clocks drift either way (see below).

**Checked live on 2026-12-19** against 6 real deliveries (5 `charge.succeeded`/`charge.failed`, plus one more `charge.failed`):
- The HMAC key is the **whole** `whsec_…` string, prefix included. Neither the part after `whsec_` nor its base64 decoding matches.
- `t` has 19 digits, so it is nanoseconds.
- The signed payload is `t + "." + rawBody`.
- Each header carries one `v1`.
- **Clock skew:** `t` was about 4 s *ahead* of the receiver's clock, because the local WSL clock ran 4 s behind both Payonify's and Cloudflare's `Date` headers. The tolerance check must therefore allow skew both ways, `|now − t| ≤ tolerance`, not only a `t` in the past.

**No schema in the OpenAPI file.** `api/openapi.yaml` describes webhooks only in prose; it has no event or envelope schema. The SDK’s `Event` type is checked against hand-written fixtures and the 6 real captures instead. All 6 captured `data.object` values decode strictly into `Charge` (2026-12-20). In both the envelope and the object, `created` is Unix seconds (10 digits), unlike the signature’s nanosecond `t`. `livemode` is the string `"false"`, and the object’s `payment_method` is a string (`"mobile_money"`).

Delivery: you must return a 2xx within **3 s**. A 4xx is never retried, including the 400 you return for a bad signature. 3xx, 5xx, timeouts and connection failures are retried, for up to 10 attempts over about 20 minutes, each with a fresh `t`. Duplicates happen, so deduplicate on event `id`. Webhooks don’t count toward the rate limit.

## Go SDK: thoughts and suggestions

We recommend one package with no dependencies, one service per resource, and two things the Node SDK lacks: built-in webhook verification and safe auto-pagination. Go 1.23+ so lists can return `iter.Seq2`.

```
payonify-go/
  client.go        Client, New(pk, sk, ...Option), options
  transport.go     do(): auth, JSON, idempotency, retries, request ID
  error.go         *Error, error codes as consts, helpers
  types.go         Currency, Amount, Bool (livemode), Date, Metadata
  list.go          generic List[T], Page, iterator
  charge.go  checkout.go  refund.go
  payout.go  transfer.go  reversal.go
  webhook/         Verify, ConstructEvent, typed Event
  payonifytest/    test numbers, fake server for users' tests
```

| Decision | Choice | Why |
| --- | --- | --- |
| Client | `payonify.New(pk, sk, opts...)` with `c.Charges.Create(ctx, &ChargeParams{...})` | Mirrors the Node SDK’s resource layout, so the docs map 1:1 |
| HTTP | Accept a caller `*http.Client`; default 30 s per attempt | Matches the server’s 30 s timeout; lets users plug in proxies and tracing |
| Idempotency | Auto-generate a UUIDv4 (`crypto/rand`) for every POST; `WithIdempotencyKey` overrides it; the same key is reused on every retry | Makes POST retries safe. Keys never expire, so never reuse one across distinct operations |
| Retries | Default 2. GETs: always. POSTs: always, since they always carry a key. Retry on network errors, 429, 500, 502, 503, 504. Honour `Retry-After`; otherwise backoff 1 s, 2 s, 4 s with jitter | The docs’ advice plus the Node SDK’s policy |
| Errors | One `*payonify.Error{HTTPStatus, Type, Code, Message, Param, DocURL, RequestID}`. Code consts such as `ErrCodeInsufficientFunds`. `errors.As` plus `IsCode(err, code)` | Go favours one inspectable type over a class hierarchy |
| Money | Request `Amount int64` + `Currency`; response `Amount{Value int64; Currency}`. No floats anywhere | The API is asymmetric; hiding it would mislead |
| Enums | Typed string consts per resource status; unknown values decode without error | The docs’ enums disagree across pages, so new values must not break decoding |
| `livemode` | `Bool` type that unmarshals `"true"`, `true`, `"false"` and `false` | Documented as a string; the webhook examples agree |
| Optional fields | Request structs use `omitempty`. Nullable response strings are plain `string` (`null` decodes to `""`); pointers only where absence means something, such as `cancelled_at` (`*Timestamp`) and nested objects | Settled 2026-12-19: for these strings null and empty mean the same, and pointers make every read clumsy |
| Payment method | `PaymentMethod{MobileMoney: &MobileMoney{EcoCash: &Wallet{MobileNumber}}}` plus helpers like `payonify.EcoCash("772111111")` | Nested shape from the docs; the helpers keep call sites short |
| Client-side checks | Validate before sending: date format, page size 1–100, metadata ≤ 5 keys, description/descriptor lengths, reversal exactly-one-of, `first` xor `last` | The API answers bad filter values with 200 and an empty list (seen live), so a typo reads as "no charges" |
| Dates | `List` params take `time.Time` and format it as `YYYY-MM-DD` in Africa/Harare (fixed UTC+2) | The docs read filter dates as UTC+2 |
| Pagination | `Charges.List` returns one page; `Charges.All(ctx, params)` returns `iter.Seq2[*Charge, error]`. Stop with `ErrBrokenCursor` if `has_next_page` is true but `end_cursor` is null | The docs’ own examples show that state; following it naively would loop forever |
| Path IDs | `url.PathEscape` and an empty-ID check; `Transfers.Get` rejects `"balance"` | Avoids hitting the balance route by accident |
| Webhooks | Built in Section 3 (2026-12-20): `webhook.Verify(body, header, secret, opts...)` and `webhook.ConstructEvent(...)` returning `*Event`; `ev.Charge()`, `ev.Refund()`, `ev.CheckoutSession()`, `ev.Payout()`, `ev.Transfer()` and `ev.Reversal()` decode `data.object`; `ev.RawObject()` covers any other type. Tolerance is `WithTolerance`, 1 s to 1 h, default 5 min, and can’t be switched off | Encodes the nanosecond timestamp and raw-body rules once, correctly |
| Response metadata | Every result exposes `LastResponse` with the status, headers and `x-request-id` | Support asks for the request ID |
| Testing | `httptest` fixtures copied from the doc examples, a table test per endpoint, an opt-in integration suite gated on `PAYONIFY_TEST_SK` | Runs offline in CI; live tests use only test keys |
| Versioning | Start at v0.1.0, module `github.com/<you>/payonify-go`, document that minor releases may break before 1.0 | Same policy as the official SDKs |

The OpenAPI file adds these:

- **Spec in the repo.** Keep it at `api/openapi.yaml` and use it to drive contract tests: every schema field must exist on the matching Go struct. Write the types by hand anyway, since 3.1’s `type: [string, "null"]` unions produce poor generated Go.
- **Provider helpers.** `EcoCash(n)`, `OneMoney(n)`, `InnBucks()` / `InnBucksWithNumber(n)`, `Omari(n)` and `OmariOTP(otp, ref)` build `PaymentMethod` values, so callers never hand-nest maps.
- **Phone normalisation.** `payonify.LocalNumber("+263 77 211 1111")` returns `"772111111"`, because charges want the local form and payouts accept all three forms.
- **Read-after-create.** `Checkout.Sessions.Get` retries a 404 for up to about 2 s when the session was created by this client moments earlier. Anywhere else, a 404 is final.
- **ID checks.** Reject IDs whose prefix doesn’t match the resource (`ch_`, `cs_`, `re_`, `po_`, `tr_`, `rev_`) before sending. The server answers a wrong prefix with a generic 422.
- **Error codes as an open set.** Two codes cover the same not-found case: `resource_missing` on charges, refunds, checkout and payouts, and `not_found` on transfers and reversals. List validation uses `parameter_invalid` or `invalid_param`. Provide `payonify.IsNotFound(err)` and `IsInvalidParam(err)` rather than making callers match strings.
- **Status codes.** Accept any 2xx: creates return 200 for charges, refunds and checkout, and 201 for payouts, transfers and reversals.

Build order: transport + errors + types → charges (the full lifecycle) → webhook → refunds and checkout → payouts, transfers, reversals → iterators → `payonifytest`.

## Open questions

The OpenAPI file closed the schema gaps: payment-method shapes, the O’mari OTP field, line items, the `cs_` prefix, result ordering and error statuses. What remains is behaviour neither source pins down, and disagreements between them. Each item needs a test-mode check or an answer from team@payonify.com.

- [ ] O'mari confirm with an OTP: the schema marks `omari.mobile_number` required, but the confirm example sends only `otp`. The SDK follows the example. Not checked yet: O'mari isn't enabled on the test project (422 `invalid_payment_method`).
- [x] Unknown `status` or `currency` filter: 200 with an empty list, no 422 (live, 2026-12-19). The SDK refuses unknown values.
- [x] Is `failure_code` ever set on `Charges.Get`? On 2026-12-19 it stayed `""` even 10 s after `failed`. On 2026-12-21 it was `payment_failed` on first sight, so Payonify seems to have fixed it. The webhook carries it too.
- [ ] Enable B2C on the test project so that payouts, transfers and reversals can be tested live. Is the project standard or Relay? Ask team@payonify.com.
- [ ] A repeat refund with a fresh key was answered once with a 2xx and twice with 422 `charge_already_refunded`. Which is intended, and does the 2xx return the existing refund? Ask team@payonify.com.
- [ ] Is `end_date` meant to include its day? It is documented as inclusive, but leaves the day out (live, 2026-12-22). Ask team@payonify.com.
- [ ] Why does a validation 422 sometimes send `"message":{}` instead of a string (seen 2026-12-21 on checkout create)? Ask team@payonify.com. The SDK tolerates it.
- [ ] Why the publishable key travels with the secret on server calls, and which calls a publishable key alone may make (`client_secret` is “for the frontend”, but no client endpoint is documented).
- [x] The rate-limit error: 429, type `rate_limit_error`, code `rate_limit_exceeded`, with `Retry-After` for the per-minute limit (rate limits page, 2026-12-22).
- [ ] `idempotency_error` is on the errors page but not in the spec’s error-type enum. What answers a repeated key with different parameters? The idempotency page says the first response comes back; the Node SDK 0.3.0 expects a 409. Untested.
- [ ] Which shape does a real `checkout.succeeded` or `checkout.failed` have? The webhooks page and the hosted checkout guide differ; the SDK reads both.
- [x] The pagination examples still show `has_next_page: true` with `end_cursor: null`. Bug, or a real last-page state? **Not seen live (2026-12-21):** a last page reached through two cursors has `has_next_page: false`, `has_previous_page: true` and a non-null `end_cursor`. `All()` still guards against the documented state with `ErrBrokenCursor`.
- [ ] Idempotency scope: the idempotency page says a key is tied to the API key, the OpenAPI file says the project. The SDK’s docs keep the stricter one, the project. It matters when a project rotates keys.
- [ ] Unreachable EcoCash: payouts validate returns 502 `gateway_error`, transfers validate returns 422 with type `api_error`. Which is intended?
- [ ] Charge list filter omits `processing`. Does `processing` ever persist, or is it only in the confirm response?
- [ ] Charge test numbers conflict: Get Started uses `7711111xx`, while the spec examples use `772111111` (the payout range).
- [ ] `internal_error` (charges, refunds) vs `internal_server_error` (transfers, reversals): two codes or a typo?
- [ ] Whether `livemode` will become a real boolean. The SDK tolerates both.
- [ ] Can one checkout session produce more than one charge? `checkout.failed` can be followed by `checkout.succeeded` for the same session, yet a session has a single `charge_reference`. The SDK models one session to one charge until a test-mode run says otherwise.

Out of scope until Payonify ships APIs for them: settlements, payment-link management and bulk payouts.

## Sources

- [OpenAPI 3.1 spec, v1.0.0](https://docs.payonify.com/api/1.0.0/payonify-openapi-spec3.yaml), the authoritative source for schemas
- [API reference](https://docs.payonify.com/api), [Charges](https://docs.payonify.com/api/charges), [Checkout sessions](https://docs.payonify.com/api/checkout-sessions), [Refunds](https://docs.payonify.com/api/refunds), [Payouts API](https://docs.payonify.com/api/payouts), [Transfers](https://docs.payonify.com/api/transfers), [Reversals](https://docs.payonify.com/api/reversals)
- [Authentication](https://docs.payonify.com/authentication), [Errors](https://docs.payonify.com/errors), [Idempotency](https://docs.payonify.com/idempotence), [Pagination](https://docs.payonify.com/pagination), [Filtering](https://docs.payonify.com/filtering), [Rate limits](https://docs.payonify.com/rate-limits), [Webhooks](https://docs.payonify.com/webhooks), [SDKs](https://docs.payonify.com/sdks)
- Guides: [Get started](https://docs.payonify.com/get-started), [Payouts](https://docs.payonify.com/payouts), [Relay](https://docs.payonify.com/relay), [Checkout](https://docs.payonify.com/checkouts), [Payment links](https://docs.payonify.com/payment-links), [Settlements](https://docs.payonify.com/settlements)
- [payonify-node](https://github.com/payonify/payonify-node), the official Node SDK, used as a cross-check
