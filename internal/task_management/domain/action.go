package domain

import "strconv"

// Action is what a caller does to a task, as audit entries record it. The zero value is not
// an action.
type Action int

const (
	// CreateAction adds a task.
	CreateAction Action = iota + 1
	// CompleteAction marks a task done.
	CompleteAction
	// ReopenAction marks a task open again.
	ReopenAction
	// DeleteAction removes a task.
	DeleteAction
)

// String returns the action name in lowercase, or Action(n) for an unknown value.
func (a Action) String() string {
	switch a {
	case CreateAction:
		return "create"
	case CompleteAction:
		return "complete"
	case ReopenAction:
		return "reopen"
	case DeleteAction:
		return "delete"
	}

	return "Action(" + strconv.Itoa(int(a)) + ")"
}

func (a Action) isKnown() bool { return a >= CreateAction && a <= DeleteAction }
