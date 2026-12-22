package payonifytest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KeithAGang/payonify-go"
	"github.com/KeithAGang/payonify-go/internal/wire"
	"github.com/KeithAGang/payonify-go/webhook"
)

const testSecret = "whsec_testsecret"

func TestSignWebhookVerifies(t *testing.T) {
	body := []byte(`{"a":1}`)
	h := SignWebhook(body, testSecret, time.Now())
	if err := webhook.Verify(body, h, testSecret); err != nil {
		t.Fatalf("Verify: %v", err)
	}
}

func TestSignWebhookGolden(t *testing.T) {
	body := []byte(`{"id":"evt_1"}`)
	at := time.Unix(1_800_000_000, 123)
	ts := strconv.FormatInt(at.UnixNano(), 10)
	mac := hmac.New(sha256.New, []byte(testSecret))
	mac.Write([]byte(ts + "." + string(body)))
	want := "t=" + ts + ", v1=" + hex.EncodeToString(mac.Sum(nil))
	if got := SignWebhook(body, testSecret, at); got != want {
		t.Errorf("SignWebhook = %q, want %q", got, want)
	}
	if ts != "1800000000000000123" {
		t.Errorf("ts = %s", ts)
	}
}

func TestSignWebhookTamperedBodyFails(t *testing.T) {
	h := SignWebhook([]byte(`{"a":1}`), testSecret, time.Now())
	if err := webhook.Verify([]byte(`{"a":2}`), h, testSecret); err == nil {
		t.Fatal("tampered body verified")
	}
}

func TestNewWebhookRequest(t *testing.T) {
	body := EventBody("charge.succeeded", &payonify.Charge{ID: "ch_1", Status: payonify.ChargeStatusSucceeded})
	req := NewWebhookRequest(t, testSecret, body)
	if req.Method != http.MethodPost {
		t.Errorf("method = %s", req.Method)
	}
	if ct := req.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("content type = %q", ct)
	}
	got, err := io.ReadAll(req.Body)
	if err != nil || string(got) != string(body) {
		t.Fatalf("body = %q, %v", got, err)
	}
	header := req.Header.Get(webhook.SignatureHeader)
	if header == "" {
		t.Fatal("no signature header")
	}
	ev, err := webhook.ConstructEvent(got, header, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Type != "charge.succeeded" {
		t.Errorf("type = %q", ev.Type)
	}
	ch, err := ev.Charge()
	if err != nil || ch.ID != "ch_1" {
		t.Errorf("charge = %+v, %v", ch, err)
	}
}

func TestNewWebhookRequestRejectsNonWebhookSecret(t *testing.T) {
	f := &fakeTB{}
	var req *http.Request
	goexits(func() { req = NewWebhookRequest(f, "sk_test_x", []byte("{}")) })
	if req != nil || len(f.fatals) != 1 {
		t.Fatalf("req = %v, fatals = %v", req, f.fatals)
	}
	if !strings.Contains(f.fatals[0], "whsec_") {
		t.Errorf("fatal text = %q", f.fatals[0])
	}
	if strings.Contains(f.fatals[0], "sk_test_x") {
		t.Errorf("fatal text echoes the secret: %q", f.fatals[0])
	}
}

func TestEventBody(t *testing.T) {
	a := EventBody("charge.succeeded", &payonify.Charge{ID: "ch_1"})
	b := EventBody("charge.succeeded", &payonify.Charge{ID: "ch_1"})
	var env struct {
		ID       string `json:"id"`
		Object   string `json:"object"`
		Type     string `json:"type"`
		Created  int64  `json:"created"`
		Livemode string `json:"livemode"`
		Data     struct {
			Object struct {
				ID string `json:"id"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := wire.Decode(a, &env); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(env.ID, "evt_test_") || len(env.ID) != len("evt_test_")+16 {
		t.Errorf("id = %q", env.ID)
	}
	if _, err := hex.DecodeString(strings.TrimPrefix(env.ID, "evt_test_")); err != nil {
		t.Errorf("id suffix not hex: %v", err)
	}
	var envB struct {
		ID string `json:"id"`
	}
	if err := wire.Decode(b, &envB); err != nil || envB.ID == env.ID {
		t.Errorf("two ids equal: %q %q (%v)", env.ID, envB.ID, err)
	}
	if env.Object != "event" || env.Type != "charge.succeeded" || env.Livemode != "false" || env.Data.Object.ID != "ch_1" {
		t.Errorf("envelope = %+v", env)
	}
	if d := time.Since(time.Unix(env.Created, 0)); d < -5*time.Second || d > 5*time.Second {
		t.Errorf("created off by %v", d)
	}
	if !strings.Contains(string(a), `"livemode":"false"`) {
		t.Errorf("livemode not a string: %s", a)
	}
}

func TestEventBodyRawObjects(t *testing.T) {
	for name, obj := range map[string]any{"string": `{"id":"ch_raw"}`, "bytes": []byte(`{"id":"ch_raw"}`)} {
		body := EventBody("charge.succeeded", obj)
		if !strings.Contains(string(body), `"data":{"object":{"id":"ch_raw"}}`) {
			t.Errorf("%s: object not placed as is: %s", name, body)
		}
	}
}

func TestEventBodyPanicsOnUnencodable(t *testing.T) {
	defer func() {
		r := recover()
		s, _ := r.(string)
		if !strings.Contains(s, "payonifytest: EventBody") {
			t.Errorf("recovered %v", r)
		}
	}()
	EventBody("charge.succeeded", make(chan int))
	t.Error("did not panic")
}

func TestEventBodyNilObjectIsNull(t *testing.T) {
	if body := EventBody("charge.succeeded", nil); !strings.HasSuffix(string(body), `"data":{"object":null}}`) {
		t.Errorf("body = %s", body)
	}
}
