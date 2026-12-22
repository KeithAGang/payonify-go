package contract

import (
	"os"
	"testing"

	payonify "github.com/KeithAGang/payonify-go"
	"go.yaml.in/yaml/v3"
)

func TestRefundTypesMatchSpec(t *testing.T) {
	sp := loadShared(t)
	checkSchema(t, sp, "Refund", payonify.Refund{})
	checkSchema(t, sp, "RefundCreateRequest", payonify.RefundCreateParams{})
	checkSchema(t, sp, "RefundList", payonify.List[payonify.Refund]{})
}

func TestRefundEnumsMatchSpec(t *testing.T) {
	sp := loadShared(t)
	refund := sp.Schemas["Refund"].Properties
	checkEnum(t, "Refund.status", enumStrings(t, refund["status"]), []string{
		string(payonify.RefundStatusProcessing), string(payonify.RefundStatusSucceeded), string(payonify.RefundStatusFailed),
	})
	checkEnum(t, "Refund.refund_details.type", enumStrings(t, refund["refund_details"].Properties["type"]), []string{
		string(payonify.PaymentMethodTypeMobileMoney), string(payonify.PaymentMethodTypeCard),
	})
}

// TestRefundListFilterEnumsMatchSpec pins the filter values of GET /v1/refunds. The root package's
// TestRefundListFilterSet checks that RefundListParams.validate accepts exactly these.
func TestRefundListFilterEnumsMatchSpec(t *testing.T) {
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
	for _, p := range doc.Paths["/v1/refunds"].Get.Parameters {
		enums[p.Name] = p.Schema.Enum
	}
	checkEnum(t, "GET /v1/refunds status", enums["status"], []string{
		string(payonify.RefundStatusProcessing), string(payonify.RefundStatusSucceeded), string(payonify.RefundStatusFailed),
	})
	checkEnum(t, "GET /v1/refunds currency", enums["currency"], []string{string(payonify.CurrencyUSD), string(payonify.CurrencyZWG)})
}
