package diagnostics

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
)

// Origin preserves the application line where a returned failure was handled.
// Only static code location is exposed to logs; error text remains private.
type Origin struct {
	err      error
	location string
}

func (e *Origin) Error() string    { return e.err.Error() }
func (e *Origin) Unwrap() error    { return e.err }
func (e *Origin) Location() string { return e.location }

// Location finds the earliest recorded source site in a wrapped error.
func Location(err error) string {
	var origin *Origin
	if errors.As(err, &origin) && origin != nil {
		return origin.location
	}
	return ""
}

// CauseType identifies the underlying failure without exposing its message.
// For errors wrapping multiple causes, the final branch is the operational cause.
func CauseType(err error) string {
	if err == nil {
		return ""
	}
	for depth := 0; depth < 16; depth++ {
		var next error
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			causes := joined.Unwrap()
			if len(causes) > 0 {
				next = causes[len(causes)-1]
			}
		} else {
			next = errors.Unwrap(err)
		}
		if next == nil {
			break
		}
		err = next
	}
	return fmt.Sprintf("%T", err)
}

func At(err error) error { return AtWithSkip(err, 1) }

// AtWithSkip records a caller above a known stack of diagnostic wrappers.
// Only trusted application code should choose skip; it never reads error text.
func AtWithSkip(err error, skip int) error {
	if err == nil {
		return nil
	}
	var existing *Origin
	if errors.As(err, &existing) {
		return err // Keep the earliest recorded application boundary.
	}
	pc, file, line, ok := runtime.Caller(skip + 1)
	if !ok {
		return err
	}
	index := strings.Index(file, "/apps/server/")
	if index < 0 {
		return err
	}
	function := runtime.FuncForPC(pc)
	if function == nil {
		return err
	}
	return &Origin{err: err, location: fmt.Sprintf("%s:%d %s", file[index+1:], line, function.Name())}
}
