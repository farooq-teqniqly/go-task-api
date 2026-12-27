#!/usr/bin/env bash
# Writes the gitignored env files for the kind manifests from the repo's .env, so kind and
# compose share credentials. A value that .env does not set comes from .env.example.
# Existing files are overwritten. See docs/running-in-kind.md.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)

# lookup KEY FILE prints the last value of KEY in FILE, unquoted, or nothing.
lookup() {
  [ -f "$2" ] || return 0
  sed -n "s/^$1=//p" "$2" | tail -n 1 | tr -d '\r' | sed -e "s/^\"\(.*\)\"$/\1/" -e "s/^'\(.*\)'$/\1/"
}

# write FILE KEY... writes one KEY=value line per key.
write() {
  local file=$1 key value
  shift
  for key in "$@"; do
    value=$(lookup "$key" "$root/.env")
    [ -n "$value" ] || value=$(lookup "$key" "$root/.env.example")
    [ -n "$value" ] || { echo "$key is set in neither .env nor .env.example." >&2; exit 1; }
    printf '%s=%s\n' "$key" "$value"
  done >"$file"
  echo "wrote ${file#"$root"/}"
}

write "$root/deploy/k8s/base/postgres.env" POSTGRES_USER POSTGRES_PASSWORD POSTGRES_DB
write "$root/deploy/k8s/tools/pgadmin.env" PGADMIN_DEFAULT_EMAIL PGADMIN_DEFAULT_PASSWORD
