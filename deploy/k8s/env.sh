#!/usr/bin/env bash
# Writes the gitignored env files for the kind manifests, so kind and compose share credentials.
# As in compose, an exported shell variable wins over .env. A value that neither sets comes from
# .env.example. Existing files are overwritten. See docs/running-in-kind.md.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)

# lookup KEY FILE prints the last value of KEY in FILE, or nothing. It reads quotes and inline
# comments as compose does, and rejects interpolation, which it cannot resolve.
lookup() {
  local key=$1 file=$2 value
  [[ -f $file ]] || return 0
  value=$(sed -n "s/^$key=//p" "$file" | tail -n 1 | tr -d '\r')
  if [[ $value =~ ^\'([^\']*)\' ]]; then
    printf '%s' "${BASH_REMATCH[1]}"
    return 0
  fi
  if [[ $value =~ ^\"([^\"]*)\" ]]; then
    value=${BASH_REMATCH[1]}
  else
    value=$(sed -e 's/[[:space:]]#.*$//' -e 's/[[:space:]]*$//' <<<"$value")
  fi
  if [[ $value == *'$'* ]]; then
    echo "$key in ${file##*/} contains '\$'; write the literal value in single quotes." >&2
    return 1
  fi
  printf '%s' "$value"
}

# resolve KEY prints the value compose would use for KEY, falling back to .env.example.
resolve() {
  local key=$1 value
  value=${!key:-}
  [[ -n $value ]] || value=$(lookup "$key" "$root/.env") || return 1
  [[ -n $value ]] || value=$(lookup "$key" "$root/.env.example") || return 1
  [[ -n $value ]] || { echo "$key is set in neither .env nor .env.example." >&2; return 1; }
  printf '%s' "$value"
}

# write FILE KEY... writes one KEY=value line per key.
write() {
  local file=$1 key value content=''
  shift
  for key in "$@"; do
    value=$(resolve "$key") || exit 1
    content+="$key=$value"$'\n'
  done
  printf '%s' "$content" >"$file"
  echo "wrote ${file#"$root"/}"
}

write "$root/deploy/k8s/base/postgres.env" POSTGRES_USER POSTGRES_PASSWORD POSTGRES_DB

# Any pod in the cluster can reach Keycloak, whose admin and test client can issue tokens, so
# the committed placeholders are refused.
keycloak_admin=$(resolve KEYCLOAK_ADMIN_PASSWORD)
keycloak_test=$(resolve KEYCLOAK_TEST_CLIENT_SECRET)
if [[ $keycloak_admin == change-me || $keycloak_test == change-me ]]; then
  echo "skipped deploy/keycloak/keycloak.env: set KEYCLOAK_ADMIN_PASSWORD and KEYCLOAK_TEST_CLIENT_SECRET in .env first." >&2
else
  write "$root/deploy/keycloak/keycloak.env" \
    KEYCLOAK_ADMIN_PASSWORD GOOGLE_CLIENT_ID GOOGLE_CLIENT_SECRET KEYCLOAK_TEST_CLIENT_SECRET
fi

# An empty DSN is valid and leaves Sentry off, so this does not use resolve, which requires a
# value. An exported empty value wins over .env, to turn Sentry off.
if [[ -n ${SENTRY_DSN+set} ]]; then
  sentry_dsn=$SENTRY_DSN
else
  sentry_dsn=$(lookup SENTRY_DSN "$root/.env")
fi
printf 'SENTRY_DSN=%s\n' "$sentry_dsn" >"$root/deploy/k8s/base/sentry.env"
echo "wrote deploy/k8s/base/sentry.env"

# pgAdmin's login is reachable through a load balancer, so the committed placeholder is refused.
pgadmin_password=$(resolve PGADMIN_DEFAULT_PASSWORD)
if [[ $pgadmin_password == change-me ]]; then
  echo "skipped deploy/k8s/tools/pgadmin.env: set PGADMIN_DEFAULT_PASSWORD in .env first." >&2
else
  write "$root/deploy/k8s/tools/pgadmin.env" PGADMIN_DEFAULT_EMAIL PGADMIN_DEFAULT_PASSWORD
fi
