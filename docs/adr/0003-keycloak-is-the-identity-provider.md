# Keycloak is the identity provider

The API needs JWT authentication, two roles and social login, and we do not want to store
passwords. We run Keycloak, which brokers Google login and owns users' roles; the API only
validates the tokens it issues. Automated tests and programs use Keycloak service accounts
(client credentials), so the API accepts no other kind of credential.

The API has a dedicated realm, `go-task-api`, and automated tests use a second one,
`go-task-api-test`, so test accounts never exist beside real users. Neither is Keycloak's
`master` realm, which is only for managing Keycloak.

## Considered Options

- **Validate Google ID tokens directly.** One less service to run, but Google tokens carry no
  application roles, and each further provider would be new code in the API.
- **API keys.** Keycloak has no built-in API keys as far as we found, and the planned web app
  makes them a poor fit.

## Consequences

- Keycloak has no way we found to require exactly one of two roles, so the API enforces it.
- The API verifies tokens without calling Keycloak, so a disabled user or changed role takes
  effect only when the current token expires (5 minutes).
