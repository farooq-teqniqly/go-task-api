# The audit is written in the task's transaction

Administrators can act on anyone's tasks, so every access must be recorded. `task_management`
owns an audit table in its own schema and writes the entry in the same transaction as the task
change. If the entry cannot be written, the request fails, including a read.

## Considered Options

- **Structured log lines.** A line can be lost while the change still happens.
- **A separate audit context.** It could not share the transaction without coupling the contexts
  or adding an outbox.

## Consequences

- An audit failure makes tasks unavailable, a deliberate choice of completeness over
  availability.
