# payonify-go

An unofficial Go SDK for the [Payonify](https://docs.payonify.com) payments API. It takes payments in Zimbabwe through EcoCash, OneMoney, InnBucks, O'mari and cards, and pays out to EcoCash.

> **Status: pre-release (v0), not yet tagged.** Written mostly by AI and [not yet fully reviewed by a person](#how-this-was-built). All 24 endpoints and all 13 webhook events are implemented, but several haven't been proven against the real API. Read [Limitations](#limitations) before you use this with real money. The API may change in any release before v1.0.0.

- Charges, refunds, checkout sessions, payouts, Relay transfers and reversals
- Webhook signature checks and typed events
- Safe retries: every POST carries an idempotency key
- Errors that say what is wrong and how to fix it
- A fake server and signed webhooks for your own tests
- Standard library only, no dependencies

**Know Go and Payonify, or have a Payonify project with payouts, InnBucks or O'mari enabled? [Your help would make a real difference.](#help-wanted)**

## Install

You need Go 1.26 or newer, the oldest release the Go team still supports.

```
go get github.com/KeithAGang/payonify-go
```

## Before your first call

1. Get your test keys (`pk_test_…` and `sk_test_…`) from the Payonify dashboard.
2. **Set a webhook URL on your Payonify project.** Without one, Payonify refuses every request with a 422 `invalid_webhook`.
3. Load the keys from the environment. Never put them in source code.

## Take a payment

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/KeithAGang/payonify-go"
)

func main() {
	c, err := payonify.New(os.Getenv("PAYONIFY_PK"), os.Getenv("PAYONIFY_SK"))
	if err != nil {
		log.Fatal(err)
	}

	ch, err := c.Charges.Create(context.Background(), &payonify.ChargeCreateParams{
		Amount:        1000, // minor units: 1000 is $10.00
		Currency:      payonify.CurrencyUSD,
		Source:        payonify.SourceWeb,
		PaymentMethod: payonify.EcoCash("0771 111 111"), // a test number that succeeds
		Confirm:       true,
	}, payonify.WithIdempotencyKey("order-1042/charge/1"))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(ch.ID, ch.Status) // the status is now requires_authorization
}
```

The charge isn't paid yet: the customer still has to approve it on their phone. The final result arrives as a [webhook](#handle-webhooks).

- **Money is always an `int64` in minor units.** `1000` is $10.00.
- **Phone numbers** can be written as `0771111111`, `+263 77 111 1111` or `771111111`.
- **Other providers:** use `payonify.OneMoney(number)`, `payonify.InnBucks()` or `payonify.Omari(number)`.
- **Cards** go through a checkout session, and only in live mode.

### Don't charge twice

Give every operation its own idempotency key, such as `order-1042/charge/1`. Payonify answers a repeated key with the response it saved the first time, errors included, even if the new request is different. So:

- **You don't know what happened** (`payonify.IsOutcomeUnknown(err)` is true): retry with the **same** key.
- **Payonify refused the request, or the payment failed:** use a **new** key for the next attempt, such as `order-1042/charge/2`.
- **A different operation**, such as confirming that charge: use a different key. With the key that created the charge, you would get the create answer back, and the customer would never be asked to pay.

If the same key keeps returning the same 5xx, look the payment up with `List` or wait for its webhook before you try a new key.

The SDK already reuses one key for the retries inside a single call. Two separate calls without your own key are two payments. If you didn't pass a key and the call failed, the error's `IdempotencyKey` field holds the one that was sent.

## Send the customer to a checkout page

```go
s, err := c.Checkout.Sessions.Create(ctx, &payonify.CheckoutSessionCreateParams{
	LineItems:  []payonify.LineItemParams{{Name: "T-shirt", UnitAmount: 1500, Quantity: 2}},
	Currency:   payonify.CurrencyUSD,
	SuccessURL: "https://shop.example/thanks?session={CHECKOUT_SESSION_ID}",
	CancelURL:  "https://shop.example/cart",
}, payonify.WithIdempotencyKey("order-1042/checkout/1"))
if err != nil {
	return err
}
fmt.Println(s.URL) // redirect the customer here
```

## Handle webhooks

`ConstructEvent` checks the signature and the age of a delivery before it decodes anything.

```go
func handleWebhook(w http.ResponseWriter, r *http.Request) {
	// The signature covers the raw bytes, so don't decode and re-encode the body.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	ev, err := webhook.ConstructEvent(body, r.Header.Get(webhook.SignatureHeader), os.Getenv("PAYONIFY_WEBHOOK_SECRET"))
	if err != nil {
		log.Print(err)
		if errors.Is(err, webhook.ErrMalformedHeader) || errors.Is(err, webhook.ErrSignatureMismatch) {
			w.WriteHeader(http.StatusBadRequest) // not a genuine delivery
			return
		}
		w.WriteHeader(http.StatusInternalServerError) // a problem on our side: Payonify will retry
		return
	}

	switch ev.Type {
	case webhook.EventChargeSucceeded:
		ch, err := ev.Charge()
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		// Payonify can deliver the same event twice, so record ev.ID with your own update.
		if err := markPaid(ev.ID, ch.ID); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}
```

Answer within 3 seconds, and queue any slow work. Payonify never retries a 4xx, so return 400 only for a delivery that isn't genuine, and a 5xx for any problem on your side. Watch your logs for signature mismatches: using the wrong secret looks exactly the same as a forged delivery.

## List and page

`All` fetches the next page only when the loop needs it.

```go
params := &payonify.ChargeListParams{
	Status:    payonify.ChargeStatusSucceeded,
	StartDate: payonify.DateOf(time.Now().AddDate(0, 0, -7)),
}
for ch, err := range c.Charges.All(ctx, params) {
	if err != nil {
		return err
	}
	fmt.Println(ch.ID, ch.Amount.Value, ch.Amount.Currency)
}
```

Refunds, checkout sessions, payouts, transfers and reversals work the same way. Use `List` to fetch one page yourself.

## Refunds

```go
re, err := c.Refunds.Create(ctx, &payonify.RefundCreateParams{Charge: "ch_123", Reason: "duplicate order"})
if err != nil {
	return err
}
fmt.Println(re.ID, re.Status, re.Amount.Value)
```

A refund returns everything the customer paid, fee included, so it can be more than the charge.

Only EcoCash and O'mari payments can be refunded through the API. OneMoney, InnBucks and card payments get `refund_not_supported`; contact Payonify support to return one of those.

## Payouts

> Payouts, transfers and reversals have never succeeded against the real API. See [Limitations](#limitations).

```go
dest := payonify.EcoCashDestination("0772 111 111")
who, err := c.Payouts.ValidateRecipient(ctx, dest)
if err != nil {
	return err
}
fmt.Println(who.Recipient.FirstName, who.Recipient.LastName) // check that this is the right person

p, err := c.Payouts.Create(ctx, &payonify.PayoutCreateParams{
	Amount:      5000,
	Currency:    payonify.CurrencyUSD,
	Description: "Monthly salary",
	Destination: dest,
}, payonify.WithIdempotencyKey("payout-7731/1"))
if err != nil {
	return err
}
fmt.Println(p.ID, p.Status)
```

## Errors

Print an error normally for one line, or with `%+v` for the full report:

```go
if e, ok := errors.AsType[*payonify.Error](err); ok {
	if payonify.IsCode(e, payonify.CodeInsufficientFunds) {
		return errTopUp
	}
	log.Printf("%+v", e)
}
```

| Type | Meaning |
| --- | --- |
| `*ConfigError` | `New` was given bad keys or a bad option |
| `*ValidationError` | The request is wrong. Nothing was sent. |
| `*Error` | Payonify answered with an error. Usually it refused the request, but after a 5xx or a lost attempt the payment may still have gone through: check `payonify.IsOutcomeUnknown(err)`. |
| `*TransportError` | The network failed. **The payment may still have gone through**, so retry with the same idempotency key. |
| `*DecodeError` | Payonify's answer arrived but didn't have the expected shape. After a POST, treat it like a `*TransportError`. |
| `*PagingError` | `All` was given a page it can't follow. The items so far are valid. |

`payonify.IsOutcomeUnknown(err)` covers all of these: when it's true, money may have moved, so retry with the same idempotency key.

Your secret key never appears in an error or a log line.

## Test your own code

`payonifytest` gives you a fake Payonify that answers with whatever you script:

```go
func TestCheckout(t *testing.T) {
	srv := payonifytest.NewServer(t)
	srv.On("POST", "/v1/charges").Reply(201, &payonify.Charge{ID: "ch_1", Status: payonify.ChargeStatusRequiresAuthorization})

	if err := takePayment(srv.Client(), "order-1042"); err != nil {
		t.Fatal(err)
	}
	if got := srv.Requests()[0].IdempotencyKey; got != "order-1042/charge/1" {
		t.Errorf("idempotency key = %q", got)
	}
}
```

It can also sign webhooks for your handler (`NewWebhookRequest`), and it names Payonify's test numbers and amounts (`EcoCashChargeSucceeds` and others). It doesn't enforce Payonify's rules, so a passing test shows only that your code handles the answers you scripted.

## Limitations

**What has run against Payonify's test mode.** Nothing has been run with live keys.

| Feature | Test mode |
| --- | --- |
| EcoCash and OneMoney charges | Proven |
| Confirm, cancel, get, list and page charges | Proven |
| EcoCash refunds | Proven |
| Checkout sessions: create, get, list and expire | Proven |
| Webhooks: `charge.succeeded`, `charge.failed`, `refund.succeeded` | Proven on 26 real deliveries |
| A paid checkout and its webhooks | **Not proven** |
| Card payments | **Not proven**: cards run only in live mode |
| InnBucks and O'mari charges | **Not proven**: not enabled on the test project |
| Payouts, transfers, balance and reversals | **Not proven**: every call got a 403, as the test project can't pay out |
| All other webhook events | **Not proven** |

The unproven parts are tested against the [OpenAPI spec](api/openapi.yaml) and made-up responses only.

Payonify documents two shapes for checkout events; the SDK reads both, and neither has been seen live.

**Known gaps in the SDK**

- If a webhook body can't be decoded, the error calls it a "response".

**Where Payonify is unclear**

- The spec contradicts itself on whether confirming an O'mari charge needs the mobile number. The SDK sends only the OTP, as the spec's example does.
- A second refund of the same charge is usually refused, but once it was accepted without creating a new refund. Don't treat a success there as a second refund.
- `Livemode` doesn't say whether a payment is real: Payonify's spec says it describes the API's environment, not your key or the object. Use separate webhook URLs for your test and live projects.

**Not covered:** settlements, payment links and bulk payouts, because Payonify has no public API for them.

## Design choices

- **List filters are closed sets.** Payonify answers an unknown filter value with an empty list, which looks like "no payments". The SDK refuses it instead. Currencies and statuses elsewhere are open, so new values work without an upgrade.
- **`payonify.Bool` instead of `bool`.** Payonify sends `"true"` and `"false"` as strings. The type works in an `if`; elsewhere, use `bool(ch.Paid)`.
- **Retries reuse the same idempotency key.** Lost connections, timeouts, answers cut off midway, 429 and most 5xx are retried, up to 2 times by default. Other refusals, and calls you cancel, aren't. Set `WithMaxRetries(0)` to turn retries off.
- **Redirects are never followed**, because following one could send your keys somewhere else.
- **Plain `http://` works only for localhost, or for a mock server with test keys.** Live keys never leave over plain http.

## How this was built

AI wrote nearly all of the code, tests and docs here, using Anthropic's Claude. I chose what to build, made the main design decisions and approved every run against Payonify. **I haven't read every line myself, and no other person has either.** The first version took five days, from 18 to 22 December 2026. Commits don't carry an AI label, so assume AI wrote any of them.

These checks are there to make up for some of that, but they don't replace a person reading the code:

- [`scripts/check.sh`](scripts/check.sh) runs on every push to `main` and every pull request: tests with the race detector, `go vet`, staticcheck, dead code and known vulnerabilities.
- [`scripts/audit.sh`](scripts/audit.sh) looks for secrets in the whole git history, and for files that don't belong.
- Bugs are planted in the riskier changes to prove that a test catches them.
- Parts of it have run against Payonify's test mode. [Limitations](#limitations) says which.

The weak spot is that AI wrote the tests too, so the code and its tests can share the same wrong idea. [`docs/REVIEW.md`](docs/REVIEW.md) lists what a person has reviewed so far. The repeatable tasks the AI runs here are in [`.claude/skills`](.claude/skills).

## Help wanted

I'm looking for Go developers, especially in Zimbabwe, to try this and review it. The most useful things you can do:

1. **Read one part and tell me what's wrong with it.** Pick a row in [`docs/REVIEW.md`](docs/REVIEW.md); the riskiest come first.
2. **Run the unproven parts.** If your Payonify test project has payouts, Relay transfers, InnBucks or O'mari enabled, run the live tests and tell me what broke.
3. **Pay a test checkout** with mobile money (cards run only in live mode), and check that the webhook decodes.
4. **Is the retry and idempotency handling safe for real money?** Start with [`send.go`](send.go), [`response.go`](response.go) and [`transport.go`](transport.go), then check signatures in [`webhook/verify.go`](webhook/verify.go).
5. **Is `payonify.Bool` annoying in practice?** See [Design choices](#design-choices).
6. **Build something small with it** and tell me where the API is awkward. It's much easier to change before v1.0.0.

**Never put keys, webhook secrets or customer details in an issue or a pull request.**

To run the checks (no Payonify account needed, but it downloads tools):

```
scripts/check.sh
```

You can use AI for your changes too: say so in the pull request, and read what you send.

To run the live tests, put `PAYONIFY_TEST_PK` and `PAYONIFY_TEST_SK` in a `.env` file, set a webhook URL on the project, then run the script below. It creates real test-mode charges and refunds, and refuses live keys.

```
scripts/live.sh
```

## License

MIT. See [LICENSE](LICENSE). This project isn't affiliated with or endorsed by Payonify.
