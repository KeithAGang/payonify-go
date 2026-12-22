package webhook

import (
	"bytes"
	"errors"
	"strings"

	payonify "github.com/KeithAGang/payonify-go"
	"github.com/KeithAGang/payonify-go/internal/wire"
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
	ID      string // evt_…
	Type    EventType
	Object  string // "event"
	Created payonify.Timestamp
	// Livemode is the environment the API runs in. Don't use it to tell a test payment from a real one.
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
	switch {
	case env.ID == "":
		return nil, missing("id", "a non-empty string", "nothing", "id is missing or empty")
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
	var ch payonify.Charge
	if err := e.decodeObject("Charge", "charge.", &ch); err != nil {
		return nil, err
	}
	return &ch, nil
}

// Refund decodes data.object of a refund.* event. Each call returns a new *Refund, with LastResponse nil.
// A refund's amount includes the customer's fee, so it can be more than the charge's.
func (e *Event) Refund() (*payonify.Refund, error) {
	var r payonify.Refund
	if err := e.decodeObject("Refund", "refund.", &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// CheckoutSession decodes data.object of a checkout.* event. Each call returns a new *CheckoutSession,
// with LastResponse nil.
//
// Payonify documents two shapes for this object: the API's session, and one that says checkout_status,
// status (the payment's) and amount. Both give the same fields here, with the meanings
// Checkout.Sessions.Get gives them. No real checkout event has been seen yet. The second shape also has
// paid, payment_method and collected_information, which have no field; they are in RawObject.
//
// A checkout.failed can be followed by a checkout.succeeded for the same session, and created is in
// whole seconds, so events can't be ordered reliably. Call Checkout.Sessions.Get for the current state
// before acting.
func (e *Event) CheckoutSession() (*payonify.CheckoutSession, error) {
	var cs payonify.CheckoutSession
	if err := e.decodeObject("CheckoutSession", "checkout.", &cs); err != nil {
		return nil, err
	}
	var extra checkoutExtra
	if err := e.decodeObject("CheckoutSession", "checkout.", &extra); err != nil {
		return nil, hideTypeNames(err)
	}
	extra.apply(&cs)
	return &cs, nil
}

// checkoutExtra holds the fields that only the second documented shape of a checkout event has.
type checkoutExtra struct {
	CheckoutStatus payonify.CheckoutSessionStatus `json:"checkout_status"`
	Amount         *checkoutAmount                `json:"amount"`
	AmountTotal    *int64                         `json:"amount_total"` // nil when the event has none
}

type checkoutAmount struct {
	Value    int64             `json:"value"`
	Currency payonify.Currency `json:"currency"`
}

func (x checkoutExtra) apply(cs *payonify.CheckoutSession) {
	if x.CheckoutStatus != "" {
		// In this shape status is the payment's status, not the session's.
		if cs.PaymentStatus == "" {
			cs.PaymentStatus = payonify.CheckoutPaymentStatus(cs.Status)
		}
		cs.Status = x.CheckoutStatus
	}
	if x.Amount != nil {
		if x.AmountTotal == nil {
			cs.AmountTotal = x.Amount.Value
		}
		if cs.Currency == "" {
			cs.Currency = x.Amount.Currency
		}
	}
}

// hideTypeNames keeps unexported type names out of a decode error. The decoder's own error holds them,
// so it is replaced.
func hideTypeNames(err error) error {
	if de, ok := errors.AsType[*payonify.DecodeError](err); ok {
		if strings.HasPrefix(de.Want, "webhook.") {
			de.Want = "a JSON object"
		}
		de.Err = errors.New("data.object has a field of the wrong JSON type")
	}
	return err
}

// decodeObject decodes data.object into out, or says the event is not a prefix* event.
func (e *Event) decodeObject(op, prefix string, out any) error {
	if !strings.HasPrefix(string(e.Type), prefix) {
		return &Error{Op: "Event." + op, Kind: KindWrongType,
			Rule: "event type is " + string(e.Type) + ", not a " + prefix + "* event"}
	}
	if err := wire.Decode(e.object, out); err != nil {
		field, want, got := wire.Failure(err)
		return &payonify.DecodeError{Op: "webhook.Event." + op, Field: field, Want: want, Got: got,
			Snippet: wire.Snippet(e.object), Err: err}
	}
	return nil
}

// RawObject returns a copy of data.object, for resources this SDK doesn't model yet.
func (e *Event) RawObject() []byte { return bytes.Clone(e.object) }

// Payout decodes data.object of a payout.* event. Each call returns a new *Payout, with LastResponse nil.
// A `payout.succeeded` event carries the payout's status `paid`; payouts never have the status `succeeded`.
func (e *Event) Payout() (*payonify.Payout, error) {
	var v payonify.Payout
	if err := e.decodeObject("Payout", "payout.", &v); err != nil {
		return nil, err
	}
	return &v, nil
}

// Transfer decodes data.object of a transfer.* event. Each call returns a new *Transfer, with LastResponse nil.
func (e *Event) Transfer() (*payonify.Transfer, error) {
	var v payonify.Transfer
	if err := e.decodeObject("Transfer", "transfer.", &v); err != nil {
		return nil, err
	}
	return &v, nil
}

// Reversal decodes data.object of a reversal.* event. Each call returns a new *Reversal, with LastResponse nil.
func (e *Event) Reversal() (*payonify.Reversal, error) {
	var v payonify.Reversal
	if err := e.decodeObject("Reversal", "reversal.", &v); err != nil {
		return nil, err
	}
	return &v, nil
}
