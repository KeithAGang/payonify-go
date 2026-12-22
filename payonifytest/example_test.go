package payonifytest_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/KeithAGang/payonify-go"
	"github.com/KeithAGang/payonify-go/payonifytest"
	"github.com/KeithAGang/payonify-go/webhook"
)

func ExampleSignWebhook() {
	body := []byte(`{"id":"evt_1"}`)
	header := payonifytest.SignWebhook(body, "whsec_test", time.Now())
	err := webhook.Verify(body, header, "whsec_test")
	fmt.Println("verify error:", err)
	// Output:
	// verify error: <nil>
}

func ExampleEventBody() {
	body := payonifytest.EventBody("charge.succeeded", &payonify.Charge{ID: "ch_1"})
	header := payonifytest.SignWebhook(body, "whsec_test", time.Now())
	ev, err := webhook.ConstructEvent(body, header, "whsec_test")
	if err != nil {
		fmt.Println(err)
		return
	}
	ch, _ := ev.Charge()
	fmt.Println(ev.Type, ch.ID)
	// Output:
	// charge.succeeded ch_1
}

// TestDocServerFlow runs the same code as the server block in doc.go.
func TestDocServerFlow(t *testing.T) {
	srv := payonifytest.NewServer(t)
	srv.On("POST", "/v1/charges").Reply(201, &payonify.Charge{ID: "ch_1", Status: payonify.ChargeStatusRequiresAuthorization})
	c := srv.Client()

	ch, err := c.Charges.Create(context.Background(), &payonify.ChargeCreateParams{
		Amount: 100, Currency: payonify.CurrencyUSD, Source: payonify.SourceWeb,
		PaymentMethod: payonify.EcoCash(payonifytest.EcoCashChargeSucceeds), Confirm: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if ch.ID != "ch_1" {
		t.Errorf("charge ID = %q", ch.ID)
	}
	reqs := srv.Requests()
	if len(reqs) != 1 || reqs[0].Method != "POST" || reqs[0].IdempotencyKey == "" {
		t.Errorf("requests = %+v", reqs)
	}
}

// TestDocWebhookFlow runs the same code as the webhook block in doc.go.
func TestDocWebhookFlow(t *testing.T) {
	const secret = "whsec_test"
	var seen string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ev, err := webhook.ConstructEvent(body, r.Header.Get(webhook.SignatureHeader), secret)
		if err != nil {
			http.Error(w, "bad signature", http.StatusBadRequest)
			return
		}
		ch, err := ev.Charge()
		if err != nil {
			http.Error(w, "bad charge", http.StatusBadRequest)
			return
		}
		seen = ch.ID
		w.WriteHeader(http.StatusOK)
	})

	body := payonifytest.EventBody("charge.succeeded", &payonify.Charge{ID: "ch_1", Status: payonify.ChargeStatusSucceeded})
	req := payonifytest.NewWebhookRequest(t, secret, body)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || seen != "ch_1" {
		t.Errorf("status %d, seen %q", rec.Code, seen)
	}
}
