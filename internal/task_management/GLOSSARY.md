# Task Management

Tasks and their lifecycle.

## Language

**Task**:
A to-do item with a title that is either open or done.

**Task owner**:
The user a **Task** belongs to.
_Avoid_: Creator, assignee

**Attempt**:
A user's try at an action on a **Task**, or at listing tasks, at a given time. An **Audit entry** records it with its task and outcome.

**Audit entry**:
A permanent record that a user attempted an action on a **Task**, or listed tasks, and whether it succeeded, was refused, found nothing, or was a replay: a repeat of an earlier creation, answered without creating another **Task**.
_Avoid_: Log line, event
