# User Management

Who the API's users are and what they may do.

## Language

**User**:
A person or **Service account** known to the API, with its own permanent id and exactly one **Role**.
_Avoid_: Account, username

**Role**:
What a **User** is allowed to do: either **Task administrator** or **Task subscriber**, never both and never neither.
_Avoid_: Permission, group

**Task administrator**:
A **User** who may act on any **User**'s tasks.
_Avoid_: Admin user, superuser

**Task subscriber**:
A **User** who may act only on their own tasks.
_Avoid_: Regular user, member

**Service account**:
A **User** that is a program rather than a person.
_Avoid_: API key, bot
