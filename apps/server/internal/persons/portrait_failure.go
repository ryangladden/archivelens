package persons

// PortraitFailure identifies one trusted Go operation and keeps its original
// cause for errors.Is/As. Error text is safe even when printed accidentally.
type PortraitFailure struct {
	Operation, Variant, Category string
	Status                       int
	Err                          error
}

func (f *PortraitFailure) Error() string { return "portrait processing unavailable or incomplete" }
func (f *PortraitFailure) Unwrap() error { return f.Err }
func portraitFailure(operation, variant, category string, status int, err error) error {
	return &PortraitFailure{Operation: operation, Variant: variant, Category: category, Status: status, Err: err}
}

// ValidatorCallError is an outbound HTTP boundary, not evidence of invalid image
// content. Status is the actual response status, or zero for transport failure.
type ValidatorCallError struct {
	Status int
	Err    error
}

func (e *ValidatorCallError) Error() string { return "portrait validator unavailable" }
func (e *ValidatorCallError) Unwrap() error { return e.Err }
