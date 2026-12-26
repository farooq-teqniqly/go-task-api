# Domain Modeling Principles

These principles apply to the `domain/` package of every bounded context. They correct the
most common patterns AI code generation produces by default. Examples are Go; the
principles are language-neutral.

Go has no enums with data, no sealed classes, and no unions. The idioms below are how this
repo gets the same guarantees.

---

## 1. No Primitive Obsession

Wrap domain concepts in named types -- never use raw `string`, `int`, `float64`, or
`uuid` values to represent domain values.

**Wrong:** `func Assign(taskID string, userID string, due string)`
**Right:** `func Assign(taskID TaskID, userID UserID, due DueDate)`

Define a struct with an **unexported field** and a validating constructor:

```go
type TaskID struct{ value string }

func NewTaskID(s string) (TaskID, error) { /* validate */ }
func (id TaskID) String() string         { return id.value }
```

Validation lives in one place, and code outside the package cannot choose the field's
contents, so every non-zero value went through the constructor. The **zero value** is the
exception: `TaskID{}` is always constructible. Either make the zero value valid, or treat it
as invalid and reject it at every boundary and operation that needs a validated value (an
`IsZero()` method helps). A bare named scalar (`type TaskID string`) does not give
this guarantee: any caller can write `domain.TaskID("anything")`. Use one only for values
with no invariant, or validate at every boundary that accepts one.

Primitives that always travel together are a **data clump**; collapse them into one type
(`Money{amount, currency}`, `DateRange{start, end}`).

Value objects are immutable: methods return new values and use value receivers. Comparable
structs support `==`; do not add an `Equals` method unless equality is not structural.

---

## 2. No Enum for State

State that carries associated data must be a distinct type, not a constant of an
`iota`-style enum.

**Wrong:**

```go
type Status int
const (Pending Status = iota; InProgress; Done)

type Task struct {
    Status      Status
    AssigneeID  *UserID    // only meaningful when InProgress
    CompletedAt *time.Time // only meaningful when Done
}
```

**Right:** one type per state, each carrying only its own data and exposing only the
operations valid in that state.

```go
type PendingTask    struct { id TaskID; title Title }
type InProgressTask struct { id TaskID; title Title; assignee UserID }
type DoneTask       struct { id TaskID; title Title; completedAt time.Time }

func (t PendingTask)    Start(by UserID) InProgressTask
func (t InProgressTask) Complete(at time.Time) DoneTask
// DoneTask has no transition methods: it is terminal.
```

When a collection or repository must hold tasks in any state, use a **sealed interface**:
an interface with an unexported marker method, so only this package can implement it.

```go
type Task interface{ isTask() }
func (PendingTask) isTask()    {}
func (InProgressTask) isTask() {}
func (DoneTask) isTask()       {}
```

---

## 3. No Nullable Fields for Optional Data

A field that is nil in some states and set in others (a pointer, or a zero value used as
"absent") belongs in a state-specific type, not in a shared struct. Do not use `*T` to
mean "might not exist yet".

---

## 4. One Type, One Concept

If a method body does "if I'm in state X do this, else if state Y do that," the type is
secretly several types. Split on those branches. Each resulting type is smaller and
testable in isolation. A `switch` over a struct's own state field is the smell.

**Exception: a plain flag.** An `iota` enum is acceptable when all of these hold:

- No state carries data of its own. Every field is meaningful in every state.
- Every operation is valid in every state.
- The only branch on the flag is an idempotent guard: "already in the target state,
  change nothing". That is not state-specific behavior, so it is not the smell above.

`Task.Status` (`Open`/`Done`) in `task_management` qualifies: `Complete` and `Reopen`
are safe in either state, and both states have the same fields. The moment a state needs
its own data (a `completedAt`, an assignee) or an operation becomes invalid in some
state, split into state types per section 2.

---

## 5. Operations Must Not Fail on Valid Calls

A type must not expose a method that returns an error or panics because the value is in
the wrong state. If `Complete()` is only valid for an in-progress task, it must not exist
on `PendingTask`. The compiler, not a runtime check, rules out the invalid call.

Corollary: no `errors.New("task is not in progress")` inside domain methods, and no panics
as control flow.

---

## 6. Model Outcomes as Types, Not Errors

When an operation has several expected results, return a sealed interface so the caller
handles each case with a type switch.

**Wrong:** `Assign(...) error` where `ErrAlreadyAssigned`, `ErrUserInactive` are sentinel
errors the caller must remember to check.

**Right:**

```go
type AssignOutcome interface{ isAssignOutcome() }
type Assigned        struct{ Task InProgressTask }
type AlreadyAssigned struct{ Current UserID }
type AssigneeInactive struct{ User UserID }

switch o := task.Assign(user).(type) {
case Assigned:         // ...
case AlreadyAssigned:  // ...
case AssigneeInactive: // ...
}
```

Reserve `error` for genuine failure (I/O, a repository that cannot reach its store), not
for business alternatives. Constructors that reject invalid input returning
`(T, error)` are fine: invalid input is not a state transition.

**Exception: absence on lookup.** A repository reports a missing entity as a sentinel error
(`ErrTaskNotFound`), the way the standard library does (`sql.ErrNoRows`, `fs.ErrNotExist`).
Where Go idiom and this guide conflict, follow the idiom rather than force an
anti-idiomatic pattern. Typed outcomes remain the rule for domain operations with several
business results.

---

## Checklist for AI-generated domain models

Before accepting generated model code, verify:

- [ ] Every domain concept (ID, title, amount, timestamp) is a named type
- [ ] No bare `string`, `int`, `float64` fields or parameters that represent domain concepts
- [ ] No `iota` enum used to encode state that has associated data
- [ ] No pointer or zero-value-as-absent fields that are only populated in certain states
- [ ] Each state is a distinct type
- [ ] Each type only exposes methods valid in that state
- [ ] Operations return typed outcomes -- no sentinel errors for expected alternate paths
- [ ] No method with "which state am I in?" branching logic (an idempotent guard on a
      plain flag is allowed; see section 4)
- [ ] Struct fields are unexported so invariants cannot be bypassed from outside the package
