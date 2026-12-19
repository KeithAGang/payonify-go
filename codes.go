package payonify

// Every error code Payonify returns. ErrorCode is an open set, so a code missing here still decodes.
// testdata/error_codes.txt lists the same codes, and codes_test.go keeps the three in step.
const (
	CodeAccountSuspended              ErrorCode = "account_suspended"
	CodeAlreadyReversed               ErrorCode = "already_reversed"
	CodeAPIKeyRevoked                 ErrorCode = "api_key_revoked"
	CodeB2CNotAllowed                 ErrorCode = "b2c_not_allowed"
	CodeBusinessNotApproved           ErrorCode = "business_not_approved"
	CodeChannelPartnerNotFound        ErrorCode = "channel_partner_not_found"
	CodeChargeAlreadyRefunded         ErrorCode = "charge_already_refunded"
	CodeChargeInvalidState            ErrorCode = "charge_invalid_state"
	CodeCheckoutSessionAlreadyExpired ErrorCode = "checkout_session_already_expired"
	CodeEmailUnconfirmed              ErrorCode = "email_unconfirmed"
	CodeGatewayError                  ErrorCode = "gateway_error"
	CodeInsufficientFunds             ErrorCode = "insufficient_funds"
	CodeInternalError                 ErrorCode = "internal_error"
	CodeInternalServerError           ErrorCode = "internal_server_error"
	CodeInvalidDestination            ErrorCode = "invalid_destination"
	CodeInvalidParam                  ErrorCode = "invalid_param"
	CodeInvalidPaymentMethod          ErrorCode = "invalid_payment_method"
	CodeInvalidPublishableKey         ErrorCode = "invalid_publishable_key"
	CodeInvalidRequestData            ErrorCode = "invalid_request_data"
	CodeInvalidSecretKey              ErrorCode = "invalid_secret_key"
	CodeInvalidWebhook                ErrorCode = "invalid_webhook"
	CodeIPNotAllowed                  ErrorCode = "ip_not_allowed"
	CodeMissingCredentials            ErrorCode = "missing_credentials"
	CodeNoRefundableCredit            ErrorCode = "no_refundable_credit"
	CodeNotFound                      ErrorCode = "not_found"
	CodeParameterInvalid              ErrorCode = "parameter_invalid"
	CodeParameterMissing              ErrorCode = "parameter_missing"
	CodePaymentMethodNotSupported     ErrorCode = "payment_method_not_supported"
	CodePaymentTypeNotAllowed         ErrorCode = "payment_type_not_allowed"
	CodeProjectPendingApproval        ErrorCode = "project_pending_approval"
	CodeProviderNotSupported          ErrorCode = "provider_not_supported"
	CodeRecipientNotFound             ErrorCode = "recipient_not_found"
	CodeRecipientNotRegistered        ErrorCode = "recipient_not_registered"
	CodeRefundNotSupported            ErrorCode = "refund_not_supported"
	CodeRelayNotEnabled               ErrorCode = "relay_not_enabled"
	CodeRelayPayoutNotAllowed         ErrorCode = "relay_payout_not_allowed"
	CodeResourceMissing               ErrorCode = "resource_missing"
	CodeReversalInvalidState          ErrorCode = "reversal_invalid_state"
)

// hints holds one short, actionable line per code, shown as the "help:" line of an *Error.
// An empty string means no hint, on purpose.
var hints = map[ErrorCode]string{
	CodeAccountSuspended:              "the Payonify account is suspended; contact Payonify support",
	CodeAlreadyReversed:               "this payout or transfer has already been reversed",
	CodeAPIKeyRevoked:                 "this key pair was revoked; create new keys in the dashboard",
	CodeB2CNotAllowed:                 "payouts (B2C) aren't enabled for this project; ask Payonify to enable them",
	CodeBusinessNotApproved:           "the business isn't approved yet; finish verification in the dashboard",
	CodeChannelPartnerNotFound:        "the provider doesn't recognise the recipient's channel; check the mobile number",
	CodeChargeAlreadyRefunded:         "this charge was already refunded; a charge can be refunded only once",
	CodeChargeInvalidState:            "only a charge that collected money can be refunded",
	CodeCheckoutSessionAlreadyExpired: "this checkout session has already expired",
	CodeEmailUnconfirmed:              "confirm the account's email address in the dashboard",
	CodeGatewayError:                  "the provider failed or couldn't be reached; try again later",
	CodeInsufficientFunds:             "the balance doesn't cover the amount plus fees",
	CodeInternalError:                 "Payonify had an internal error; retry later, and report it with the request id if it persists",
	CodeInternalServerError:           "Payonify had an internal error; retry later, and report it with the request id if it persists",
	CodeInvalidDestination:            "check the recipient's mobile number and provider",
	CodeInvalidParam:                  "", // no hint: the message and param already say what's wrong
	CodeInvalidPaymentMethod:          "this payment method isn't enabled on the project",
	CodeInvalidPublishableKey:         "the publishable key isn't valid; copy it again from the dashboard",
	CodeInvalidRequestData:            "Payonify couldn't decode the request body; this is likely an SDK bug, please report it",
	CodeInvalidSecretKey:              "the secret key isn't valid; copy it again from the dashboard",
	CodeInvalidWebhook:                "the project has no webhook endpoint, and Payonify refuses every request until one is set in the dashboard",
	CodeIPNotAllowed:                  "this server's IP isn't on the project's allowlist",
	CodeMissingCredentials:            "Payonify didn't receive both keys; this is likely an SDK bug, please report it",
	CodeNoRefundableCredit:            "this charge didn't credit the Relay balance, so it can't be refunded from it",
	CodeNotFound:                      "check the ID, and that it was created in the same mode (test or live) as this key",
	CodeParameterInvalid:              "", // no hint: the message and param already say what's wrong
	CodeParameterMissing:              "", // no hint: the message and param already say what's wrong
	CodePaymentMethodNotSupported:     "Relay projects don't support this payment method",
	CodePaymentTypeNotAllowed:         "this project isn't enabled for this payment type (C2B or B2C)",
	CodeProjectPendingApproval:        "the project is still awaiting Payonify's approval",
	CodeProviderNotSupported:          "this provider isn't supported here; payouts and transfers use EcoCash",
	CodeRecipientNotFound:             "no mobile money account exists for this number",
	CodeRecipientNotRegistered:        "the number exists but isn't registered for mobile money",
	CodeRefundNotSupported:            "this provider can't be refunded through the API (InnBucks)",
	CodeRelayNotEnabled:               "transfers need a Relay project",
	CodeRelayPayoutNotAllowed:         "Relay projects pay out with Transfers, not Payouts",
	CodeResourceMissing:               "check the ID, and that it was created in the same mode (test or live) as this key",
	CodeReversalInvalidState:          "only a succeeded payout or transfer can be reversed",
}

// decodeHint is the fixed hint of every *DecodeError.
const decodeHint = "Payonify's response doesn't match this SDK; please report it with the request id"

// hint is the fixed help line for a transport failure.
func (k TransportKind) hint() string {
	switch k {
	case TransportAttemptTimeout:
		return "each attempt has a time limit; the request may still have reached Payonify, so retry with the same idempotency key"
	case TransportCanceled:
		return "the caller's context was canceled; the request may still have reached Payonify, so retry with the same idempotency key"
	}
	return "check network access to api.payonify.com"
}
