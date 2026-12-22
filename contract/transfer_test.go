package contract

import (
	"os"
	"testing"

	payonify "github.com/KeithAGang/payonify-go"
	"go.yaml.in/yaml/v3"
)

func TestTransferTypesMatchSpec(t *testing.T) {
	sp := loadShared(t)
	checkSchema(t, sp, "Transfer", payonify.Transfer{})
	checkSchema(t, sp, "TransferCreateRequest", payonify.TransferCreateParams{})
	checkSchema(t, sp, "TransferList", payonify.List[payonify.Transfer]{})
	checkSchema(t, sp, "RelayBalance", payonify.RelayBalance{})
	checkSchema(t, sp, "RelayBalancePool", payonify.RelayBalancePool{})
	// The validate endpoint has inline schemas, so they come from the path.
	checkInlineSchema(t, "TransfersValidateRequest", sp.PathSchema("/v1/transfers/validate", "post", "request"),
		payonify.TransferValidateParams{})
	checkInlineSchema(t, "TransfersValidateResponse", sp.PathSchema("/v1/transfers/validate", "post", "200"),
		payonify.RecipientCheck{})
}

func TestTransferEnumsMatchSpec(t *testing.T) {
	sp := loadShared(t)
	checkEnum(t, "Transfer.status", enumStrings(t, sp.Schemas["Transfer"].Properties["status"]), []string{
		string(payonify.TransferStatusPending), string(payonify.TransferStatusSucceeded), string(payonify.TransferStatusFailed),
	})
	checkEnum(t, "TransferCreateRequest.currency", enumStrings(t, sp.Schemas["TransferCreateRequest"].Properties["currency"]), []string{
		string(payonify.CurrencyUSD), string(payonify.CurrencyZWG),
	})
}

// TestTransferListFilterEnumsMatchSpec pins the filter values of GET /v1/transfers. The list's currency filter
// has no enum in the spec, so only the status filter is checked here.
func TestTransferListFilterEnumsMatchSpec(t *testing.T) {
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
	for _, p := range doc.Paths["/v1/transfers"].Get.Parameters {
		enums[p.Name] = p.Schema.Enum
	}
	checkEnum(t, "GET /v1/transfers status", enums["status"], []string{
		string(payonify.TransferStatusPending), string(payonify.TransferStatusSucceeded), string(payonify.TransferStatusFailed),
	})
	if len(enums["currency"]) != 0 {
		t.Errorf("GET /v1/transfers currency now has an enum %v: check it like the status", enums["currency"])
	}
}
