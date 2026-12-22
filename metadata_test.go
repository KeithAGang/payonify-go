package payonify

import (
	"context"
	"maps"
	"testing"
	"testing/synctest"
)

func TestMetadataDecodesAnyValue(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Metadata
	}{
		{`null`, nil},
		{`{}`, Metadata{}},
		{`{"a":"x","b":""}`, Metadata{"a": "x", "b": ""}},
		{`{"a":"q\"é"}`, Metadata{"a": `q"é`}},
		{`{"order_id":5}`, Metadata{"order_id": "5"}},
		{`{"a":1.50,"b":true,"c":null,"d":{"a":1},"e":[1, "2"],"f":12345678901234567890}`,
			Metadata{"a": "1.50", "b": "true", "c": "", "d": `{"a":1}`, "e": `[1, "2"]`, "f": "12345678901234567890"}},
		{`{"a": {"b" : 1} }`, Metadata{"a": `{"b" : 1}`}},
	} {
		var out struct {
			M Metadata `json:"metadata"`
		}
		if err := decodeJSON([]byte(`{"metadata":`+tc.in+`}`), &out); err != nil {
			t.Errorf("%s: %v", tc.in, err)
			continue
		}
		if !maps.Equal(out.M, tc.want) || (out.M == nil) != (tc.want == nil) {
			t.Errorf("%s: got %#v, want %#v", tc.in, out.M, tc.want)
		}
	}
	for _, in := range []string{`"x"`, `5`, `true`, `[]`, `["a"]`} {
		var out struct {
			M Metadata `json:"metadata"`
		}
		err := decodeJSON([]byte(`{"metadata":`+in+`}`), &out)
		field, want, _ := decodeFailure(err)
		// Go 1.27 leaves out the field name when a type's own UnmarshalJSON fails.
		if err == nil || (field != "metadata" && field != "") || want != "map[string]string" {
			t.Errorf("%s: err = %v, field = %q, want = %q", in, err, field, want)
		}
	}
}

func TestMetadataEncodingUnchanged(t *testing.T) {
	b, err := encodeJSON(struct {
		M Metadata `json:"metadata,omitempty"`
	}{Metadata{"a": "5"}})
	if err != nil || string(b) != `{"metadata":{"a":"5"}}` {
		t.Errorf("%s %v", b, err)
	}
}

func TestMetadataInAllWalk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, step{status: 200, body: `{"object":"list","data":[{"id":"ch_2","metadata":{"order_id":5}},{"id":"ch_1","metadata":{"k":"v"}}]}`})
		c := newTestClient(t, f, &jit{})
		var got []string
		for ch, err := range c.Charges.All(context.Background(), nil) {
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, ch.ID+" "+ch.Metadata["order_id"]+ch.Metadata["k"])
		}
		if len(got) != 2 || got[0] != "ch_2 5" || got[1] != "ch_1 v" {
			t.Errorf("got %q", got)
		}
	})
}
