#!/usr/bin/env bash
# Keeps the Sentry dashboard in Git. See docs/sentry.md#dashboard.
#
#   dashboard.sh export         write the dashboard in Sentry to dashboard.json
#   dashboard.sh diff           show how dashboard.json differs from Sentry
#   dashboard.sh apply [--yes]  replace the dashboard in Sentry with dashboard.json,
#                               or create it if there is none with that title
#
# Needs jq and a signed-in Sentry CLI. SENTRY_ORG and DASHBOARD_FILE override the defaults.
set -euo pipefail

org=${SENTRY_ORG:-teqniqly}
file=${DASHBOARD_FILE:-$(dirname "$0")/dashboard.json}

# normalize keeps what defines a dashboard, in a stable order, and drops what the server
# generates: ids, timestamps and the creator, whose email address must not be committed.
normalize() {
  jq -S '
    def defined: with_entries(select(.value != null));
    {title, projects, environment, period, filters,
     widgets: [.widgets | sort_by(.layout.y, .layout.x)[] |
       {title, description, displayType, widgetType, interval, limit, thresholds, axisRange,
        legendType, layout,
        queries: [.queries[] |
          {name, conditions, columns, aggregates, fields, fieldAliases, orderby,
           selectedAggregate, isHidden, linkedDashboards, transformations} | defined]}
       | defined]} | defined' | tr -d '\r' # jq on Windows writes CRLF
}

# dashboard_id prints the id of the dashboard titled $1, or nothing if there is none.
dashboard_id() {
  local found
  found=$(sentry api "organizations/$org/dashboards/?query=$(jq -rn --arg t "$1" '$t|@uri' | tr -d '\r')" |
    jq -r --arg t "$1" '.[] | select(.title == $t) | .id' | tr -d '\r')
  if [[ $found == *$'\n'* ]]; then
    echo "More than one dashboard is titled '$1'; rename all but one in Sentry." >&2
    return 1
  fi
  printf '%s' "$found"
}

live() { sentry api "organizations/$org/dashboards/$1/" | normalize; }

title=$(jq -r .title "$file" 2>/dev/null | tr -d '\r' || true)
title=${title:-go-task-api Health}
id=$(dashboard_id "$title")

case ${1:-} in
export)
  [[ -n $id ]] || { echo "There is no dashboard titled '$title'." >&2; exit 1; }
  # Read before writing, so that a failed request leaves the file as it was.
  json=$(live "$id")
  printf '%s\n' "$json" >"$file"
  echo "Wrote $file"
  ;;
diff)
  [[ -n $id ]] || { echo "There is no dashboard titled '$title'; apply would create it."; exit 1; }
  json=$(live "$id")
  diff -u --label Sentry --label "${file##*/}" <(printf '%s\n' "$json") "$file" && echo "No differences."
  ;;
apply)
  if [[ -z $id ]]; then
    created=$(sentry api "organizations/$org/dashboards/" --method POST --input "$file" | jq -r .id | tr -d '\r')
    echo "Created https://$org.sentry.io/dashboard/$created/"
    echo "Update the link in docs/sentry.md."
    exit
  fi
  json=$(live "$id")
  if diff -u --label Sentry --label "${file##*/}" <(printf '%s\n' "$json") "$file"; then
    echo "No differences."
    exit
  fi
  if [[ ${2:-} != --yes ]]; then
    read -r -p "Replace the dashboard in Sentry? Changes marked '-' are lost. [y/N] " answer
    [[ $answer == [yY] ]] || { echo "Nothing changed."; exit 1; }
  fi
  sentry api "organizations/$org/dashboards/$id/" --method PUT --input "$file" >/dev/null
  echo "Applied to https://$org.sentry.io/dashboard/$id/"
  ;;
*)
  echo "usage: $0 export | diff | apply [--yes]" >&2
  exit 2
  ;;
esac
