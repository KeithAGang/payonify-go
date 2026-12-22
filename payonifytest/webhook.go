package payonifytest

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KeithAGang/payonify-go/internal/wire"
)

// signatureHeader is the header Payonify signs deliveries with (webhook.SignatureHeader).
const signatureHeader = "Payonify-Signature"

// SignWebhook returns the Payonify-Signature header value for body, signed with secret at the given
// time: "t=<Unix nanoseconds>, v1=<hex HMAC-SHA256 over t + "." + body>". The whole secret string,
// "whsec_" included, is the key.
func SignWebhook(body []byte, secret string, at time.Time) string {
	t := strconv.FormatInt(at.UnixNano(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(t + "."))
	mac.Write(body)
	return "t=" + t + ", v1=" + hex.EncodeToString(mac.Sum(nil))
}

// NewWebhookRequest returns a POST to "/" with body, a JSON content type and a valid signature made
// now with secret, ready for an http.Handler. It fails the test if secret doesn't start with "whsec_".
func NewWebhookRequest(t testing.TB, secret string, body []byte) *http.Request {
	t.Helper()
	if !strings.HasPrefix(secret, "whsec_") {
		t.Fatalf(`payonifytest: NewWebhookRequest: the secret must start with "whsec_"`)
	}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(signatureHeader, SignWebhook(body, secret, time.Now()))
	return req
}

// EventBody builds the JSON of a webhook event of the given type, with a random evt_test_ ID and
// livemode "false". object is the data.object: a string or []byte is used as is, and anything else is
// encoded as JSON. It panics if object can't be encoded, because it has no *testing.T to fail.
func EventBody(eventType string, object any) []byte {
	obj, err := encodeBody(object)
	if err != nil {
		panic(fmt.Sprintf("payonifytest: EventBody: can't encode the object: %v", err))
	}
	var id [8]byte
	_, _ = rand.Read(id[:])
	if obj == nil {
		obj = []byte("null")
	}
	// Encoding a struct of strings and an int can't fail.
	head, _ := wire.Encode(struct {
		ID       string `json:"id"`
		Object   string `json:"object"`
		Type     string `json:"type"`
		Created  int64  `json:"created"`
		Livemode string `json:"livemode"`
	}{"evt_test_" + hex.EncodeToString(id[:]), "event", eventType, time.Now().Unix(), "false"})
	out := append([]byte(nil), head[:len(head)-1]...)
	out = append(out, `,"data":{"object":`...)
	out = append(out, obj...)
	return append(out, `}}`...)
}

// encodeBody turns a reply or event object into bytes: nil is empty, a string or []byte is raw.
func encodeBody(v any) ([]byte, error) {
	switch b := v.(type) {
	case nil:
		return nil, nil
	case string:
		return []byte(b), nil
	case []byte:
		return b, nil
	}
	return wire.Encode(v)
}
