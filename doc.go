// Package payonify is a Go client for the Payonify payments API, which
// accepts and sends money in Zimbabwe through EcoCash, OneMoney, InnBucks,
// O'mari and cards.
//
// Create a [Client] with [New], then call its services, such as Client.Charges.
// Money is always an int64 in minor units: 1000 is $10.00.
//
// This package is pre-release (v0), and its API may change in any release
// before v1.0.0. Payouts, transfers, reversals, InnBucks, O'mari and card
// payments aren't proven against the real API yet; the README lists what is.
//
// API reference: https://docs.payonify.com
package payonify
