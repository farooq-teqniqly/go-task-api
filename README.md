# go-task-api

A task-management REST API written in Go, structured around domain-driven design.

## User management

People sign in with Google through [Keycloak](docs/keycloak.md). Subscribers work only on their own
tasks, administrators on anyone's, and each access to a task is recorded in an audit table. The
[user management spec](docs/specs/user-management.md) has the rules.

## Getting started

New to the repo? Start with the [developer onboarding guide](docs/developer-onboarding.md):
prerequisites, setup, project layout, git hooks, and commit conventions. Errors are reported to
[Sentry](docs/sentry.md), and that page explains it for newcomers.

## Running locally

One command starts Postgres and [Keycloak](docs/keycloak.md) for development; copy `.env.example`
to `.env` first. The API takes [bearer tokens from Keycloak](docs/developer-onboarding.md#running-the-api).

```sh
cp .env.example .env
podman compose up -d
```

To run everything (Postgres, the API image, and pgAdmin) in one command:

```sh
podman compose --profile api --profile tools up -d --build
```

`docker compose` also works. Add `--profile api` to run the API image against it as well, or `--profile tools` for pgAdmin. Details:
[Using Postgres](docs/developer-onboarding.md#using-postgres).

## Running the tests

`go test ./...` and the `pre-push` hook need a container runtime (Podman or Docker), because the tests
start a real Postgres and Keycloak. See
[Container runtime for tests](docs/developer-onboarding.md#container-runtime-for-tests).

## Continuous integration

GitHub Actions builds, tests, and analyzes changes with SonarQube Cloud. The build, e2e, and analysis jobs
are skipped for docs-only pull requests, the docs and manifest checks always run, and fork pull requests
are not analyzed; see
[Continuous integration](docs/developer-onboarding.md#continuous-integration).
