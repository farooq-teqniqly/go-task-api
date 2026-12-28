# Issue tracker: GitHub

Issues and specs for this repo are GitHub issues on `farooq-teqniqly/go-task-api`. Read and
write them through `gh api`.

`gh issue view`, `gh pr view` and `gh pr edit` fail here with a GraphQL "Projects (classic)"
error, so do not use them. `gh pr create` and `gh pr merge` work.

## Operations

`gh api` fills in `{owner}` and `{repo}` from the clone. Pass a multi-line body with
`-F body=@<file>`.

| Operation | Command |
|---|---|
| Create | `gh api repos/{owner}/{repo}/issues -f title="..." -F body=@<file> -f 'labels[]=ready-for-agent'` |
| Read | `gh api repos/{owner}/{repo}/issues/<n>` |
| Read comments | `gh api repos/{owner}/{repo}/issues/<n>/comments --paginate` |
| Comment | `gh api repos/{owner}/{repo}/issues/<n>/comments -F body=@<file>` |
| Add a label | `gh api repos/{owner}/{repo}/issues/<n>/labels -f 'labels[]=...'` |
| Remove a label | `gh api -X DELETE repos/{owner}/{repo}/issues/<n>/labels/<label>` |
| Close | `gh api -X PATCH repos/{owner}/{repo}/issues/<n> -f state=closed -f state_reason=completed` |
| Database id | `gh api repos/{owner}/{repo}/issues/<n> --jq .id` |
| Add a sub-issue | `gh api repos/{owner}/{repo}/issues/<parent>/sub_issues -F sub_issue_id=<child database id>` |
| Block an issue | `gh api repos/{owner}/{repo}/issues/<n>/dependencies/blocked_by -F issue_id=<blocker database id>` |
| Assign | `gh api repos/{owner}/{repo}/issues/<n>/assignees -f 'assignees[]=<login>'` |

To list open issues (the endpoint also returns pull requests, which the filter drops):

```sh
gh api 'repos/{owner}/{repo}/issues?state=open' --paginate --jq '.[] | select(.pull_request | not)'
```

## Shape of specs and tickets

[#74](https://github.com/farooq-teqniqly/go-task-api/issues/74) and its sub-issues are the
model:

- A spec is a parent issue; its tickets are native sub-issues, with native "blocked by" links.
- A ticket has **Parent**, **What to build**, **Acceptance criteria** and **Blocked by**. The
  first criterion is a failing test, unless the ticket changes no behavior.
- Bodies end with the attribution line from
  [`CLAUDE-baseline.md`](../../CLAUDE-baseline.md#commits-and-pull-requests).
- A ticket is ready to start when all its blockers are closed:
  `gh api repos/{owner}/{repo}/issues/<n> --jq .issue_dependencies_summary.blocked_by` is 0.

## Pull requests as a triage surface

**PRs as a request surface: no.**

## When a skill says "publish to the issue tracker"

Create a GitHub issue.

## When a skill says "fetch the relevant ticket"

Read the issue and its comments as above.

## Wayfinding operations

Used by `/wayfinder`. The map is one issue labeled `wayfinder:map`; its tickets are
sub-issues labeled `wayfinder:<type>` (`research`, `prototype`, `grilling` or `task`).

- **Frontier:** open sub-issues with no assignee and no open blocker, first in map order:
  `gh api repos/{owner}/{repo}/issues/<map>/sub_issues --paginate --jq '.[] | select(.state == "open" and (.assignees | length) == 0 and .issue_dependencies_summary.blocked_by == 0) | "#\(.number) \(.title)"'`
- **Claim:** assign the ticket to the driving developer before any other write.
- **Resolve:** comment with the answer, close the ticket, then add a pointer to the map's
  Decisions-so-far.
