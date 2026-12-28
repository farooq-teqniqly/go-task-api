# The API owns user ids

Keycloak identifies a user by a UUID, while tasks are owned by `USER-` ids. `user_management`
records each token's issuer and subject against its own `USER-` id on the user's first request,
so domain ids do not depend on the identity provider. Roles are read from the token and never
stored.

## Considered Options

- **Type a `USER-` id into Keycloak at onboarding and carry it in the token.** Manual and easy to
  get wrong.
- **Use the Keycloak UUID as the owner id.** Ties stored data to one identity provider.

## Consequences

- A user is unknown to the API until their first request, so an administrator cannot create a
  task for someone who has never signed in.
