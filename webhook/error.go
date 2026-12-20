package webhook

import (
	"errors"
	"fmt"
	"time"
)

// Kind says which check a delivery failed.
type Kind int

const (
	KindInvalidConfig     Kind = iota + 1 // the secret or an option is wrong; nothing was checked
	KindMalformedHeader                   // the Payonify-Signature header can't be read
	KindSignatureMismatch                 // no v1 signature matches: wrong secret, altered body, or a forgery
	KindOutsideTolerance                  // t is too far from now
	KindWrongType                         // an Event accessor doesn't match the event's type
)

func (k Kind) String() string {
	switch k {
	case KindInvalidConfig:
		return "invalid config"
	case KindMalformedHeader:
		return "malformed header"
	case KindSignatureMismatch:
		return "signature mismatch"
	case KindOutsideTolerance:
		return "outside tolerance"
	case KindWrongType:
		return "wrong type"
	}
	return fmt.Sprintf("Kind(%d)", int(k))
}

// One sentinel per Kind, for errors.Is.
var (
	ErrInvalidConfig     = errors.New("webhook: invalid config")
	ErrMalformedHeader   = errors.New("webhook: malformed header")
	ErrSignatureMismatch = errors.New("webhook: signature mismatch")
	ErrOutsideTolerance  = errors.New("webhook: outside tolerance")
	ErrWrongType         = errors.New("webhook: wrong event type")
)

// Error is why a delivery was refused. Its fields never hold the secret, a signature or the body.
type Error struct {
	Op        string        // "Verify", "ConstructEvent" or "Event.Charge"
	Kind      Kind          // which check failed
	Rule      string        // the rule that failed, in words
	Skew      time.Duration // KindOutsideTolerance only: now - t, positive when t is in the past
	Tolerance time.Duration // KindOutsideTolerance only
}

func (e *Error) Error() string {
	return "webhook: " + e.Op + ": " + e.Kind.String() + ": " + e.Rule
}

// Is reports whether target is the sentinel for e.Kind, and no other.
func (e *Error) Is(target error) bool {
	switch e.Kind {
	case KindInvalidConfig:
		return target == ErrInvalidConfig
	case KindMalformedHeader:
		return target == ErrMalformedHeader
	case KindSignatureMismatch:
		return target == ErrSignatureMismatch
	case KindOutsideTolerance:
		return target == ErrOutsideTolerance
	case KindWrongType:
		return target == ErrWrongType
	}
	return false
}
