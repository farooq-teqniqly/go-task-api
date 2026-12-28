package http

import (
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

type createTaskRequest struct {
	Title string `json:"title"`
	// OwnerID is a pointer so that leaving it out differs from naming an empty owner.
	OwnerID *string `json:"owner_id"`
}

type taskResponse struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	OwnerID   string `json:"owner_id"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func toTaskResponse(t *domain.Task) taskResponse {
	return taskResponse{
		ID:        t.ID().String(),
		Title:     t.Title().String(),
		Status:    t.Status().String(),
		OwnerID:   t.OwnerID().String(),
		CreatedAt: t.CreatedAt().UTC().Format(time.RFC3339Nano),
		UpdatedAt: t.UpdatedAt().UTC().Format(time.RFC3339Nano),
	}
}

func toTaskResponses(tasks []*domain.Task) []taskResponse {
	out := make([]taskResponse, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, toTaskResponse(t))
	}

	return out
}
