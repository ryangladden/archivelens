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

func At(err error) error {
	if err == nil {
		return nil
	}
	var existing *Origin
	if errors.As(err, &existing) {
		return err // Keep the earliest recorded application boundary.
	}
	pc, file, line, ok := runtime.Caller(1)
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
