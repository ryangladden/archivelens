package diagnostics

// ValidationFailure labels only post-HTTP Go validation of a successful
// Discovery worker response. The wrapped sentinel remains available to callers.
// Stage and Reason are fixed at the call site; never derive them from model text.
type ValidationFailure struct {
	Stage, Reason string
	Cause         error
}

func (e *ValidationFailure) Error() string { return "Discovery worker response validation failed" }
func (e *ValidationFailure) Unwrap() error { return e.Cause }
