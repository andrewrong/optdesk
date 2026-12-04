package shared

import (
	"errors"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

const dayLayout = "2006-01-02"

type typedErr struct {
	kind contracts.ErrorKind
	err  error
}

func (e *typedErr) Error() string             { return e.err.Error() }
func (e *typedErr) Unwrap() error             { return e.err }
func (e *typedErr) Kind() contracts.ErrorKind { return e.kind }

func newTypedErr(kind contracts.ErrorKind, format string, a ...any) error {
	return &typedErr{kind: kind, err: fmt.Errorf(format, a...)}
}

// asTypedErr returns err when it is already a contracts.TypedError, else wraps it with kind.
func asTypedErr(err error, kind contracts.ErrorKind) error {
	if _, ok := errors.AsType[contracts.TypedError](err); ok {
		return err
	}
	return &typedErr{kind: kind, err: err}
}

// dayRange parses an inclusive range and returns its first day and its number of days.
func dayRange(from, to contracts.Day) (time.Time, int, error) {
	f, err := time.Parse(dayLayout, string(from))
	if err != nil {
		return time.Time{}, 0, newTypedErr(contracts.Permanent, "shared: bad from day")
	}
	t, err := time.Parse(dayLayout, string(to))
	if err != nil {
		return time.Time{}, 0, newTypedErr(contracts.Permanent, "shared: bad to day")
	}
	n := int(t.Sub(f)/(24*time.Hour)) + 1
	if n < 1 {
		return time.Time{}, 0, newTypedErr(contracts.Permanent, "shared: the range ends before it starts")
	}
	return f, n, nil
}

// inRange reports whether day is within the inclusive range.
func inRange(day, from, to contracts.Day) bool { return day >= from && day <= to }

// isNotServed reports whether err says the adapter has no identifier for the key.
func isNotServed(err error) bool { return errors.Is(err, sources.ErrNotServed) }

// codedErr is a typed error that names the unanswered code of a bar source (sources.CodedError).
type codedErr struct {
	typedErr
	code string
}

func (e *codedErr) ErrorCode() string { return e.code }
