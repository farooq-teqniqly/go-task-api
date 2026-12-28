package domain

import "fmt"

// AuditError is the failure to write an audit entry. The change it was written with has not
// happened either.
type AuditError struct {
	Action Action
	TaskID TaskID
	Err    error
}

// Error says which entry could not be written, and why.
func (e *AuditError) Error() string {
	return fmt.Sprintf("auditing %s of task %s: %v", e.Action, e.TaskID, e.Err)
}

// Unwrap returns the underlying failure, for errors.Is and errors.As.
func (e *AuditError) Unwrap() error { return e.Err }
