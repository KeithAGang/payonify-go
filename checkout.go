package payonify

import "log/slog"

// CheckoutSessionStatus is where a checkout session is in its life. It is an open set: unknown values decode as they are.
type CheckoutSessionStatus string

const (
	// CheckoutSessionStatusOpen: still active; the customer can use it.
	CheckoutSessionStatusOpen CheckoutSessionStatus = "open"
	// CheckoutSessionStatusComplete: completed successfully.
	CheckoutSessionStatusComplete CheckoutSessionStatus = "complete"
	// CheckoutSessionStatusExpired: expired, or expired by Expire; it can no longer be used.
	CheckoutSessionStatusExpired CheckoutSessionStatus = "expired"
)

// CheckoutPaymentStatus is where the payment behind a checkout session is. It is an open set.
type CheckoutPaymentStatus string

const (
	// CheckoutPaymentStatusRequiresPaymentMethod: the customer hasn't chosen a payment method yet.
	CheckoutPaymentStatusRequiresPaymentMethod CheckoutPaymentStatus = "requires_payment_method"
	// CheckoutPaymentStatusRequiresAuthorization: waiting for the customer to approve (phone prompt, InnBucks code, O'mari OTP).
	CheckoutPaymentStatusRequiresAuthorization CheckoutPaymentStatus = "requires_authorization"
	// CheckoutPaymentStatusPending: being processed.
	CheckoutPaymentStatusPending CheckoutPaymentStatus = "pending"
	// CheckoutPaymentStatusSucceeded: completed.
	CheckoutPaymentStatusSucceeded CheckoutPaymentStatus = "succeeded"
	// CheckoutPaymentStatusFailed: attempted, but failed.
	CheckoutPaymentStatusFailed CheckoutPaymentStatus = "failed"
	// CheckoutPaymentStatusCancelled: cancelled.
	CheckoutPaymentStatusCancelled CheckoutPaymentStatus = "cancelled"
)

// CheckoutPaymentMethod is a payment method a checkout session accepts. It is an open set, and it is
// not the charge's PaymentMethodType: checkout names the provider (and adds Zimswitch), where a charge names the kind.
type CheckoutPaymentMethod string

const (
	CheckoutPaymentMethodEcoCash   CheckoutPaymentMethod = "ecocash"
	CheckoutPaymentMethodOneMoney  CheckoutPaymentMethod = "onemoney"
	CheckoutPaymentMethodInnBucks  CheckoutPaymentMethod = "innbucks"
	CheckoutPaymentMethodOmari     CheckoutPaymentMethod = "omari"
	CheckoutPaymentMethodCard      CheckoutPaymentMethod = "card"
	CheckoutPaymentMethodZimswitch CheckoutPaymentMethod = "zimswitch"
)

// SubmitType is the wording of the pay button on the hosted page. It is an open set. A session
// created without one has the empty SubmitType.
type SubmitType string

const (
	SubmitTypePay    SubmitType = "pay"
	SubmitTypeDonate SubmitType = "donate"
	SubmitTypeBook   SubmitType = "book"
)

// CheckoutMode is what a checkout session does. It is an open set; Payonify only has payment so far.
type CheckoutMode string

const CheckoutModePayment CheckoutMode = "payment"

// CheckoutSession is a hosted payment page. Send the customer to URL, then learn the outcome from
// Status, PaymentStatus or a webhook. Nullable fields decode to "" or nil, and unknown fields are
// ignored. Payment-link sessions carry a collected_information object that the OpenAPI spec doesn't
// describe, so this type has no field for it.
type CheckoutSession struct {
	ID       string                `json:"id"`
	Object   string                `json:"object"`
	Status   CheckoutSessionStatus `json:"status"`
	Mode     CheckoutMode          `json:"mode"`
	Metadata Metadata              `json:"metadata"`
	Currency Currency              `json:"currency"`
	URL      string                `json:"url"`
	// Livemode is the environment the API runs in. Don't use it to tell a test payment from a real one.
	Livemode           Bool                    `json:"livemode"`
	PaymentMethodTypes []CheckoutPaymentMethod `json:"payment_method_types"`
	// ClientSecret belongs to the charge the session created (ChargeReference), not to the session.
	ClientSecret   ClientSecret `json:"client_secret"`
	AmountTotal    int64        `json:"amount_total"`
	AmountSubtotal int64        `json:"amount_subtotal"`
	// ClientReferenceID is the reference you sent when creating the session, or "".
	ClientReferenceID string    `json:"client_reference_id"`
	ExpiresAt         Timestamp `json:"expires_at"`
	// ChargeReference is the ID of the charge the session created (ch_...).
	ChargeReference string                `json:"charge_reference"`
	Created         Timestamp             `json:"created"`
	CancelURL       string                `json:"cancel_url"`
	CustomerEmail   string                `json:"customer_email"`
	PaymentStatus   CheckoutPaymentStatus `json:"payment_status"`
	// FailureCode and FailureReason are absent from a create response, and "" until the payment fails.
	FailureCode   string     `json:"failure_code"`
	FailureReason string     `json:"failure_reason"`
	SuccessURL    string     `json:"success_url"`
	SubmitType    SubmitType `json:"submit_type"`
	Shipping      *Shipping  `json:"shipping"`
	// LineItems is nil when the response didn't include them (a create without ExpandLineItems).
	// A response that did include them but had none gives an empty, non-nil slice.
	LineItems []LineItem `json:"line_items"`
	// PaymentLink is the plink_... ID the session was created from, or "" for an API-created session.
	PaymentLink  string        `json:"payment_link"`
	LastResponse *LastResponse `json:"-"`
}

// LineItem is one product or service on a checkout session.
type LineItem struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	UnitAmount  int64    `json:"unit_amount"`
	Quantity    int64    `json:"quantity"`
	Images      []string `json:"images"`
}

func (s *CheckoutSession) missing() (field, want, why string) { return missingID(s.ID) }

// LogValue logs only the facts that are safe: no client secret, URLs, email, references, shipping,
// metadata or line items.
func (s CheckoutSession) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("id", s.ID),
		slog.String("status", string(s.Status)),
		slog.String("payment_status", string(s.PaymentStatus)),
		slog.Int64("amount_total", s.AmountTotal),
		slog.String("currency", string(s.Currency)),
		slog.Bool("livemode", bool(s.Livemode)),
		slog.String("charge_reference", s.ChargeReference),
	)
}
