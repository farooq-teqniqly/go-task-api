# Keycloak

A companion to the [developer onboarding guide](developer-onboarding.md). Keycloak signs users
in and holds their roles; [ADR 0003](adr/0003-keycloak-is-the-identity-provider.md) says why.
The API accepts only tokens from one of its realms; which one, and from where it fetches the keys,
is [configuration](developer-onboarding.md#running-the-api).

## Contents

- [Realms](#realms)
- [Create the Google OAuth client](#create-the-google-oauth-client)
- [Start Keycloak](#start-keycloak)
- [Add a user](#add-a-user)
- [Deactivate a user](#deactivate-a-user)
- [Change a realm](#change-a-realm)
- [In kind](#in-kind)

## Realms

The files in [`deploy/keycloak/realms`](../deploy/keycloak/realms/) are imported at startup.

| Realm | Used by | Contents |
|---|---|---|
| `go-task-api` | People | Google login only, the `task-api-bruno` client |
| `go-task-api-test` | Automated tests | Service accounts `test-admin`, `test-subscriber-a`, `test-subscriber-b` |

Both have the `administrator` and `subscriber` roles and 5-minute access tokens. Keycloak's
`master` realm is only for managing Keycloak. [`internal/keycloaktest`](../internal/keycloaktest/)
imports these files into a real Keycloak and checks what the API relies on.

## Create the Google OAuth client

Do this once, before Keycloak first starts.

1. In the [Google Cloud console](https://console.cloud.google.com/apis/credentials), create or
   pick a project, and configure the OAuth consent screen if asked. While the app is in testing,
   add each person's Google account as a test user.
2. Create an **OAuth client ID** of type **Web application**.
3. Add the authorized redirect URI
   `http://localhost:8081/realms/go-task-api/broker/google/endpoint`. The port is
   `KEYCLOAK_PORT`.
4. Put the client ID and secret in `.env` as `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`.
   Never commit them.

## Start Keycloak

Copy the new Keycloak settings from [`.env.example`](../.env.example) into `.env`, then:

```sh
podman compose up -d
```

The admin console is at <http://localhost:8081>; sign in as `admin` with
`KEYCLOAK_ADMIN_PASSWORD`. Keycloak keeps its data in the `keycloak` database on the dev
Postgres, so users survive restarts and are lost with `podman compose down -v`. It runs in
development mode over plain HTTP, published on loopback only.

The `keycloak-db-init` container creates that database if it is missing and then stops, so
`Exited (0)` is its normal state. It uses the Postgres image only for `psql` and `createdb`.

## Add a user

Only users you create can sign in. In the admin console, select the `go-task-api` realm:

1. **Users** > **Add user**. Set the username and email to the person's Google address, and
   fill in the first and last name; without them Keycloak asks for them at the first login.
2. On the user's **Role mapping** tab, assign exactly one of `administrator` or `subscriber`.
3. Ask them to sign in with Google at
   <http://localhost:8081/realms/go-task-api/account>. The first login links their Google
   account to the user.

A service account needs an email too, because the API allows no user without one: set it on
the user named `service-account-<client>`.

## Deactivate a user

Turn off **Enabled** on the user, or on the client for a service account. Never delete the
user; see [the spec](specs/user-management.md#deactivating-a-user).

## Change a realm

Startup import **skips a realm that already exists**, so an edit to a realm file or to the
Google or test client settings in `.env` changes nothing on its own. Delete the realm in the
admin console (**Realm settings** > **Action** > **Delete**) and restart Keycloak
(`podman compose restart keycloak`). This also deletes the realm's users.

## In kind

`deploy/k8s/base` includes [`deploy/keycloak`](../deploy/keycloak/), with the same image and
realm files. [`env.sh`](../deploy/k8s/env.sh) writes its secrets to `keycloak.env`; see
[Running the API in kind](running-in-kind.md#create-the-database-secret). Reach it on the same
address as compose, so tokens and the Google redirect URI match (stop the compose Keycloak
first). [`up.ps1`](running-in-kind.md#start-and-stop) forwards that port for you.

Kind always uses port 8081 and ignores `KEYCLOAK_PORT`. If you changed it for compose, also
register the `localhost:8081` redirect URI in the Google client.
