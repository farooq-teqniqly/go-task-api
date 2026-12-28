package main

import (
	"context"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
	userdomain "github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
)

// userDirectory answers the task management context's questions about users from the user
// management context's repository. Like taskCaller, it is a seam between the two.
type userDirectory struct{ users userdomain.UserRepository }

// IsKnown reports whether the user management context has recorded a user with this id.
func (d userDirectory) IsKnown(ctx context.Context, id domain.OwnerID) (bool, error) {
	if id.IsZero() {
		return false, domain.ErrOwnerIDRequired
	}
	userID, err := userdomain.ParseUserID(id.String())
	if err != nil {
		return false, err
	}

	return d.users.UserExists(ctx, userID)
}
