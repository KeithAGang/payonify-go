package webhook_test

import (
	"testing"
	"time"

	"github.com/KeithAGang/payonify-go/payonifytest"
	"github.com/KeithAGang/payonify-go/webhook"
)

func TestChargeEventWithNonStringMetadata(t *testing.T) {
	body := []byte(`{"id":"evt_1","type":"charge.succeeded","data":{"object":{"id":"ch_1","metadata":{"order_id":5}}}}`)
	ev, err := webhook.ConstructEvent(body, payonifytest.SignWebhook(body, "whsec_test", time.Now()), "whsec_test")
	if err != nil {
		t.Fatal(err)
	}
	ch, err := ev.Charge()
	if err != nil {
		t.Fatal(err)
	}
	if ch.Metadata["order_id"] != "5" {
		t.Errorf("metadata = %#v", ch.Metadata)
	}
}
