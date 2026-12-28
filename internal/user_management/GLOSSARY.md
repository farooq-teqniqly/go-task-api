# User Management

Who the API's users are and what they may do.

## Language

**User**:
A person or **Service account** known to the API, with its own permanent id, an email address and exactly one **Role**.
_Avoid_: Account, username

**Identity**:
Who an identity provider says a caller is: a subject at an issuer. Each **User** has one.
_Avoid_: Login, credential

**Role**:
What a **User** is allowed to do: either **Administrator** or **Subscriber**, never both and never neither.
_Avoid_: Permission, group

**Administrator**:
A **User** who may act on any **User**'s tasks.
_Avoid_: Task administrator, superuser, Keycloak administrator (someone who manages Keycloak)

**Subscriber**:
A **User** who may act only on their own tasks.
_Avoid_: Task subscriber, regular user, member

**Service account**:
A **User** that is a program rather than a person.
_Avoid_: API key, bot
