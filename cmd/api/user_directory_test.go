package main

import (
	"context"
	"errors"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

func TestUserDirectory_IsKnown_ZeroID_ReturnsError(t *testing.T) {
	t.Parallel()

	known, err := userDirectory{}.IsKnown(context.Background(), domain.OwnerID{})

	if known || !errors.Is(err, domain.ErrOwnerIDRequired) {
		t.Errorf("IsKnown = %t, %v; want ErrOwnerIDRequired", known, err)
	}
}
