package webhook_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KeithAGang/payonify-go/webhook"
)

const exampleSecret = "whsec_example_not_a_real_secret"

const exampleBody = `{"id":"evt_example_1","type":"charge.succeeded","object":"event","created":1797708483,"livemode":"false",` +
	`"data":{"object":{"id":"ch_example_1","object":"charge","status":"succeeded","amount":{"value":100,"currency":"usd"}}}}`

// signedRequest builds a delivery the way Payonify signs it: t is the Unix time in
// nanoseconds, and v1 is the hex HMAC-SHA256 of "<t>.<body>" under the secret.
// This is how Payonify signs; your tests can do the same.
func signedRequest(body []byte, secret string) *http.Request {
	t := strconv.FormatInt(time.Now().UnixNano(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(t + "."))
	mac.Write(body)
	r := httptest.NewRequest("POST", "/hook", strings.NewReader(string(body)))
	r.Header.Set(webhook.SignatureHeader, "t="+t+", v1="+hex.EncodeToString(mac.Sum(nil)))
	return r
}

// Verify checks a delivery against the raw body. The body must be the bytes as received.
func ExampleVerify() {
	body := []byte(exampleBody)
	r := signedRequest(body, exampleSecret)
	header := r.Header.Get(webhook.SignatureHeader)

	if err := webhook.Verify(body, header, exampleSecret); err == nil {
		fmt.Println("ok")
	}
	err := webhook.Verify(body, header, "whsec_some_other_secret")
	fmt.Println(errors.Is(err, webhook.ErrSignatureMismatch))
	// Output:
	// ok
	// true
}

// handler is a correct receiver: raw body with a size cap, 400 only for a delivery that isn't genuine,
// deduplication on the event id, 5xx for any problem on your side, and a quick 2xx.
func handler(secret string, seen *sync.Map) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		ev, err := webhook.ConstructEvent(body, r.Header.Get(webhook.SignatureHeader), secret)
		if err != nil {
			if errors.Is(err, webhook.ErrMalformedHeader) || errors.Is(err, webhook.ErrSignatureMismatch) {
				// Payonify never retries a 4xx, so 400 is only for a delivery that isn't genuine.
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusInternalServerError) // a bad secret, a wrong clock or a bug: let Payonify retry
			return
		}
		// Deduplicate on the event id. In production this is a unique key in your database,
		// written in the same transaction as your own update, so it can't race.
		if _, dup := seen.Load(ev.ID); dup {
			w.WriteHeader(http.StatusOK)
			return
		}
		switch ev.Type {
		case webhook.EventChargeSucceeded:
			ch, err := ev.Charge()
			if err != nil {
				// Not marked as seen, so Payonify's retry gets processed.
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			fmt.Println("paid", ch.ID)
		}
		// Mark the event as seen only once your work has succeeded.
		seen.Store(ev.ID, true)
		// Answer within 3 s: queue slow work instead of doing it here.
		w.WriteHeader(http.StatusOK)
	}
}

func ExampleConstructEvent() {
	var seen sync.Map
	h := handler(exampleSecret, &seen)
	body := []byte(exampleBody)

	send := func(secret string) int {
		w := httptest.NewRecorder()
		h(w, signedRequest(body, secret))
		return w.Code
	}
	fmt.Println(send(exampleSecret))                      // first delivery
	fmt.Println(send(exampleSecret))                      // duplicate, ignored
	fmt.Println(send("whsec_signed_with_another_secret")) // bad signature

	// An unset secret is a problem on your side, so the delivery gets 500 and Payonify retries it.
	w := httptest.NewRecorder()
	handler("", &seen)(w, signedRequest(body, exampleSecret))
	fmt.Println(w.Code)

	// A genuine event your code can't process gets 500 and is not marked as seen,
	// so Payonify's retry is processed again rather than skipped.
	broken := []byte(strings.Replace(exampleBody, `"evt_example_1"`, `"evt_example_2"`, 1))
	broken = []byte(strings.Replace(string(broken), `"value":100`, `"value":"oops"`, 1))
	for range 2 {
		w := httptest.NewRecorder()
		h(w, signedRequest(broken, exampleSecret))
		fmt.Println(w.Code)
	}
	// Output:
	// paid ch_example_1
	// 200
	// 200
	// 400
	// 500
	// 500
	// 500
}
