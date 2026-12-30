// Package http holds the task-management context's HTTP handlers and their request and
// response types.
package http

import (
	"context"
	"errors"
	"fmt"
	nethttp "net/http"
	"net/url"
	"time"

	"github.com/farooq-teqniqly/go-task-api/internal/task_management/domain"
)

var (
	// ErrRepositoryRequired is returned by NewTaskHandler when the repository is nil.
	ErrRepositoryRequired = errors.New("task repository is required")
	// ErrUserDirectoryRequired is returned by NewTaskHandler when the user directory is nil.
	ErrUserDirectoryRequired = errors.New("user directory is required")
	// ErrClockRequired is returned by NewTaskHandler when the clock function is nil.
	ErrClockRequired = errors.New("clock is required")
)

// TaskHandler serves the task endpoints. It loads, acts on and saves tasks directly
// through its repository; there is no service layer.
type TaskHandler struct {
	repo  domain.TaskRepository
	users domain.UserDirectory
	now   func() time.Time
}

// NewTaskHandler returns a handler that stores tasks in repo, checks the owners that
// administrators name against users, and reads the current time from now. It returns
// ErrRepositoryRequired, ErrUserDirectoryRequired or ErrClockRequired if that argument is
// nil.
func NewTaskHandler(repo domain.TaskRepository, users domain.UserDirectory, now func() time.Time) (*TaskHandler, error) {
	if repo == nil {
		return nil, ErrRepositoryRequired
	}
	if users == nil {
		return nil, ErrUserDirectoryRequired
	}
	if now == nil {
		return nil, ErrClockRequired
	}

	return &TaskHandler{repo: repo, users: users, now: now}, nil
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
	mux.HandleFunc("POST /tasks/{id}/complete", h.transition(domain.CompleteAction, (*domain.Task).Complete))
	mux.HandleFunc("POST /tasks/{id}/reopen", h.transition(domain.ReopenAction, (*domain.Task).Reopen))

	return mux
}

// create serves POST /tasks. It returns 201 with the new task and a Location header, 400 if
// the Idempotency-Key header, body, title or owner_id is invalid, 401 or 403 if sign-in refuses
// the caller, 403 if a subscriber names another owner, 408 if the body is not sent in time, 409
// if a request with the same key is still running, 413 if the body is too large, 422 if the
// named owner is not a known user or the key was used for a different request, 500 on an
// unexpected failure, including an audit entry that cannot be written, and 503 if the token
// cannot be checked. A repeat of a key gets the first 201 again, with Idempotent-Replayed.
func (h *TaskHandler) create(w nethttp.ResponseWriter, r *nethttp.Request) {
	caller, err := callerFrom(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}

	key, err := idempotencyKey(r.Header)
	if err != nil {
		fail(w, r, err)
		return
	}

	var req createTaskRequest
	if err := decodeJSON(w, r, &req); err != nil {
		fail(w, r, err)
		return
	}

	now := h.now()
	attempt, err := domain.NewAttempt(caller, domain.CreateAction, now)
	if err != nil {
		fail(w, r, err)
		return
	}

	// Looked up before the task is stored, because a keyed creation may make the task inside a
	// transaction. The answer, and any failure, counts only if a task is to be made.
	owner, ownerErr := h.ownerFor(r.Context(), req.OwnerID, caller)
	newTask := func() (*domain.Task, error) {
		title, err := domain.NewTitle(req.Title)
		if err != nil {
			return nil, err
		}
		if ownerErr != nil {
			return nil, ownerErr
		}

		return domain.NewTask(title, owner, now)
	}

	if key.IsZero() {
		err = h.add(r.Context(), w, r, newTask, attempt)
	} else {
		err = h.addOnce(r.Context(), w, r, domain.KeyedCreation{
			Key:     key,
			Request: domain.NewRequestFingerprint(domain.SentTitle(req.Title), (*domain.SentOwner)(req.OwnerID)),
			New:     newTask,
		}, attempt)
	}
	if errors.Is(err, errOwnerForbidden) {
		err = h.refuseOwner(r.Context(), owner, attempt)
	}
	if err != nil {
		fail(w, r, err)
	}
}

// add is create for POST /tasks without an Idempotency-Key. It writes the 201, or returns the
// error that create answers with.
func (h *TaskHandler) add(ctx context.Context, w nethttp.ResponseWriter, r *nethttp.Request,
	newTask func() (*domain.Task, error), attempt domain.Attempt,
) error {
	task, err := newTask()
	if err != nil {
		return err
	}
	if err := h.repo.Add(ctx, task, attempt); err != nil {
		return err
	}

	writeCreated(w, r, task)

	return nil
}

// addOnce is create for POST /tasks with an Idempotency-Key. It writes the 201, new or
// replayed, or returns the error that create answers with: 409 while the key is in use and 422
// if it was used for a different request, besides those of add.
func (h *TaskHandler) addOnce(ctx context.Context, w nethttp.ResponseWriter, r *nethttp.Request,
	creation domain.KeyedCreation, attempt domain.Attempt,
) error {
	outcome, err := h.repo.AddOnce(ctx, creation, attempt)
	if err != nil {
		return err
	}

	switch o := outcome.(type) {
	case domain.Created:
		writeCreated(w, r, o.Task)
	case domain.Replayed:
		w.Header().Set(replayedHeader, "true")
		writeCreated(w, r, o.Task)
	case domain.KeyReused:
		return errKeyReused
	case domain.CreationInProgress:
		return errCreationInProgress
	default:
		return fmt.Errorf("unknown outcome %T of a keyed creation", o)
	}

	return nil
}

func writeCreated(w nethttp.ResponseWriter, r *nethttp.Request, task *domain.Task) {
	w.Header().Set("Location", "/tasks/"+task.ID().String())
	writeJSON(w, r, nethttp.StatusCreated, toTaskResponse(task))
}

// get serves GET /tasks/{id}. It returns 200 with the task, 400 if the id is malformed, 401 or
// 403 if sign-in refuses the caller, 404 if there is no such task or a subscriber does not own
// it, 500 on an unexpected failure, including an audit entry that cannot be written, and 503
// if the token cannot be checked.
func (h *TaskHandler) get(w nethttp.ResponseWriter, r *nethttp.Request) {
	caller, id, err := callerAndTaskID(r)
	if err != nil {
		fail(w, r, err)
		return
	}

	attempt, err := domain.NewAttempt(caller, domain.GetAction, h.now())
	if err != nil {
		fail(w, r, err)
		return
	}

	task, err := h.repo.GetByID(r.Context(), caller.Scope(), id, attempt)
	if err != nil {
		fail(w, r, err)
		return
	}

	writeJSON(w, r, nethttp.StatusOK, toTaskResponse(task))
}

// list serves GET /tasks. It returns 200 with the tasks in creation order, or an empty array
// if there are none: every task for an administrator, the caller's own for a subscriber, and
// only the named owner's with ?owner=. It returns 400 if the query string or owner is
// malformed, owner is repeated or there is any other parameter, 401 or 403 if sign-in refuses the caller, 403 if a
// subscriber names another owner, 500 on an unexpected failure, including an audit entry that
// cannot be written, and 503 if the token cannot be checked.
func (h *TaskHandler) list(w nethttp.ResponseWriter, r *nethttp.Request) {
	caller, err := callerFrom(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	attempt, err := domain.NewAttempt(caller, domain.ListAction, h.now())
	if err != nil {
		fail(w, r, err)
		return
	}
	scope, err := h.listScope(r.Context(), r.URL.RawQuery, attempt)
	if err != nil {
		fail(w, r, err)
		return
	}

	tasks, err := h.repo.List(r.Context(), scope, attempt)
	if err != nil {
		fail(w, r, err)
		return
	}

	writeJSON(w, r, nethttp.StatusOK, toTaskResponses(tasks))
}

// listScope returns which tasks a list request asks for, auditing the refusal of an owner the
// caller may not name. The query string is parsed here
// because URL.Query drops what it cannot parse, and other parameter names are refused: either
// would widen an administrator's filtered or misspelled request to every task.
func (h *TaskHandler) listScope(ctx context.Context, rawQuery string, attempt domain.Attempt) (domain.Scope, error) {
	caller := attempt.By()
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil, errBadQuery
	}
	named, ok := query["owner"]
	if len(query) > 1 || (len(query) == 1 && !ok) {
		return nil, errBadQuery
	}
	if !ok {
		return caller.Scope(), nil
	}
	if len(named) != 1 {
		return nil, errBadQuery
	}

	owner, err := domain.ParseOwnerID(named[0])
	if err != nil {
		return nil, err
	}
	scope, ok := caller.ScopeTo(owner)
	if !ok {
		return nil, h.refuseOwner(ctx, owner, attempt)
	}

	return scope, nil
}

// refuseOwner audits that attempt named an owner the caller may not, and returns
// errOwnerForbidden, or the error that kept the entry from being written.
func (h *TaskHandler) refuseOwner(ctx context.Context, owner domain.OwnerID, attempt domain.Attempt) error {
	if err := h.repo.RecordRefusal(ctx, owner, attempt); err != nil {
		return err
	}

	return errOwnerForbidden
}

// ownerFor returns who owns a task that caller creates: themself if named is nil, and
// otherwise the user it names. It refuses a name the caller may not use before looking the user
// up, so that a subscriber cannot learn which ids are known. It writes nothing: with
// errOwnerForbidden it returns the refused owner, for the refusal to be audited.
func (h *TaskHandler) ownerFor(ctx context.Context, named *string, caller domain.Caller) (domain.OwnerID, error) {
	if named == nil {
		return caller.ID(), nil
	}

	owner, err := domain.ParseOwnerID(*named)
	if err != nil {
		return domain.OwnerID{}, err
	}
	if _, ok := caller.ScopeTo(owner); !ok {
		return owner, errOwnerForbidden
	}
	// The caller was recorded when they signed in, so there is nothing to look up.
	if owner == caller.ID() {
		return owner, nil
	}

	known, err := h.users.IsKnown(ctx, owner)
	if err != nil {
		return domain.OwnerID{}, fmt.Errorf("checking the named owner: %w", err)
	}
	if !known {
		return domain.OwnerID{}, errUnknownOwner
	}

	return owner, nil
}

func callerAndTaskID(r *nethttp.Request) (domain.Caller, domain.TaskID, error) {
	caller, err := callerFrom(r.Context())
	if err != nil {
		return domain.Caller{}, domain.TaskID{}, err
	}

	id, err := domain.ParseTaskID(r.PathValue("id"))
	if err != nil {
		return domain.Caller{}, domain.TaskID{}, err
	}

	return caller, id, nil
}

// transition returns the handler for POST /tasks/{id}/complete or /reopen, depending on
// action and act. It loads the task, applies act at the current time and saves it if that
// changed anything: saving an unchanged copy could overwrite a change made since the load.
// An unchanged task's attempt is only audited.
// Both transitions are idempotent, so it returns 200 with the task even when nothing changed,
// 400 if the id is malformed, 401 or 403 if sign-in refuses the caller, 404 if there is no such
// task or a subscriber does not own it, 500 on an unexpected failure, including an audit entry
// that cannot be written, and 503 if the token cannot be checked.
func (h *TaskHandler) transition(action domain.Action, act func(*domain.Task, time.Time)) nethttp.HandlerFunc {
	return func(w nethttp.ResponseWriter, r *nethttp.Request) {
		caller, id, err := callerAndTaskID(r)
		if err != nil {
			fail(w, r, err)
			return
		}

		now := h.now()
		attempt, err := domain.NewAttempt(caller, action, now)
		if err != nil {
			fail(w, r, err)
			return
		}

		task, err := h.repo.GetForChange(r.Context(), caller.Scope(), id, attempt)
		if err != nil {
			fail(w, r, err)
			return
		}

		before := *task
		act(task, now)

		write := h.repo.RecordAttempt
		if *task != before {
			write = h.repo.Save
		}
		if err := write(r.Context(), task, attempt); err != nil {
			fail(w, r, err)
			return
		}

		writeJSON(w, r, nethttp.StatusOK, toTaskResponse(task))
	}
}

// delete serves DELETE /tasks/{id}. It returns 204 with no body, 400 if the id is malformed,
// 401 or 403 if sign-in refuses the caller, 404 if there is no such task or a subscriber does
// not own it, 500 on an unexpected failure, including an audit entry that cannot be written,
// and 503 if the token cannot be checked.
func (h *TaskHandler) delete(w nethttp.ResponseWriter, r *nethttp.Request) {
	caller, id, err := callerAndTaskID(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	attempt, err := domain.NewAttempt(caller, domain.DeleteAction, h.now())
	if err != nil {
		fail(w, r, err)
		return
	}

	if err := h.repo.Delete(r.Context(), caller.Scope(), id, attempt); err != nil {
		fail(w, r, err)
		return
	}

	w.WriteHeader(nethttp.StatusNoContent)
}
