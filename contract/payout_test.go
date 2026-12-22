package contract

import (
	"os"
	"testing"

	payonify "github.com/KeithAGang/payonify-go"
	"go.yaml.in/yaml/v3"
)

func TestPayoutTypesMatchSpec(t *testing.T) {
	sp := loadShared(t)
	checkSchema(t, sp, "Payout", payonify.Payout{})
	checkSchema(t, sp, "PayoutCreateRequest", payonify.PayoutCreateParams{})
	checkSchema(t, sp, "PayoutValidateRequest", payonify.PayoutValidateParams{})
	checkSchema(t, sp, "PayoutValidateResponse", payonify.RecipientCheck{})
	checkSchema(t, sp, "PayoutDestination", payonify.Destination{})
	checkSchema(t, sp, "PayoutList", payonify.List[payonify.Payout]{})
}

func TestPayoutEnumsMatchSpec(t *testing.T) {
	sp := loadShared(t)
	payout := sp.Schemas["Payout"].Properties
	checkEnum(t, "Payout.status", enumStrings(t, payout["status"]), []string{
		string(payonify.PayoutStatusPending), string(payonify.PayoutStatusPaid), string(payonify.PayoutStatusFailed),
	})
	checkEnum(t, "Payout.destination_details.type", enumStrings(t, payout["destination_details"].Properties["type"]), []string{
		string(payonify.PaymentMethodTypeMobileMoney),
	})
	// destination_details.mobile_money.brand is a plain string in Go (EcoCash is the only brand today), so its
	// enum is not mirrored.
	checkEnum(t, "PayoutCreateRequest.currency", enumStrings(t, sp.Schemas["PayoutCreateRequest"].Properties["currency"]), []string{
		string(payonify.CurrencyUSD), string(payonify.CurrencyZWG),
	})
}

// TestPayoutListFilterEnumsMatchSpec pins the filter values of GET /v1/payouts. The root package's
// payout list tests check that PayoutListParams.validate accepts exactly these.
func TestPayoutListFilterEnumsMatchSpec(t *testing.T) {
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
	for _, p := range doc.Paths["/v1/payouts"].Get.Parameters {
		enums[p.Name] = p.Schema.Enum
	}
	checkEnum(t, "GET /v1/payouts status", enums["status"], []string{
		string(payonify.PayoutStatusPending), string(payonify.PayoutStatusPaid), string(payonify.PayoutStatusFailed),
	})
	checkEnum(t, "GET /v1/payouts currency", enums["currency"], []string{string(payonify.CurrencyUSD), string(payonify.CurrencyZWG)})
}
