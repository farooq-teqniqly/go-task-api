#!/usr/bin/env bash
# Keeps the Sentry dashboard in Git. See docs/sentry.md#dashboard.
#
#   dashboard.sh export         write the dashboard in Sentry to dashboard.json
#   dashboard.sh diff           show how dashboard.json differs from Sentry
#   dashboard.sh apply [--yes]  replace the dashboard in Sentry with dashboard.json,
#                               or create it, after asking, if there is none
#
# The dashboard is the one whose id is in dashboard.id, so that its title can change. If that
# id is not there, as after the dashboard is deleted, it is found by title.
#
# Needs jq and a signed-in Sentry CLI. SENTRY_ORG and DASHBOARD_FILE override the defaults.
set -euo pipefail
# Without this a failed request inside $(...) is ignored, and would read as "no dashboard".
shopt -s inherit_errexit

org=${SENTRY_ORG:-teqniqly}
file=${DASHBOARD_FILE:-$(dirname "$0")/dashboard.json}
id_file=${file%.json}.id
page_size=100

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

# id_by_title prints the id of the dashboard titled $1, or nothing if there is none. It reads
# every page of the search, whose cursor is page size, page number and direction.
id_by_title() {
  local query page=0 json found=""
  query=$(jq -rn --arg t "$1" '$t|@uri' | tr -d '\r')
  while :; do
    json=$(sentry api "organizations/$org/dashboards/?query=$query&per_page=$page_size&cursor=$page_size:$page:0")
    found+=$(jq -r --arg t "$1" '.[] | select(.title == $t) | .id' <<<"$json" | tr -d '\r')$'\n'
    (($(jq length <<<"$json" | tr -d '\r') == page_size)) || break
    page=$((page + 1))
  done
  found=$(sed '/^$/d' <<<"$found")
  if [[ $found == *$'\n'* ]]; then
    echo "More than one dashboard is titled '$1'; put the id of one in ${id_file##*/}." >&2
    return 1
  fi
  printf '%s' "$found"
}

# dashboard_id prints the id of the dashboard to work on, or nothing if there is none.
dashboard_id() {
  local saved=""
  [[ ! -f $id_file ]] || saved=$(tr -d '[:space:]' <"$id_file")
  if [[ -n $saved ]] && sentry api "organizations/$org/dashboards/$saved/" >/dev/null 2>&1; then
    printf '%s' "$saved"
    return
  fi
  id_by_title "$1"
}

# confirm asks the question $1 unless --yes was given.
confirm() {
  [[ $assume_yes == --yes ]] && return
  local answer=""
  read -r -p "$1 [y/N] " answer || true
  [[ $answer == [yY] ]] || { echo "Nothing changed."; exit 1; }
}

live() { sentry api "organizations/$org/dashboards/$1/" | normalize; }

title=$(jq -r .title "$file" 2>/dev/null | tr -d '\r' || true)
title=${title:-go-task-api Health}
id=$(dashboard_id "$title")
assume_yes=${2:-}

case ${1:-} in
export)
  [[ -n $id ]] || { echo "There is no dashboard titled '$title'." >&2; exit 1; }
  # Read before writing, so that a failed request leaves the file as it was.
  json=$(live "$id")
  printf '%s\n' "$json" >"$file"
  printf '%s\n' "$id" >"$id_file"
  echo "Wrote $file"
  ;;
diff)
  [[ -n $id ]] || { echo "There is no dashboard titled '$title'; apply would create it."; exit 1; }
  json=$(live "$id")
  diff -u --label Sentry --label "${file##*/}" <(printf '%s\n' "$json") "$file" && echo "No differences."
  ;;
apply)
  if [[ -z $id ]]; then
    confirm "There is no dashboard titled '$title'. Create it?"
    created=$(sentry api "organizations/$org/dashboards/" --method POST --input "$file" | jq -r .id | tr -d '\r')
    printf '%s\n' "$created" >"$id_file"
    echo "Created https://$org.sentry.io/dashboard/$created/"
    echo "Commit ${id_file##*/} and update the link in docs/sentry.md."
    exit
  fi
  json=$(live "$id")
  if diff -u --label Sentry --label "${file##*/}" <(printf '%s\n' "$json") "$file"; then
    echo "No differences."
    exit
  fi
  confirm "Replace the dashboard in Sentry? Changes marked '-' are lost."
  sentry api "organizations/$org/dashboards/$id/" --method PUT --input "$file" >/dev/null
  echo "Applied to https://$org.sentry.io/dashboard/$id/"
  ;;
*)
  echo "usage: $0 export | diff | apply [--yes]" >&2
  exit 2
  ;;
esac
