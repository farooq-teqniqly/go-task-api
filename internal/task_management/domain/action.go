package domain

import "strconv"

// Action is what a caller does with a task, or with a list of them, as audit entries record it. The zero value is not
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
	// GetAction reads one task.
	GetAction
	// ListAction reads the tasks in a scope.
	ListAction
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
	case GetAction:
		return "get"
	case ListAction:
		return "list"
	}

	return "Action(" + strconv.Itoa(int(a)) + ")"
}

func (a Action) isKnown() bool { return a >= CreateAction && a <= ListAction }
