package payonify

import (
	"encoding/json"
	"reflect"
	"strconv"
	"testing"
	"time"
)

func TestCurrencyDecode(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want Currency
	}{{`"usd"`, CurrencyUSD}, {`"zwg"`, CurrencyZWG}, {`"eur"`, Currency("eur")}} {
		var c Currency
		if err := decodeJSON([]byte(tt.in), &c); err != nil {
			t.Errorf("%s: unexpected error %v", tt.in, err)
		} else if c != tt.want {
			t.Errorf("%s: got %q, want %q", tt.in, c, tt.want)
		}
	}
}

func TestAmountDecode(t *testing.T) {
	var a Amount
	if err := decodeJSON([]byte(`{"value":6896,"currency":"usd"}`), &a); err != nil {
		t.Fatalf("unexpected error %v", err)
	}
	if want := (Amount{6896, CurrencyUSD}); a != want {
		t.Errorf("got %+v, want %+v", a, want)
	}
	var f Amount
	if err := decodeJSON([]byte(`{"value":68.96,"currency":"usd"}`), &f); err == nil {
		t.Errorf("float value decoded without error: %+v", f)
	}
}

func TestBoolUnmarshal(t *testing.T) {
	ok := []struct {
		in   string
		want Bool
	}{{`"true"`, true}, {`"false"`, false}, {`true`, true}, {`false`, false}}
	for _, tt := range ok {
		var b Bool
		if err := b.UnmarshalJSON([]byte(tt.in)); err != nil {
			t.Errorf("%s: unexpected error %v", tt.in, err)
		} else if b != tt.want {
			t.Errorf("%s: got %v, want %v", tt.in, b, tt.want)
		}
	}
	prior := Bool(true)
	if err := prior.UnmarshalJSON([]byte(`null`)); err != nil || !prior {
		t.Errorf("null: got %v, err %v; want unchanged true", prior, err)
	}
	for in, got := range map[string]string{`"yes"`: "JSON string", `"True"`: "JSON string", `1`: "JSON number", `""`: "JSON string", `"tru"`: "JSON string"} {
		var b Bool
		err := b.UnmarshalJSON([]byte(in))
		want := `want "true", "false", true or false, got ` + got
		if err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %q", in, err, want)
		}
	}
}

func TestBoolInStruct(t *testing.T) {
	var v struct {
		Livemode Bool `json:"livemode"`
	}
	if err := decodeJSON([]byte(`{"livemode":"false"}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.Livemode {
		t.Error(`"false" decoded as true`)
	}
	if err := decodeJSON([]byte(`{"livemode":true}`), &v); err != nil {
		t.Fatal(err)
	}
	if !v.Livemode {
		t.Error("true decoded as false")
	}
}

func TestBoolMarshal(t *testing.T) {
	got, err := json.Marshal(Bool(true))
	if err != nil || string(got) != "true" {
		t.Errorf("got %s, err %v; want true", got, err)
	}
}

func TestTimestampUnmarshal(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want time.Time
	}{
		{`1746523352`, time.Unix(1746523352, 0).UTC()},
		{`0`, time.Unix(0, 0).UTC()},
	} {
		var ts Timestamp
		if err := ts.UnmarshalJSON([]byte(tt.in)); err != nil {
			t.Errorf("%s: unexpected error %v", tt.in, err)
			continue
		}
		if !ts.Equal(tt.want) || ts.Location() != time.UTC {
			t.Errorf("%s: got %v (%v), want %v UTC", tt.in, ts.Time, ts.Location(), tt.want)
		}
	}
	prior := Timestamp{time.Unix(5, 0).UTC()}
	if err := prior.UnmarshalJSON([]byte(`null`)); err != nil || prior.Unix() != 5 {
		t.Errorf("null: got %v, err %v; want unchanged", prior.Time, err)
	}
	const notWhole = "another JSON number"
	for in, got := range map[string]string{`"1746523352"`: "JSON string", `1.5`: notWhole, `1e3`: notWhole, `99999999999999999999`: notWhole, `true`: "JSON bool"} {
		var ts Timestamp
		err := ts.UnmarshalJSON([]byte(in))
		want := `want Unix seconds, got ` + got
		if err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %q", in, err, want)
		}
	}
}

func TestTimestampMarshal(t *testing.T) {
	ts := Timestamp{time.Unix(1746523352, 0).UTC()}
	b, err := json.Marshal(ts)
	if err != nil || string(b) != "1746523352" {
		t.Fatalf("got %s, err %v; want 1746523352", b, err)
	}
	var back Timestamp
	if err := decodeJSON(b, &back); err != nil || !back.Equal(ts.Time) {
		t.Errorf("round trip: got %v, err %v", back.Time, err)
	}
	b, err = json.Marshal(Timestamp{})
	if err != nil || string(b) != "null" {
		t.Errorf("zero: got %s, err %v; want null", b, err)
	}
}

func TestNullableTimestamp(t *testing.T) {
	var v struct {
		CancelledAt *Timestamp `json:"cancelled_at"`
	}
	if err := decodeJSON([]byte(`{"cancelled_at":null}`), &v); err != nil || v.CancelledAt != nil {
		t.Errorf("null: got %v, err %v; want nil", v.CancelledAt, err)
	}
	if err := decodeJSON([]byte(`{"cancelled_at":1746523352}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.CancelledAt == nil || v.CancelledAt.Unix() != 1746523352 {
		t.Errorf("got %v, want 1746523352", v.CancelledAt)
	}
}

func TestMetadataValidate(t *testing.T) {
	mk := func(n int) Metadata {
		m := Metadata{}
		for i := range n {
			m["k"+strconv.Itoa(i)] = "v"
		}
		return m
	}
	for name, m := range map[string]Metadata{"nil": nil, "0": mk(0), "5": mk(5)} {
		if got := m.validate("metadata"); got != nil {
			t.Errorf("%s keys: got %v, want nil", name, got)
		}
	}
	want := []Problem{{Param: "metadata", Rule: "must have at most 5 keys", Got: "6 keys"}}
	if got := mk(6).validate("metadata"); !reflect.DeepEqual(got, want) {
		t.Errorf("6 keys: got %v, want %v", got, want)
	}
}

func TestDateOf(t *testing.T) {
	utcm5 := time.FixedZone("EST", -5*60*60)
	for _, tt := range []struct {
		name string
		in   time.Time
		want Date
	}{
		{"just before midnight CAT", time.Date(2026, 12, 18, 21, 59, 59, 0, time.UTC), Date{2026, 12, 18}},
		{"midnight CAT", time.Date(2026, 12, 18, 22, 0, 0, 0, time.UTC), Date{2026, 12, 19}},
		{"UTC-5 wall clock 17:00 is 00:00 CAT next day", time.Date(2026, 12, 18, 17, 0, 0, 0, utcm5), Date{2026, 12, 19}},
		{"year rollover", time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC), Date{2027, 1, 1}},
	} {
		if got := DateOf(tt.in); got != tt.want {
			t.Errorf("%s: got %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

func TestDateString(t *testing.T) {
	for _, tt := range []struct {
		in   Date
		want string
	}{{Date{2026, 1, 5}, "2026-01-05"}, {Date{999, 12, 31}, "0999-12-31"}} {
		if got := tt.in.String(); got != tt.want {
			t.Errorf("%+v: got %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestDateValidate(t *testing.T) {
	for _, d := range []Date{{2026, 12, 19}, {2028, 2, 29}, {}} {
		if got := d.validate("created_gte"); got != nil {
			t.Errorf("%+v: got %v, want nil", d, got)
		}
	}
	for _, d := range []Date{{2026, 2, 30}, {2027, 2, 29}, {2026, 13, 1}, {2026, 0, 10}, {0, 1, 1}, {10000, 1, 1}} {
		want := []Problem{{Param: "created_gte", Rule: "must be a real calendar date", Got: d.String()}}
		if got := d.validate("created_gte"); !reflect.DeepEqual(got, want) {
			t.Errorf("%+v: got %v, want %v", d, got, want)
		}
	}
}

func FuzzBoolUnmarshal(f *testing.F) {
	for _, s := range []string{`"true"`, `"false"`, `true`, `false`, `null`, `"yes"`, `"True"`, `1`, `""`, `"tru"`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var b Bool
		if b.UnmarshalJSON(data) != nil {
			return
		}
		enc, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		var back Bool
		if err := back.UnmarshalJSON(enc); err != nil || back != b {
			t.Fatalf("round trip of %q: got %v, err %v, want %v", data, back, err, b)
		}
	})
}

func FuzzTimestampUnmarshal(f *testing.F) {
	for _, s := range []string{`1746523352`, `0`, `null`, `"1746523352"`, `1.5`, `1e3`, `99999999999999999999`, `true`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var ts Timestamp
		if ts.UnmarshalJSON(data) != nil || ts.IsZero() {
			return
		}
		enc, err := ts.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		var back Timestamp
		if err := back.UnmarshalJSON(enc); err != nil || back.Unix() != ts.Unix() {
			t.Fatalf("round trip of %q via %s: got %v, err %v", data, enc, back.Unix(), err)
		}
	})
}
