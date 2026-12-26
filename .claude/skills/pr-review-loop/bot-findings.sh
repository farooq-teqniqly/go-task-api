#!/usr/bin/env bash
# Prints a pull request's open review findings and check status as plain text.
# Usage: bot-findings.sh <pr-number>
# Uses the REST API only: gh pr view and gh issue view fail here with a projectCards error.
set -euo pipefail

pr="${1:?usage: bot-findings.sh <pr-number>}"
me="$(gh api user --jq .login)"

# Strips known HTML tags only, so code such as `a < b && c > d` survives.
strip_html() {
  sed -E -e 's#</?(details|summary|b|i|em|strong|code|pre|br|p|a|img|h[1-6]|ul|ol|li|table|thead|tbody|tr|td|th|div|span|sub|sup)( [^>]*)?/?>##g' \
    -e 's/&lt;/</g; s/&gt;/>/g; s/&quot;/"/g; s/&#39;/'"'"'/g; s/&amp;/\&/g' |
    cat -s
}

echo "## Open inline findings (comments from others that $me has not replied to)"
gh api --paginate "repos/{owner}/{repo}/pulls/$pr/comments" |
  jq -s --arg me "$me" '
    add // [] as $all
    | [$all[] | select(.in_reply_to_id != null and .user.login == $me) | .in_reply_to_id] as $answered
    | [$all[] | select(.in_reply_to_id == null and .user.login != $me
        and ((.id as $id | $answered | index($id)) == null))]' |
  jq -r '.[] | "\n--- \(.user.login) \(.path):\(.line // .original_line // 0) (comment \(.id))\n\(.body)"' |
  strip_html

echo
echo "## Review summary comments (Qodo, SonarCloud, GitGuardian)"
sha="$(gh api "repos/{owner}/{repo}/pulls/$pr" --jq .head.sha)"
head_date="$(gh api "repos/{owner}/{repo}/commits/$sha" --jq .commit.committer.date)"
gh api --paginate "repos/{owner}/{repo}/issues/$pr/comments" |
  jq -s 'add // [] | .[] | select(.user.type == "Bot" and (.user.login | test("qodo|sonar|gitguardian"; "i")))' |
  jq -r --arg head "$head_date" '"\n--- \(.user.login) \(.updated_at) \(if .updated_at < $head then "STALE: before the head commit" else "current" end)\n\(.body)"' |
  strip_html

echo
echo "## Checks on the head commit ($sha, committed $head_date)"
gh api --paginate "repos/{owner}/{repo}/commits/$sha/check-runs" --jq '.check_runs[] | [.name, .status, (.conclusion // "-")] | @tsv'
gh api --paginate "repos/{owner}/{repo}/commits/$sha/statuses" |
  jq -rs 'add // [] | group_by(.context) | map(max_by(.updated_at)) | .[] | [.context, .state, "-"] | @tsv'
