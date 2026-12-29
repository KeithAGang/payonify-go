# Human review

Most of this SDK was written by AI ([how it was built](../README.md#how-this-was-built)), and its tests were too. This page tracks which parts a person has read in full and can explain. The riskiest parts come first.

| Part | Check that | Reviewed by |
| --- | --- | --- |
| [`send.go`](../send.go), [`transport.go`](../transport.go), [`response.go`](../response.go) | a retry can never charge twice, and an unclear result is never reported as a failure | Nobody yet |
| [`webhook/verify.go`](../webhook/verify.go) | a forged or old webhook is always refused | Nobody yet |
| [`client.go`](../client.go), [`error.go`](../error.go), [`errfmt.go`](../errfmt.go), [`internal/wire`](../internal/wire) | keys and customer details never reach an error or a log line, except where the README says so | Nobody yet |
| [`charge_service.go`](../charge_service.go), [`charge_params.go`](../charge_params.go), [`charge.go`](../charge.go) | amounts, currencies and phone numbers are sent as given | Nobody yet |
| [`refund_service.go`](../refund_service.go), [`checkout_service.go`](../checkout_service.go), [`webhook/event.go`](../webhook/event.go) | refunds and checkout events mean what the docs say | Nobody yet |
| [`payout_service.go`](../payout_service.go), [`transfer_service.go`](../transfer_service.go), [`reversal_service.go`](../reversal_service.go) | money goes out once, to the right number (never run against Payonify) | Nobody yet |
| [`list.go`](../list.go), [`payonifytest`](../payonifytest) | paging ends, and the fake server doesn't hide mistakes | Nobody yet |

Reviewed one? Open a pull request that adds your name, the date and the commit you read, such as `Rudo M., 2027-01-08, eb2d6cf`. If you found problems, open an issue for each one first.

A review covers the commit it names. When a part changes in a way that affects its check, its row goes back to "Nobody yet".
