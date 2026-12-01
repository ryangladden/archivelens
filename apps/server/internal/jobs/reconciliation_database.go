package jobs

// ReconciliationDatabaseError identifies the failing store operation. The
// underlying cause remains available to errors.Is/As but must not be logged.
type ReconciliationDatabaseError struct {
	Operation string
	Err       error
}

func (e *ReconciliationDatabaseError) Error() string {
	return "reconciliation database operation failed"
}
func (e *ReconciliationDatabaseError) Unwrap() error { return e.Err }
