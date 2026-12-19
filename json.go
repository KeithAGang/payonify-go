package payonify

import (
	"encoding/json"
	"errors"
)

// decodeJSON is the only place the SDK decodes JSON, so the move to
// encoding/json/v2 stays in this file.
func decodeJSON(data []byte, v any) error { return json.Unmarshal(data, v) }

// encodeJSON is the only place the SDK encodes JSON.
func encodeJSON(v any) ([]byte, error) { return json.Marshal(v) }

// decodeFailure says which field a decode error is about, what Go type was wanted and what JSON was found.
// It returns empty strings for errors that are not type mismatches.
func decodeFailure(err error) (field, want, got string) {
	var e *json.UnmarshalTypeError
	if errors.As(err, &e) {
		return e.Field, e.Type.String(), "JSON " + e.Value
	}
	return "", "", ""
}
