package contract

import (
	"os"
	"slices"
	"testing"

	payonify "github.com/KeithAGang/payonify-go"
	"go.yaml.in/yaml/v3"
)

func TestChargeParamsMatchSpec(t *testing.T) {
	sp := loadShared(t)
	checkSchema(t, sp, "ChargeCreateRequest", payonify.ChargeCreateParams{})
	checkSchema(t, sp, "ChargeConfirmRequest", payonify.ChargeConfirmParams{})
	checkSchema(t, sp, "ChargeCancelRequest", payonify.ChargeCancelParams{})
	checkSchema(t, sp, "PaymentMethod", payonify.PaymentMethod{})
}

func TestChargeParamEnumsMatchSpec(t *testing.T) {
	sp := loadShared(t)
	checkEnum(t, "ChargeCreateRequest.source", enumStrings(t, sp.Schemas["ChargeCreateRequest"].Properties["source"]), []string{
		string(payonify.SourcePOS), string(payonify.SourceWeb), string(payonify.SourceMobile), string(payonify.SourceUSSD),
	})
	checkEnum(t, "ChargeCancelRequest.cancellation_reason", enumStrings(t, sp.Schemas["ChargeCancelRequest"].Properties["cancellation_reason"]), []string{
		string(payonify.CancellationReasonDuplicate), string(payonify.CancellationReasonFraudulent),
		string(payonify.CancellationReasonAbandoned), string(payonify.CancellationReasonRequestedByCustomer),
	})
}

func checkEnum(t *testing.T, name string, got, want []string) {
	t.Helper()
	got, want = slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		t.Errorf("%s: spec enum %q, Go consts %q: add or remove a const", name, got, want)
	}
}

// TestChargeListFilterEnumsMatchSpec pins the filter values of GET /v1/charges. The root package's
// TestChargeListFilterSet checks that ChargeListParams.validate accepts exactly these.
func TestChargeListFilterEnumsMatchSpec(t *testing.T) {
	raw, err := os.ReadFile("../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]struct {
			Get struct {
				Parameters []struct {
					Name   string `yaml:"name"`
					Schema struct {
						Enum []string `yaml:"enum"`
					} `yaml:"schema"`
				} `yaml:"parameters"`
			} `yaml:"get"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	enums := map[string][]string{}
	for _, p := range doc.Paths["/v1/charges"].Get.Parameters {
		enums[p.Name] = p.Schema.Enum
	}
	checkEnum(t, "GET /v1/charges status", enums["status"], []string{
		string(payonify.ChargeStatusRequiresPaymentMethod), string(payonify.ChargeStatusRequiresConfirmation),
		string(payonify.ChargeStatusRequiresAuthorization), string(payonify.ChargeStatusPending),
		string(payonify.ChargeStatusSucceeded), string(payonify.ChargeStatusFailed), string(payonify.ChargeStatusCancelled),
	})
	checkEnum(t, "GET /v1/charges currency", enums["currency"], []string{string(payonify.CurrencyUSD), string(payonify.CurrencyZWG)})
}
