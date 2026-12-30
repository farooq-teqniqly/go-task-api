# User management: authentication, authorization and audit

Status: implemented and released in v0.3.0. Terms are defined in the
[glossary map](../../GLOSSARY-MAP.md).

## Problem

Before this design, the API trusted an owner id named by the caller, so any caller could claim to
be any owner. There was no authentication, no roles, and no record of who did what.

## Identity and login

- Keycloak handles login and roles ([ADR 0003](../adr/0003-keycloak-is-the-identity-provider.md)).
- The API has its own realm, `go-task-api`. Keycloak's `master` realm is only for managing
  Keycloak.
- People sign in with Google. An administrator creates each user in Keycloak and assigns the
  role by hand; a Google account that was not pre-created is refused. No default role.
- Developers get tokens through Bruno (authorization code with PKCE). Access tokens last
  5 minutes.
- The API validates signature, issuer, audience and expiry with `github.com/coreos/go-oidc`,
  because the standard library has no JWT support.
- The API caches Keycloak's signing keys: it fetches them again after 10 minutes, and at most
  once every 10 seconds. If they cannot be fetched, keys already in use stay trusted.
- The owner comes from the token. Only `/readyz` and `/openapi.yaml` are anonymous.

## Users

- `user_management` stores issuer, subject, `USER-` id and latest email, created on the user's
  first request ([ADR 0004](../adr/0004-api-owns-user-ids.md)). Roles are not stored.
- Every user has an email, service accounts included. One without a valid email address is not
  allowed.
- `task_management` defines its own caller type (user id, email and role), filled in by `cmd/api`, so
  neither context imports the other.

## Deactivating a user

An administrator turns off the user's **Enabled** switch in Keycloak, or disables the client
for a service account.

- The user cannot sign in or get new tokens. A token already issued works for up to 5 minutes.
- Their tasks and audit entries stay, and administrators can still act on the tasks.
- Enabling the user again restores the same `USER-` id and tasks.
- Never delete the Keycloak user: a re-created user has a new subject, so gets a new `USER-` id
  and loses access to the old tasks.
- The API does not know a user is deactivated: they stay in `GET /users`, and an administrator
  can still create tasks for them. A deactivated flag in `user_management` is left out until
  immediate lockout is needed.

## Authorization

A token must carry exactly one of `administrator` or `subscriber`, otherwise 403.
A missing or invalid token is 401.

| Action | Subscriber | Administrator |
|---|---|---|
| Get, complete, reopen, delete own task | Yes | Yes |
| Get, complete, reopen, delete another user's task | 404 | Yes |
| List tasks | Own only | All, optionally filtered with `?owner=` |
| Create a task | For self | For self or any known user; unknown owner is 422 |
| Name another owner (`POST /tasks`, `?owner=`) | 403 | Yes |
| `GET /users` | 403 | Yes |

"Update" means complete and reopen; editing a title is out of scope.

## Audit

- A Postgres table owned by `task_management`, with no audit API
  ([ADR 0005](../adr/0005-audit-in-the-task-transaction.md)).
- Each entry records the actor's user id, email, action, task, task owner, time and outcome.
- Outcomes are success, refused, not found and replayed, the last for a creation repeated under
  its `Idempotency-Key` ([ADR 0006](../adr/0006-idempotency-keys-commit-with-the-task.md)). The
  caller sees 404 both for a missing task and for another user's task, while the audit tells them
  apart.
- Reads are recorded, with one entry per list request.
- An entry for a list, or for a refused create, names no task. One for a task that was not
  found, or for a list of every task, names no owner.
- Invalid input and `GET /users` are not recorded. Requests without a valid token, or with no
  role or both roles, are only logged: they never reach a task.

## Logging

In addition to the existing access log and request id:

| Event | Level | Includes |
|---|---|---|
| Token missing or rejected (401) | Info | Reason: expired, bad signature, wrong audience or issuer |
| Valid token with no role or both roles (403) | Warn | Subject |
| New user recorded | Info | `USER-` id |
| Signing keys cannot be fetched (503) | Error | Underlying error |
| Audit entry cannot be written (500) | Error | Action and task id |

Log lines for an authenticated request carry the `USER-` id. Tokens, the `Authorization`
header, client secrets and email addresses are never logged. Successes and ownership refusals
are in the audit, so they get no log line of their own.

## Running

- `podman compose up` starts Keycloak with its own database on the existing Postgres. It also
  runs in kind. Realm configuration is imported at startup, with secrets from the environment.
- No public deployment or TLS. The API still listens on loopback by default.
- Existing tasks are discarded.

## Testing

1. Go integration tests: a fake token issuer signs test JWTs, against real Postgres. This
   covers the authorization table, audit entries and bad tokens.
2. A few end-to-end tests against real Keycloak with a separate `go-task-api-test` realm of three service accounts
   (two subscribers, one administrator).
3. Manual Google login through Bruno.

## Delivery

Each step is its own pull request. The release is the state after the last one.

1. Keycloak setup.
2. Token validation and users; the owner comes from the token.
3. Ownership and administrator rules.
4. Audit.

## Verified during implementation

The tests in [`internal/keycloaktest`](../../internal/keycloaktest/) check these against a real
Keycloak:

- Roles arrive in the `realm_access.roles` claim, and the `go-task-api` audience needs an
  explicit mapper.
- A first-login flow of "detect existing broker user" then "automatically link" signs in a
  pre-created user and refuses unknown accounts.
- The redirect URI is `<keycloak>/realms/go-task-api/broker/google/endpoint`.

The login with real Google is checked by hand; see [Keycloak](../keycloak.md#add-a-user).
