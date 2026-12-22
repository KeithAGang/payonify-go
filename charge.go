package payonify

import (
	"fmt"
	"log/slog"
)

// ChargeStatus is where a charge is in its life. It is an open set: unknown values decode as they are.
type ChargeStatus string

const (
	// ChargeStatusRequiresPaymentMethod: created, but no payment method yet.
	ChargeStatusRequiresPaymentMethod ChargeStatus = "requires_payment_method"
	// ChargeStatusRequiresConfirmation: has a payment method, but was created with confirm false.
	ChargeStatusRequiresConfirmation ChargeStatus = "requires_confirmation"
	// ChargeStatusRequiresAuthorization: waiting for the customer to approve (phone prompt, InnBucks code, O'mari OTP).
	ChargeStatusRequiresAuthorization ChargeStatus = "requires_authorization"
	// ChargeStatusProcessing: handed to the provider; only Confirm returns it.
	ChargeStatusProcessing ChargeStatus = "processing"
	// ChargeStatusPending: being completed.
	ChargeStatusPending ChargeStatus = "pending"
	// ChargeStatusSucceeded: completed.
	ChargeStatusSucceeded ChargeStatus = "succeeded"
	// ChargeStatusFailed: attempted, but failed.
	ChargeStatusFailed ChargeStatus = "failed"
	// ChargeStatusCancelled: cancelled.
	ChargeStatusCancelled ChargeStatus = "cancelled"
)

// CancellationReason is why a charge was cancelled. It is an open set.
type CancellationReason string

const (
	CancellationReasonDuplicate           CancellationReason = "duplicate"
	CancellationReasonFraudulent          CancellationReason = "fraudulent"
	CancellationReasonAbandoned           CancellationReason = "abandoned"
	CancellationReasonRequestedByCustomer CancellationReason = "requested_by_customer"
)

// PaymentMethodType is the kind of payment method. It is an open set.
type PaymentMethodType string

const (
	PaymentMethodTypeMobileMoney PaymentMethodType = "mobile_money"
	PaymentMethodTypeCard        PaymentMethodType = "card"
)

// ClientSecret lets a customer's browser or app finish a payment. It prints as [redacted] under every
// verb and in slog, but encodes to JSON as the real value so a server can hand it to its frontend.
// Read it with string(cs), and send it only to the customer's own browser or app.
type ClientSecret string

func (ClientSecret) Format(s fmt.State, _ rune)      { _, _ = s.Write([]byte("[redacted]")) }
func (ClientSecret) LogValue() slog.Value            { return slog.StringValue("[redacted]") }
func (cs ClientSecret) MarshalJSON() ([]byte, error) { return encodeJSON(string(cs)) }

// Charge is a payment. Nullable fields decode to "" or nil, and unknown fields are ignored.
type Charge struct {
	ID     string `json:"id"`
	Object string `json:"object"`
	Amount Amount `json:"amount"`
	// Livemode is the environment the API runs in. Don't use it to tell a test payment from a real one.
	Livemode             Bool                  `json:"livemode"`
	Created              Timestamp             `json:"created"`
	Paid                 Bool                  `json:"paid"`
	Metadata             Metadata              `json:"metadata"`
	ClientSecret         ClientSecret          `json:"client_secret"`
	PaymentMethod        PaymentMethodType     `json:"payment_method"`
	Description          string                `json:"description"`
	ReceiptEmail         string                `json:"receipt_email"`
	ReturnURL            string                `json:"return_url"`
	StatementDescriptor  string                `json:"statement_descriptor"`
	Shipping             *Shipping             `json:"shipping"`
	RefundReference      string                `json:"refund_reference"`
	Status               ChargeStatus          `json:"status"`
	FailureCode          string                `json:"failure_code"`
	FailureReason        string                `json:"failure_reason"`
	CancelledAt          *Timestamp            `json:"cancelled_at"`
	CancellationReason   CancellationReason    `json:"cancellation_reason"`
	PaymentMethodDetails *PaymentMethodDetails `json:"payment_method_details"`
	LastResponse         *LastResponse         `json:"-"`
}

func (c *Charge) missing() *DecodeError { return missingID(c.ID) }

// LogValue logs only the facts that are safe: no client secret and no customer data.
func (c Charge) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("id", c.ID),
		slog.String("status", string(c.Status)),
		slog.Int64("amount", c.Amount.Value),
		slog.String("currency", string(c.Amount.Currency)),
		slog.Bool("paid", bool(c.Paid)),
		slog.Bool("livemode", bool(c.Livemode)),
		slog.String("failure_code", c.FailureCode),
	)
}

// Shipping is the delivery details on a charge.
type Shipping struct {
	Name           string  `json:"name"`
	Carrier        string  `json:"carrier,omitempty"`
	TrackingNumber string  `json:"tracking_number,omitempty"`
	Phone          string  `json:"phone,omitempty"`
	Address        Address `json:"address"`
}

// Address is a delivery address.
type Address struct {
	Line1    string `json:"line1"`
	Line2    string `json:"line2,omitempty"`
	City     string `json:"city"`
	Province string `json:"province,omitempty"`
	Country  string `json:"country"`
}

// PaymentMethodDetails says how the charge was paid. Only the member that matches Type is set.
type PaymentMethodDetails struct {
	Type        PaymentMethodType   `json:"type"`
	MobileMoney *MobileMoneyDetails `json:"mobile_money"`
	Card        *CardDetails        `json:"card"`
}

// MobileMoneyDetails describes a mobile money payment. The merchant fields are EcoCash and OneMoney only.
type MobileMoneyDetails struct {
	Brand          string `json:"brand"`
	Reference      string `json:"reference"`
	CustomerNumber string `json:"customer_number"`
	// MerchantCode and MerchantNumber are "" when the payment went through Payonify's line.
	MerchantCode   string       `json:"merchant_code"`
	MerchantNumber string       `json:"merchant_number"`
	MerchantName   string       `json:"merchant_name"`
	HeadName       string       `json:"head_name"`
	Type           string       `json:"type"`
	Network        string       `json:"network"`
	PaymentCode    *PaymentCode `json:"payment_code"` // InnBucks only
	OTP            *OTP         `json:"otp"`          // O'mari only
}

// PaymentCode is the code an InnBucks customer pays.
type PaymentCode struct {
	Value     string    `json:"value"`
	QRImage   string    `json:"qr_image"`
	AppURL    string    `json:"app_url"`
	ExpiresAt Timestamp `json:"expires_at"`
}

// OTP says which one-time code O'mari sent. The code itself is never returned.
type OTP struct {
	Reference string    `json:"reference"`
	SentAt    Timestamp `json:"sent_at"`
}

// CardDetails describes a card payment. Visa and Mastercard set only Reference, CustomerEmail and Network.
type CardDetails struct {
	Brand         string `json:"brand"`
	Last4         string `json:"last4"`
	ExpMonth      string `json:"exp_month"`
	ExpYear       string `json:"exp_year"`
	Holder        string `json:"holder"`
	Country       string `json:"country"`
	Network       string `json:"network"`
	Funding       string `json:"funding"`
	Issuer        string `json:"issuer"`
	ThreeDSecure  string `json:"three_d_secure"`
	Reference     string `json:"reference"`
	CustomerEmail string `json:"customer_email"`
}
