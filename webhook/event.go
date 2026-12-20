package webhook

import (
	"bytes"
	"errors"
	"strings"

	payonify "github.com/keithgang/payonify-go"
	"github.com/keithgang/payonify-go/internal/wire"
)

// EventType is what happened. It is an open set: types this SDK doesn't know still decode.
type EventType string

const (
	EventChargeSucceeded      EventType = "charge.succeeded"
	EventChargeFailed         EventType = "charge.failed"
	EventChargeRequiresAction EventType = "charge.requires_action"
	EventCheckoutSucceeded    EventType = "checkout.succeeded"
	EventCheckoutFailed       EventType = "checkout.failed"
	EventRefundSucceeded      EventType = "refund.succeeded"
	EventRefundFailed         EventType = "refund.failed"
	EventPayoutSucceeded      EventType = "payout.succeeded"
	EventPayoutFailed         EventType = "payout.failed"
	EventTransferSucceeded    EventType = "transfer.succeeded"
	EventTransferFailed       EventType = "transfer.failed"
	EventReversalSucceeded    EventType = "reversal.succeeded"
	EventReversalFailed       EventType = "reversal.failed"
)

// Event is one verified delivery. Deduplicate on ID: Payonify may deliver the same event more than once.
type Event struct {
	ID       string // evt_…
	Type     EventType
	Object   string // "event"
	Created  payonify.Timestamp
	Livemode payonify.Bool
	object   []byte // data.object, raw
}

// rawObject keeps a copy of the bytes it is decoded from.
type rawObject []byte

func (r *rawObject) UnmarshalJSON(b []byte) error {
	*r = append((*r)[:0], b...)
	return nil
}

type envelope struct {
	ID       string             `json:"id"`
	Type     string             `json:"type"`
	Object   string             `json:"object"`
	Created  payonify.Timestamp `json:"created"`
	Livemode payonify.Bool      `json:"livemode"`
	Data     struct {
		Object rawObject `json:"object"`
	} `json:"data"`
}

// ConstructEvent verifies the delivery like Verify, then decodes it. Nothing is decoded before the
// signature passes. A verification failure is a *Error; a body that isn't a valid event is a
// *payonify.DecodeError.
func ConstructEvent(body []byte, header, secret string, opts ...Option) (*Event, error) {
	cfg, err := newConfig("ConstructEvent", opts)
	if err != nil {
		return nil, err
	}
	if err := verify("ConstructEvent", cfg, body, header, secret); err != nil {
		return nil, err
	}
	const op = "webhook.ConstructEvent"
	var env envelope
	if err := wire.Decode(body, &env); err != nil {
		field, want, got := wire.Failure(err)
		if want == "webhook.envelope" { // never show an unexported type name
			want = "a JSON object (the event envelope)"
		}
		return nil, &payonify.DecodeError{Op: op, Field: field, Want: want, Got: got, Snippet: wire.Snippet(body), Err: err}
	}
	missing := func(field, want, got, why string) error {
		return &payonify.DecodeError{Op: op, Field: field, Want: want, Got: got, Snippet: wire.Snippet(body), Err: errors.New(why)}
	}
	const wantID = "a string starting with evt_"
	switch {
	case env.ID == "":
		return nil, missing("id", wantID, "nothing", "id is missing or empty")
	case !strings.HasPrefix(env.ID, "evt_"):
		return nil, missing("id", wantID, "another prefix", "id has the wrong prefix")
	case env.Type == "":
		return nil, missing("type", "a non-empty string", "nothing", "type is missing or empty")
	}
	obj := bytes.TrimLeft(env.Data.Object, " \t\r\n")
	switch {
	case len(obj) == 0:
		return nil, missing("data.object", "a JSON object", "nothing", "data.object is missing")
	case string(bytes.TrimRight(obj, " \t\r\n")) == "null":
		return nil, missing("data.object", "a JSON object", "null", "data.object is null")
	case obj[0] != '{':
		return nil, missing("data.object", "a JSON object", "another JSON type", "data.object is not an object")
	}
	return &Event{
		ID: env.ID, Type: EventType(env.Type), Object: env.Object,
		Created: env.Created, Livemode: env.Livemode, object: []byte(env.Data.Object),
	}, nil
}

// Charge decodes data.object of a charge.* event. Each call returns a new *Charge, with LastResponse nil.
func (e *Event) Charge() (*payonify.Charge, error) {
	if !strings.HasPrefix(string(e.Type), "charge.") {
		return nil, &Error{Op: "Event.Charge", Kind: KindWrongType,
			Rule: "event type is " + string(e.Type) + ", not a charge.* event"}
	}
	var ch payonify.Charge
	if err := wire.Decode(e.object, &ch); err != nil {
		field, want, got := wire.Failure(err)
		return nil, &payonify.DecodeError{Op: "webhook.Event.Charge", Field: field, Want: want, Got: got,
			Snippet: wire.Snippet(e.object), Err: err}
	}
	return &ch, nil
}

// RawObject returns a copy of data.object, for resources this SDK doesn't model yet.
func (e *Event) RawObject() []byte { return bytes.Clone(e.object) }
