package domain_test

import (
	"errors"
	"testing"

	"github.com/farooq-teqniqly/go-task-api/internal/user_management/domain"
)

func TestNewUser_Arguments_ReturnsUserOrError(t *testing.T) {
	t.Parallel()
	id := domain.NewUserID()
	email, err := domain.NewEmail("ada@example.com")
	if err != nil {
		t.Fatalf("NewEmail: %v", err)
	}
	tests := map[string]struct {
		id    domain.UserID
		email domain.Email
		want  error
	}{
		"both given": {id: id, email: email},
		"zero id":    {email: email, want: domain.ErrUserIDRequired},
		"zero email": {id: id, want: domain.ErrEmailRequired},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			user, err := domain.NewUser(tt.id, tt.email)

			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if tt.want == nil && (user.ID() != tt.id || user.Email() != tt.email) {
				t.Errorf("user = %v, want %v and %v", user, tt.id, tt.email)
			}
		})
	}
}
