package contract

import (
	"slices"
	"testing"

	payonify "github.com/KeithAGang/payonify-go"
)

func TestChargeTypesMatchSpec(t *testing.T) {
	sp := loadShared(t)
	checkSchema(t, sp, "Charge", payonify.Charge{})
	checkSchema(t, sp, "Shipping", payonify.Shipping{})
	checkSchema(t, sp, "ChargeList", payonify.List[payonify.Charge]{})
}

// enumStrings returns the non-null values of an enum.
func enumStrings(t *testing.T, s *Schema) []string {
	t.Helper()
	var out []string
	for _, v := range s.Enum {
		if v == nil {
			continue
		}
		str, ok := v.(string)
		if !ok {
			t.Fatalf("enum value %#v is not a string", v)
		}
		out = append(out, str)
	}
	return out
}

func TestChargeEnumsMatchSpec(t *testing.T) {
	sp := loadShared(t)
	charge := sp.Schemas["Charge"].Properties
	tests := []struct {
		name string
		spec *Schema
		want []string
	}{
		{"Charge.status", charge["status"], []string{
			string(payonify.ChargeStatusRequiresPaymentMethod), string(payonify.ChargeStatusRequiresConfirmation),
			string(payonify.ChargeStatusRequiresAuthorization), string(payonify.ChargeStatusProcessing),
			string(payonify.ChargeStatusPending), string(payonify.ChargeStatusSucceeded),
			string(payonify.ChargeStatusFailed), string(payonify.ChargeStatusCancelled),
		}},
		{"Charge.cancellation_reason", charge["cancellation_reason"], []string{
			string(payonify.CancellationReasonDuplicate), string(payonify.CancellationReasonFraudulent),
			string(payonify.CancellationReasonAbandoned), string(payonify.CancellationReasonRequestedByCustomer),
		}},
		{"Charge.payment_method", charge["payment_method"], []string{
			string(payonify.PaymentMethodTypeMobileMoney), string(payonify.PaymentMethodTypeCard),
		}},
		{"Charge.payment_method_details.type", charge["payment_method_details"].Properties["type"], []string{
			string(payonify.PaymentMethodTypeMobileMoney), string(payonify.PaymentMethodTypeCard),
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := enumStrings(t, tt.spec)
			slices.Sort(got)
			want := slices.Sorted(slices.Values(tt.want))
			if !slices.Equal(got, want) {
				t.Errorf("spec enum %q, Go consts %q: add or remove a const", got, want)
			}
		})
	}
}
