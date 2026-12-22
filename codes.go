package payonify

// The error codes in the examples of Payonify's OpenAPI file and on its errors page, without the ones
// only a payment link's own page can produce. ErrorCode is an open set, so a code missing here still
// decodes. testdata/error_codes.txt and testdata/error_codes_docs.txt list the same codes, and
// codes_test.go keeps them in step.
//
// Payment outcomes such as payment_declined may arrive as a charge's FailureCode, which is a string:
// compare it with string(payonify.CodePaymentDeclined).
const (
	CodeAccountSuspended              ErrorCode = "account_suspended"
	CodeAlreadyReversed               ErrorCode = "already_reversed"
	CodeAPIKeyRevoked                 ErrorCode = "api_key_revoked"
	CodeAuthenticationError           ErrorCode = "authentication_error"
	CodeB2CNotAllowed                 ErrorCode = "b2c_not_allowed"
	CodeBusinessNotApproved           ErrorCode = "business_not_approved"
	CodeChannelPartnerNotFound        ErrorCode = "channel_partner_not_found"
	CodeChargeAlreadyRefunded         ErrorCode = "charge_already_refunded"
	CodeChargeCancellationFailed      ErrorCode = "charge_cancellation_failed"
	CodeChargeConfirmationFailed      ErrorCode = "charge_confirmation_failed"
	CodeChargeFailed                  ErrorCode = "charge_failed"
	CodeChargeInvalidState            ErrorCode = "charge_invalid_state"
	CodeChargePending                 ErrorCode = "charge_pending"
	CodeCheckoutSessionAlreadyExpired ErrorCode = "checkout_session_already_expired"
	CodeCheckoutUnavailable           ErrorCode = "checkout_unavailable"
	CodeEmailUnconfirmed              ErrorCode = "email_unconfirmed"
	CodeGatewayError                  ErrorCode = "gateway_error"
	CodeIncorrectOTP                  ErrorCode = "incorrect_otp"
	CodeIncorrectPIN                  ErrorCode = "incorrect_pin"
	CodeInsufficientFunds             ErrorCode = "insufficient_funds"
	CodeInternalError                 ErrorCode = "internal_error"
	CodeInternalServerError           ErrorCode = "internal_server_error"
	CodeInvalidCredentials            ErrorCode = "invalid_credentials"
	CodeInvalidDestination            ErrorCode = "invalid_destination"
	CodeInvalidParam                  ErrorCode = "invalid_param"
	CodeInvalidPaymentInfo            ErrorCode = "invalid_payment_info"
	CodeInvalidPaymentMethod          ErrorCode = "invalid_payment_method"
	CodeInvalidPublishableKey         ErrorCode = "invalid_publishable_key"
	CodeInvalidRequestData            ErrorCode = "invalid_request_data"
	CodeInvalidSecretKey              ErrorCode = "invalid_secret_key"
	CodeInvalidWebhook                ErrorCode = "invalid_webhook"
	CodeIPNotAllowed                  ErrorCode = "ip_not_allowed"
	CodeLimitExceeded                 ErrorCode = "limit_exceeded"
	CodeMissingCredentials            ErrorCode = "missing_credentials"
	CodeNoRefundableCredit            ErrorCode = "no_refundable_credit"
	CodeNotFound                      ErrorCode = "not_found"
	CodeOTPExpired                    ErrorCode = "otp_expired"
	CodeParameterInvalid              ErrorCode = "parameter_invalid"
	CodeParameterMissing              ErrorCode = "parameter_missing"
	CodePaymentCancelled              ErrorCode = "payment_cancelled"
	CodePaymentCodeExpired            ErrorCode = "payment_code_expired"
	CodePaymentDeclined               ErrorCode = "payment_declined"
	CodePaymentFailed                 ErrorCode = "payment_failed"
	CodePaymentMethodNotSupported     ErrorCode = "payment_method_not_supported"
	CodePaymentMethodTurnedOff        ErrorCode = "payment_method_turned_off"
	CodePaymentParameterInvalid       ErrorCode = "payment_parameter_invalid"
	CodePaymentTypeNotAllowed         ErrorCode = "payment_type_not_allowed"
	CodePayoutMethodTurnedOff         ErrorCode = "payout_method_turned_off"
	CodeProcessingError               ErrorCode = "processing_error"
	CodeProjectPendingApproval        ErrorCode = "project_pending_approval"
	CodeProviderError                 ErrorCode = "provider_error"
	CodeProviderGatewayTimeout        ErrorCode = "provider_gateway_timeout"
	CodeProviderNotSupported          ErrorCode = "provider_not_supported"
	CodeProviderUnavailable           ErrorCode = "provider_unavailable"
	CodeRateLimitExceeded             ErrorCode = "rate_limit_exceeded"
	CodeRecipientNotFound             ErrorCode = "recipient_not_found"
	CodeRecipientNotRegistered        ErrorCode = "recipient_not_registered"
	CodeRefundFailed                  ErrorCode = "refund_failed"
	CodeRefundNotSupported            ErrorCode = "refund_not_supported"
	CodeRelayNotEnabled               ErrorCode = "relay_not_enabled"
	CodeRelayPayoutNotAllowed         ErrorCode = "relay_payout_not_allowed"
	CodeResourceMissing               ErrorCode = "resource_missing"
	CodeReversalInvalidState          ErrorCode = "reversal_invalid_state"
	CodeUnauthorized                  ErrorCode = "unauthorized"
	CodeUnexpectedError               ErrorCode = "unexpected_error"
)

// hints holds one short, actionable line per code, shown as the "help:" line of an *Error.
// An empty string means no hint, on purpose.
var hints = map[ErrorCode]string{
	CodeAccountSuspended:              "the Payonify account is suspended; contact Payonify support",
	CodeAlreadyReversed:               "this payout or transfer has already been reversed",
	CodeAPIKeyRevoked:                 "this key pair was revoked; create new keys in the dashboard",
	CodeAuthenticationError:           "authentication with the payment provider failed",
	CodeB2CNotAllowed:                 "payouts (B2C) aren't enabled for this project; ask Payonify to enable them",
	CodeBusinessNotApproved:           "the business isn't approved yet; finish verification in the dashboard",
	CodeChannelPartnerNotFound:        "the provider doesn't recognise the recipient's channel; check the mobile number",
	CodeChargeAlreadyRefunded:         "this charge was already refunded; a charge can be refunded only once",
	CodeChargeCancellationFailed:      "the charge couldn't be cancelled; check its status with Charges.Get",
	CodeChargeConfirmationFailed:      "the charge couldn't be confirmed; check its status with Charges.Get",
	CodeChargeFailed:                  "this charge has failed and can't be changed",
	CodeChargeInvalidState:            "only a charge that collected money can be refunded",
	CodeChargePending:                 "this charge is still pending and can't be changed yet",
	CodeCheckoutSessionAlreadyExpired: "this checkout session has already expired",
	CodeCheckoutUnavailable:           "none of the session's payment methods are available any more; create a session with other methods",
	CodeEmailUnconfirmed:              "confirm the account's email address in the dashboard",
	CodeGatewayError:                  "the provider failed or couldn't be reached; try again later",
	CodeIncorrectOTP:                  "wrong SMS code; the charge stays open, so confirm with the right one, or without an otp for a new one",
	CodeIncorrectPIN:                  "the customer entered the wrong PIN; they can try the payment again",
	CodeInsufficientFunds:             "the balance doesn't cover the amount plus fees",
	CodeInternalError:                 "Payonify had an internal error; retry later, and report it with the request id if it persists",
	CodeInternalServerError:           "Payonify had an internal error; retry later, and report it with the request id if it persists",
	CodeInvalidCredentials:            "the credentials aren't valid; check the keys in the dashboard",
	CodeInvalidDestination:            "check the recipient's mobile number and provider",
	CodeInvalidParam:                  "", // no hint: the message and param already say what's wrong
	CodeInvalidPaymentInfo:            "the payment details aren't valid; check them with the customer",
	CodeInvalidPaymentMethod:          "this payment method isn't enabled on the project",
	CodeInvalidPublishableKey:         "the publishable key isn't valid; copy it again from the dashboard",
	CodeInvalidRequestData:            "Payonify couldn't decode the request body; this is likely an SDK bug, please report it",
	CodeInvalidSecretKey:              "the secret key isn't valid; copy it again from the dashboard",
	CodeInvalidWebhook:                "the project has no webhook endpoint, and Payonify refuses every request until one is set in the dashboard",
	CodeIPNotAllowed:                  "this server's IP isn't on the project's allowlist",
	CodeLimitExceeded:                 "the payment is over the customer's transaction limit; take a smaller amount or another method",
	CodeMissingCredentials:            "Payonify didn't receive both keys; this is likely an SDK bug, please report it",
	CodeNoRefundableCredit:            "this charge didn't credit the Relay balance, so it can't be refunded from it",
	CodeNotFound:                      "check the ID, and that it was created in the same mode (test or live) as this key",
	CodeOTPExpired:                    "the SMS code expired before it was used; start a new payment",
	CodeParameterInvalid:              "", // no hint: the message and param already say what's wrong
	CodeParameterMissing:              "", // no hint: the message and param already say what's wrong
	CodePaymentCancelled:              "the customer cancelled on their phone; they can start again when ready",
	CodePaymentCodeExpired:            "the customer didn't pay the code in time; start a new payment to get a new code",
	CodePaymentDeclined:               "the customer's account can't make this payment; ask them to check it or pay another way",
	CodePaymentFailed:                 "the payment failed; any message from the provider is in failure_reason",
	CodePaymentMethodNotSupported:     "Relay projects don't support this payment method",
	CodePaymentMethodTurnedOff:        "this payment method is switched off for the project; turn it on in the dashboard or use another",
	CodePaymentParameterInvalid:       "a payment parameter is invalid; check the payment method fields",
	CodePaymentTypeNotAllowed:         "this project isn't enabled for this payment type (C2B or B2C)",
	CodePayoutMethodTurnedOff:         "payouts with this method are switched off for the project; turn them on in the dashboard",
	CodeProcessingError:               "the payment or request couldn't be processed; check the details",
	CodeProjectPendingApproval:        "the project is still awaiting Payonify's approval",
	CodeProviderError:                 "the provider reported an error; check the payment's status",
	CodeProviderGatewayTimeout:        "the provider timed out, so money may have moved; check the payment's status first",
	CodeProviderNotSupported:          "this provider isn't supported here; payouts and transfers use EcoCash",
	CodeProviderUnavailable:           "the provider is temporarily unavailable; check the payment's status before trying again",
	CodeRateLimitExceeded:             "too many requests; wait the seconds in the Retry-After header, then try again",
	CodeRecipientNotFound:             "no mobile money account exists for this number",
	CodeRecipientNotRegistered:        "the number exists but isn't registered for mobile money",
	CodeRefundFailed:                  "the refund failed; check it with Refunds.Get before trying again",
	CodeRefundNotSupported:            "only EcoCash and O'mari payments can be refunded through the API; contact Payonify support for the others",
	CodeRelayNotEnabled:               "transfers need a Relay project",
	CodeRelayPayoutNotAllowed:         "Relay projects pay out with Transfers, not Payouts",
	CodeResourceMissing:               "check the ID, and that it was created in the same mode (test or live) as this key",
	CodeReversalInvalidState:          "only a succeeded payout or transfer can be reversed",
	CodeUnauthorized:                  "this key isn't authorized for that resource or action",
	CodeUnexpectedError:               "the provider failed unexpectedly, so money may have moved; check the payment's status first",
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
