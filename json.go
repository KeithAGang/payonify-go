package payonify

import "encoding/json"

// decodeJSON is the only place the SDK decodes JSON, so the move to
// encoding/json/v2 stays in this file.
func decodeJSON(data []byte, v any) error { return json.Unmarshal(data, v) }

// encodeJSON is the only place the SDK encodes JSON.
func encodeJSON(v any) ([]byte, error) { return json.Marshal(v) }
