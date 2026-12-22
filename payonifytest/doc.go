// Package payonifytest helps you test code that uses payonify-go. It is for tests only: never import
// it in production code.
//
// It fakes nothing more than HTTP answers. A [Server] replies with what you script, in order, and
// enforces no Payonify rules: it doesn't check amounts, keys, states or IDs. A test that passes here
// proves your code handles the answers you scripted, not that Payonify would give them.
//
// # Testing code that calls Payonify
//
// Script the replies, point a client at the server, run your code, then check what was sent:
//
//	func TestCheckout(t *testing.T) {
//		srv := payonifytest.NewServer(t)
//		srv.On("POST", "/v1/charges").Reply(201, &payonify.Charge{ID: "ch_1", Status: payonify.ChargeStatusRequiresAuthorization})
//		c := srv.Client()
//
//		ch, err := c.Charges.Create(ctx, &payonify.ChargeCreateParams{
//			Amount: 100, Currency: payonify.CurrencyUSD, Source: payonify.SourceWeb,
//			PaymentMethod: payonify.EcoCash(payonifytest.EcoCashChargeSucceeds), Confirm: true,
//		})
//		// ... check err and ch ...
//
//		reqs := srv.Requests() // what your code sent
//		// ... check reqs[0].Method, reqs[0].Body, reqs[0].IdempotencyKey ...
//	}
//
// A request with no scripted reply gets a 501 with code payonifytest_unscripted, and the test fails. A
// scripted reply that is never used fails the test at cleanup. The client from [Server.Client] doesn't
// retry; pass payonify.WithMaxRetries to change that.
//
// # Testing your webhook handler
//
// Build an event, sign it, and send it through your handler:
//
//	func TestWebhook(t *testing.T) {
//		body := payonifytest.EventBody("charge.succeeded", &payonify.Charge{ID: "ch_1", Status: payonify.ChargeStatusSucceeded})
//		req := payonifytest.NewWebhookRequest(t, "whsec_test", body)
//		rec := httptest.NewRecorder()
//		handler.ServeHTTP(rec, req) // your handler calls webhook.ConstructEvent with "whsec_test"
//		// ... check rec.Code ...
//	}
//
// # Test numbers
//
// The constants in this package name the phone numbers, the O'mari code and the InnBucks totals that
// Payonify's test mode treats specially, such as [EcoCashChargeSucceeds]. Use them instead of magic
// values.
package payonifytest
