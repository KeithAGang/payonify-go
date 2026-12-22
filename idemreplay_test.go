package payonify

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Payonify saves the first answer for each key and sends it again, whatever the next request says.
func TestReusedKeyReturnsTheSavedAnswer(t *testing.T) {
	var mu sync.Mutex
	saved := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status := "requires_confirmation"
		if strings.HasSuffix(r.URL.Path, "/confirm") {
			status = "requires_authorization"
		}
		key := r.Header.Get("Idempotency-Key")
		mu.Lock()
		defer mu.Unlock()
		if _, seen := saved[key]; !seen {
			saved[key] = `{"id":"ch_1","object":"charge","status":"` + status + `"}`
		}
		_, _ = io.WriteString(w, saved[key])
	}))
	defer srv.Close()
	c := testClient(t, WithBaseURL(srv.URL))

	for _, tc := range []struct {
		name, create, confirm string
		want                  ChargeStatus
	}{
		{"one key for both", "order-1042", "order-1042", ChargeStatusRequiresConfirmation},
		{"a key each", "order-1043/charge/1", "order-1043/confirm/1", ChargeStatusRequiresAuthorization},
	} {
		ch, err := c.Charges.Create(context.Background(), &ChargeCreateParams{Amount: 100, Currency: CurrencyUSD, Source: SourcePOS},
			WithIdempotencyKey(tc.create))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		got, err := c.Charges.Confirm(context.Background(), ch.ID, &ChargeConfirmParams{PaymentMethod: EcoCash("0771 111 111")},
			WithIdempotencyKey(tc.confirm))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got.Status != tc.want {
			t.Errorf("%s: status = %q, want %q", tc.name, got.Status, tc.want)
		}
	}
}
