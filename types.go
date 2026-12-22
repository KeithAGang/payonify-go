package payonify

import (
	"fmt"
	"strconv"
	"time"
)

// Currency is the API's currency code. It is an open set in requests and responses: the SDK passes an
// unknown value through. List filters are the exception and take only usd or zwg, because Payonify
// answers an unknown filter value with an empty list instead of an error.
type Currency string

const (
	CurrencyUSD Currency = "usd"
	CurrencyZWG Currency = "zwg"
)

// Amount is a sum of money in minor units, as the API returns it. Requests carry
// the amount and the currency as two flat fields instead.
type Amount struct {
	Value    int64    `json:"value"`
	Currency Currency `json:"currency"`
}

// Bool is a true/false value that the API sends as the string "true" or "false", such as Livemode and
// Paid. It works directly in an if; use bool(x) where a plain bool is needed.
type Bool bool

// UnmarshalJSON accepts "true", "false", true and false. null leaves b unchanged.
func (b *Bool) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case `"true"`, `true`:
		*b = true
	case `"false"`, `false`:
		*b = false
	case `null`:
	default:
		return fmt.Errorf(`want "true", "false", true or false, got %s`, jsonKind(data))
	}
	return nil
}

// jsonKind names the kind of JSON value data is. Errors report only this: the value itself may hold
// customer data.
func jsonKind(data []byte) string {
	if len(data) == 0 {
		return "nothing"
	}
	switch data[0] {
	case '"':
		return "JSON string"
	case '{':
		return "JSON object"
	case '[':
		return "JSON array"
	case 't', 'f':
		return "JSON bool"
	}
	return "JSON number"
}

// Timestamp is an instant the API sends as Unix seconds. Use *Timestamp for a
// nullable field, where nil means "not set".
type Timestamp struct{ time.Time }

// UnmarshalJSON accepts a JSON integer. null leaves t unchanged.
func (t *Timestamp) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	s, err := strconv.ParseInt(string(data), 10, 64)
	if err != nil || data[0] == '+' {
		kind := jsonKind(data)
		if kind == "JSON number" {
			kind = "another JSON number" // a number, but not whole seconds
		}
		return fmt.Errorf("want Unix seconds, got %s", kind)
	}
	t.Time = time.Unix(s, 0).UTC()
	return nil
}

// MarshalJSON writes Unix seconds. A zero Timestamp writes null.
func (t Timestamp) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("null"), nil
	}
	return strconv.AppendInt(nil, t.Unix(), 10), nil
}

// Metadata is the free-form key/value map on a resource. Payonify lets a value be anything, so decoding
// turns a value that isn't a string into its JSON text exactly as sent (5 becomes "5"), and null into "".
type Metadata map[string]string

// UnmarshalJSON accepts an object with values of any kind, or null.
func (m *Metadata) UnmarshalJSON(data []byte) error {
	if string(data) != "null" && (len(data) == 0 || data[0] != '{') {
		var object map[string]string
		return decodeJSON(data, &object) // fails, and says what was found instead of an object
	}
	var values map[string]metadataValue
	if err := decodeJSON(data, &values); err != nil {
		return err
	}
	if values == nil {
		*m = nil
		return nil
	}
	out := make(Metadata, len(values))
	for k, v := range values {
		out[k] = string(v)
	}
	*m = out
	return nil
}

type metadataValue string

func (v *metadataValue) UnmarshalJSON(data []byte) error {
	switch {
	case string(data) == "null":
		*v = ""
	case data[0] == '"':
		var s string
		if err := decodeJSON(data, &s); err != nil {
			return err
		}
		*v = metadataValue(s)
	default:
		*v = metadataValue(data)
	}
	return nil
}

const maxMetadataKeys = 5

func (m Metadata) validate(param string) []Problem {
	if len(m) <= maxMetadataKeys {
		return nil
	}
	return []Problem{{Param: param, Rule: "must have at most 5 keys", Got: fmt.Sprintf("%d keys", len(m))}}
}

// Date is a calendar day as Payonify reads it, in UTC+2. It only goes into query
// strings, for list filters. The zero Date means "no filter".
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// harare is a fixed offset, so no tzdata is needed.
var harare = time.FixedZone("CAT", 2*60*60)

// DateOf returns the calendar day of t in UTC+2.
func DateOf(t time.Time) Date {
	y, m, d := t.In(harare).Date()
	return Date{y, m, d}
}

// String returns YYYY-MM-DD.
func (d Date) String() string { return fmt.Sprintf("%04d-%02d-%02d", d.Year, int(d.Month), d.Day) }

// IsZero reports that no filter is set.
func (d Date) IsZero() bool { return d == Date{} }

func (d Date) validate(param string) []Problem {
	if d.IsZero() {
		return nil
	}
	if d.Year >= 1 && d.Year <= 9999 {
		if t := time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC); t.Month() == d.Month && t.Day() == d.Day {
			return nil
		}
	}
	return []Problem{{Param: param, Rule: "must be a real calendar date", Got: d.String()}}
}
