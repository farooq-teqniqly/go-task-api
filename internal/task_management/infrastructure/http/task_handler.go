// Package http holds the task-management context's HTTP handlers and their request and
// response types.
package http

import (
	"errors"
	nethttp "net/http"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

var (
	// ErrRepositoryRequired is returned by NewTaskHandler when the repository is nil.
	ErrRepositoryRequired = errors.New("task repository is required")
	// ErrClockRequired is returned by NewTaskHandler when the clock function is nil.
	ErrClockRequired = errors.New("clock is required")
)

// TaskHandler serves the task endpoints. It loads, acts on and saves tasks directly
// through its repository; there is no service layer.
type TaskHandler struct {
	repo domain.TaskRepository
	now  func() time.Time
}

// NewTaskHandler returns a handler that stores tasks in repo and reads the current time
// from now. It returns ErrRepositoryRequired if repo is nil and ErrClockRequired if now
// is nil.
func NewTaskHandler(repo domain.TaskRepository, now func() time.Time) (*TaskHandler, error) {
	if repo == nil {
		return nil, ErrRepositoryRequired
	}
	if now == nil {
		return nil, ErrClockRequired
	}

	return &TaskHandler{repo: repo, now: now}, nil
}

// Routes returns the handler's routes as a single http.Handler. They act for the caller that
// NewContext put in the request context, and answer 500 without one. It does not set
// Cache-Control or X-Content-Type-Options itself: those defaults come from the safeheaders
// middleware that run wraps around it, so serve Routes only behind that middleware.
func (h *TaskHandler) Routes() nethttp.Handler {
	mux := nethttp.NewServeMux()
	mux.HandleFunc("POST /tasks", h.create)
	mux.HandleFunc("GET /tasks", h.list)
	mux.HandleFunc("GET /tasks/{id}", h.get)
	mux.HandleFunc("DELETE /tasks/{id}", h.delete)
	mux.HandleFunc("POST /tasks/{id}/complete", h.transition((*domain.Task).Complete))
	mux.HandleFunc("POST /tasks/{id}/reopen", h.transition((*domain.Task).Reopen))

	return mux
}

// create serves POST /tasks. It returns 201 with the new task and a Location header, 400 if
// the body or title is invalid, 401 or 403 if sign-in refuses the caller, 408 if the body is
// not sent in time, 413 if it is too large, 500 on an unexpected failure, and 503 if the token
// cannot be checked.
func (h *TaskHandler) create(w nethttp.ResponseWriter, r *nethttp.Request) {
	owner, err := ownerFrom(r)
	if err != nil {
		fail(w, r, err)
		return
	}

	var req createTaskRequest
	if err := decodeJSON(w, r, &req); err != nil {
		fail(w, r, err)
		return
	}

	title, err := domain.NewTitle(req.Title)
	if err != nil {
		fail(w, r, err)
		return
	}

	task, err := domain.NewTask(title, owner, h.now())
	if err != nil {
		fail(w, r, err)
		return
	}

	if err := h.repo.Add(r.Context(), task); err != nil {
		fail(w, r, err)
		return
	}

	w.Header().Set("Location", "/tasks/"+task.ID().String())
	writeJSON(w, r, nethttp.StatusCreated, toTaskResponse(task))
}

// get serves GET /tasks/{id}. It returns 200 with the task, 400 if the id is malformed, 401 or
// 403 if sign-in refuses the caller, 404 if the caller owns no such task, 500 on an unexpected
// failure, and 503 if the token cannot be checked.
func (h *TaskHandler) get(w nethttp.ResponseWriter, r *nethttp.Request) {
	owner, id, err := ownerAndTaskID(r)
	if err != nil {
		fail(w, r, err)
		return
	}

	task, err := h.repo.GetByID(r.Context(), owner, id)
	if err != nil {
		fail(w, r, err)
		return
	}

	writeJSON(w, r, nethttp.StatusOK, toTaskResponse(task))
}

// list serves GET /tasks. It returns 200 with the caller's tasks in creation order, or an
// empty array if there are none, 401 or 403 if sign-in refuses the caller, 500 on an
// unexpected failure, and 503 if the token cannot be checked.
func (h *TaskHandler) list(w nethttp.ResponseWriter, r *nethttp.Request) {
	owner, err := ownerFrom(r)
	if err != nil {
		fail(w, r, err)
		return
	}

	tasks, err := h.repo.List(r.Context(), owner)
	if err != nil {
		fail(w, r, err)
		return
	}

	writeJSON(w, r, nethttp.StatusOK, toTaskResponses(tasks))
}

// ownerFrom returns the id whose tasks the request acts on: the caller's own.
func ownerFrom(r *nethttp.Request) (domain.OwnerID, error) {
	caller, err := callerFrom(r.Context())
	if err != nil {
		return domain.OwnerID{}, err
	}

	return caller.ID(), nil
}

func ownerAndTaskID(r *nethttp.Request) (domain.OwnerID, domain.TaskID, error) {
	owner, err := ownerFrom(r)
	if err != nil {
		return domain.OwnerID{}, domain.TaskID{}, err
	}

	id, err := domain.ParseTaskID(r.PathValue("id"))
	if err != nil {
		return domain.OwnerID{}, domain.TaskID{}, err
	}

	return owner, id, nil
}

// transition returns the handler for POST /tasks/{id}/complete or /reopen, depending on
// act. It loads the owner's task, applies act at the current time and saves it if that
// changed anything: saving an unchanged copy could overwrite a change made since the load.
// Both transitions are idempotent, so it returns 200 with the task even when nothing changed,
// 400 if the id is malformed, 401 or 403 if sign-in refuses the caller, 404 if the caller owns
// no such task, 500 on an unexpected failure, and 503 if the token cannot be checked.
func (h *TaskHandler) transition(act func(*domain.Task, time.Time)) nethttp.HandlerFunc {
	return func(w nethttp.ResponseWriter, r *nethttp.Request) {
		owner, id, err := ownerAndTaskID(r)
		if err != nil {
			fail(w, r, err)
			return
		}

		task, err := h.repo.GetByID(r.Context(), owner, id)
		if err != nil {
			fail(w, r, err)
			return
		}

		before := *task
		act(task, h.now())

		if *task != before {
			if err := h.repo.Save(r.Context(), task); err != nil {
				fail(w, r, err)
				return
			}
		}

		writeJSON(w, r, nethttp.StatusOK, toTaskResponse(task))
	}
}

// delete serves DELETE /tasks/{id}. It returns 204 with no body, 400 if the id is malformed,
// 401 or 403 if sign-in refuses the caller, 404 if the caller owns no such task, 500 on an
// unexpected failure, and 503 if the token cannot be checked.
func (h *TaskHandler) delete(w nethttp.ResponseWriter, r *nethttp.Request) {
	owner, id, err := ownerAndTaskID(r)
	if err != nil {
		fail(w, r, err)
		return
	}

	if err := h.repo.Delete(r.Context(), owner, id); err != nil {
		fail(w, r, err)
		return
	}

	w.WriteHeader(nethttp.StatusNoContent)
}
