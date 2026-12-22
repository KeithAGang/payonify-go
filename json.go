package payonify

import "github.com/KeithAGang/payonify-go/internal/wire"

func decodeJSON(data []byte, v any) error { return wire.Decode(data, v) }

func encodeJSON(v any) ([]byte, error) { return wire.Encode(v) }

func decodeFailure(err error) (field, want, got string) { return wire.Failure(err) }
