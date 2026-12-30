# An idempotency key commits with its task

A client that retries `POST /tasks` after a lost response must not create a second task. A request
may carry an `Idempotency-Key` header, scoped to the caller. The key and the original response are
stored in the same transaction as the task and its audit entry, and a matching retry within 24
hours gets that response again, even if the task has since been completed or deleted.

## Considered Options

- **Middleware.** It cannot share the task's transaction, so a crash between the two writes brings
  the duplicate back.
- **Client-chosen ids with `PUT /tasks/{id}`.** Clients would have to generate `TASK-` ids, and the
  server would no longer control their format.
- **Answer a retry with the task as it is now.** It would not say whether the original create
  worked once the task was deleted.

## Consequences

- A replay skips the owner and role checks, so a caller who has lost the administrator role can
  still replay a response for another user's task until the key expires.
- Stored responses hold task titles until an hourly sweep removes expired keys, including the
  titles of deleted tasks.
