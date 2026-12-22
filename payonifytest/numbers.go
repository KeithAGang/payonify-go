package payonifytest

// Payonify's test mode treats these numbers and amounts specially. They come from Payonify's
// documentation, and each doc comment says whether the SDK's own live test run has also seen the outcome.
//
// The numbers are in the Local form (7 plus 8 digits), ready for payonify.EcoCash and its siblings.
// Payonify's Get Started page and the examples in its OpenAPI spec disagree on the charge numbers;
// docs/SPEC.md lists that as an open question. The live run used the 7711111xx and 7131111xx ranges
// for charges; only the three numbers marked "Seen live" have actually been sent.

// EcoCashChargeSucceeds makes an EcoCash charge succeed in about 8 seconds. Seen live 2026-12-19.
const EcoCashChargeSucceeds = "771111111"

// EcoCashChargeSucceedsSlowly makes an EcoCash charge succeed in about 30 seconds. Documented only.
const EcoCashChargeSucceedsSlowly = "771111112"

// EcoCashChargeFails makes an EcoCash charge fail in about 8 seconds. Seen live 2026-12-19.
const EcoCashChargeFails = "771111113"

// EcoCashChargeTimesOut makes an EcoCash charge time out with no callback. Documented only.
const EcoCashChargeTimesOut = "771111114"

// OneMoneyChargeSucceeds makes a OneMoney charge succeed in about 8 seconds. Seen live 2026-12-19.
const OneMoneyChargeSucceeds = "713111111"

// OneMoneyChargeSucceedsSlowly makes a OneMoney charge succeed in about 30 seconds. Documented only.
const OneMoneyChargeSucceedsSlowly = "713111112"

// OneMoneyChargeFails makes a OneMoney charge fail in about 8 seconds. Documented only.
const OneMoneyChargeFails = "713111113"

// OmariTestOTP is the O'mari test code, a one-time password and not a phone number: confirming with it
// succeeds, with any mobile number. Any other code gives incorrect_otp and the charge stays open. With no
// code for 3 minutes the charge fails with otp_expired. Documented only.
const OmariTestOTP = "123456"

// OmariNoAccount makes an O'mari charge fail with invalid_payment_info, as any number ending in 9999
// does: there is no O'mari account for it. Documented only.
const OmariNoAccount = "771119999"

// InnBucks has no test numbers: any mobile number works, and the total the customer pays picks the
// result, fees included. So when the customer pays the fees, the amount you send must be lower than the
// total you want. A total ending in .13 fails with payment_code_expired after about 1 minute, one ending
// in .09 fails with provider_unavailable straight away, and any other succeeds in about 30 seconds.

// InnBucksTotalExpires is a total, in minor units (5.13), whose payment code expires: the charge fails
// with payment_code_expired after about 1 minute. It is what the customer pays, fees included, not
// necessarily the Amount you send. Documented only.
const InnBucksTotalExpires int64 = 513

// InnBucksTotalUnavailable is a total, in minor units (5.09), for which InnBucks is unavailable: the
// charge fails with provider_unavailable straight away. It is what the customer pays, fees included, not
// necessarily the Amount you send. Documented only.
const InnBucksTotalUnavailable int64 = 509

// EcoCashPayoutSucceeds makes an EcoCash payout or transfer succeed, with recipient John Doe.
// Documented only.
const EcoCashPayoutSucceeds = "772111111"

// EcoCashPayoutSucceedsJaneSmith makes an EcoCash payout or transfer succeed, with recipient Jane Smith.
// Documented only.
const EcoCashPayoutSucceedsJaneSmith = "772111112"

// EcoCashPayoutInsufficientBalance makes an EcoCash payout or transfer fail with insufficient balance
// (on Relay, the recipient can't receive funds). Documented only.
const EcoCashPayoutInsufficientBalance = "772111113"

// EcoCashPayoutTimesOut makes an EcoCash payout or transfer time out. Documented only.
const EcoCashPayoutTimesOut = "772111114"

// EcoCashPayoutNumberNotFound makes an EcoCash payout or transfer fail because the number doesn't exist.
// Documented only.
const EcoCashPayoutNumberNotFound = "772111115"

// EcoCashPayoutUnregistered makes an EcoCash payout or transfer fail because the number isn't
// registered. Documented only.
const EcoCashPayoutUnregistered = "772111116"
