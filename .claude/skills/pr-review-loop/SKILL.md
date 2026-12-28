---
name: pr-review-loop
description: Drive this repo's open pull request to mergeable state. Wait for the bot reviewers (Qodo, SonarCloud, GitGuardian) and CI, read their findings as plain text, fix or decline each one, reply, and repeat. Use after opening a PR, or when asked to "loop the PR review" or "address the bot comments".
---

Run the review loop for one pull request. Use this instead of `psdevmaid:pr-review-loop`, which
assumes a .NET repo with Jira and `AXIS-` branches.

All GitHub reads go through the REST API; `gh pr view` and `gh issue view` fail here with a
GraphQL `projectCards` error.

## Each round

1. **Wait.** Run [`wait-for-bots.sh <n>`](wait-for-bots.sh); do not write your own polling
   loop. It exits 0 once Qodo has posted a code review and its summary says it assessed
   the head commit, and the checks have completed, whatever their results. It exits 1 after
   9 minutes and lists what is missing; give the shell call a 10-minute timeout, and rerun it
   while something is still expected. Empty findings before it exits 0 do not mean
   "no findings". `analyze` is skipped on docs-only and fork pull requests by design, and
   SonarCloud then posts no check.
2. **Read.** Run [`bot-findings.sh <n>`](bot-findings.sh). It prints, as plain text, every
   inline comment from someone else that you have not replied to, the Qodo, SonarCloud, and
   GitGuardian summary comments, and the check status of the head commit. Qodo's comments are HTML; the script strips the markup,
   so do not read raw `gh api` output.
3. **Decide each finding.** Verify it against the code first; bots are sometimes wrong.
   - Real: fix it, with a test first when it is production behavior (see `CLAUDE-baseline.md`).
   - Wrong or out of scope: decline, and say why in the reply.
4. **Commit and push**, only when the round changed files. One follow-up commit per round,
   Conventional Commits, on the PR branch. The `CLAUDE.md` docs-current rule applies to each
   fix. Do not use `--no-verify`. A round that changed nothing skips to the replies, then the
   stop condition.
5. **Reply on each thread** so the script stops listing it:
   `gh api -X POST repos/{owner}/{repo}/pulls/<n>/comments/<comment-id>/replies -f body="<text>"`.
   Say what changed ("Fixed in <sha>: ...") or why not. The comment id is in the script output.
6. Go back to step 1 until the stop condition holds.

## Stop condition

All of these, on the latest head commit:

- `bot-findings.sh` lists no open inline findings, and shows the Qodo summary and the check
  runs described in step 1 (so the bots have actually reported).
- Every CI check is `success` (or `skipped` for path-filtered jobs); none pending.
- `GitGuardian Security Checks` passes, and `analyze` and `SonarCloud Code Analysis` pass
  or are `skipped` for a docs-only or fork pull request.

Cap the loop at five rounds unless the user gave a minimum or maximum. If findings keep arriving after that, stop and report what is
open and why, instead of continuing unattended.

Never merge. Merging is the user's call (`gh pr merge <n> --squash`, see `CLAUDE-baseline.md`).
End with one line: rounds run, findings fixed, findings declined, and the final check state.
