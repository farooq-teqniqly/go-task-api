#!/usr/bin/env bash
# Prints a pull request's open bot review findings and check status as plain text.
# Usage: bot-findings.sh <pr-number>
# Uses the REST API only: gh pr view and gh issue view fail here with a projectCards error.
set -euo pipefail

pr="${1:?usage: bot-findings.sh <pr-number>}"
repo="$(gh repo view --json nameWithOwner --jq .nameWithOwner)"

strip_html() {
  sed -e 's/<[^>]*>//g' \
    -e 's/&lt;/</g; s/&gt;/>/g; s/&quot;/"/g; s/&#39;/'"'"'/g; s/&amp;/\&/g' |
    cat -s
}

echo "## Open inline findings (bot comments with no reply)"
gh api --paginate "repos/$repo/pulls/$pr/comments" |
  jq -s '
    add // [] as $all
    | [$all[] | select(.in_reply_to_id != null) | .in_reply_to_id] as $replied
    | [$all[] | select(.in_reply_to_id == null and (.user.type == "Bot")
        and ((.id as $id | $replied | index($id)) == null))]' |
  jq -r '.[] | "\n--- \(.user.login) \(.path):\(.line // .original_line // 0) (comment \(.id))\n\(.body)"' |
  strip_html

echo
echo "## Bot summary comments"
gh api --paginate "repos/$repo/issues/$pr/comments" |
  jq -s 'add // [] | [.[] | select(.user.type == "Bot")] | map({u: .user.login, b: .body}) | .[]' |
  jq -r 'select(.u | test("sonar|gitguardian"; "i")) | "\n--- \(.u)\n\(.b)"' |
  strip_html

echo
echo "## Checks on the head commit"
sha="$(gh api "repos/$repo/pulls/$pr" --jq .head.sha)"
gh api --paginate "repos/$repo/commits/$sha/check-runs" --jq '.check_runs[] | [.name, .status, (.conclusion // "-")] | @tsv'
gh api "repos/$repo/commits/$sha/status" --jq '.statuses[] | [.context, .state, "-"] | @tsv'
