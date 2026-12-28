package domain

import "fmt"

// AuditError is the failure to write an audit entry. The read or change it was written with
// shares its transaction, so a change is not stored without it, and a read returns nothing. TaskID is zero for an entry that names
// no task. If the failure is a commit whose answer
// was lost, both may have been stored.
type AuditError struct {
	Action Action
	TaskID TaskID
	Err    error
}

// Error says which entry could not be written, and why.
func (e *AuditError) Error() string {
	if e.TaskID.IsZero() {
		return fmt.Sprintf("auditing %s: %v", e.Action, e.Err)
	}

	return fmt.Sprintf("auditing %s of task %s: %v", e.Action, e.TaskID, e.Err)
}

// Unwrap returns the underlying failure, for errors.Is and errors.As.
func (e *AuditError) Unwrap() error { return e.Err }
