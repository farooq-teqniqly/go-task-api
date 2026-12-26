---
name: local-review
description: Review the diff since a fixed point on two separate axes, Standards (this repo's CLAUDE*.md rules) and Spec (the originating issue). Runs inline for small diffs, with parallel sub-agents only for large ones. Use after implementing an issue, or when asked to review a branch or "since X".
---

Review the changes since a fixed point on two axes, reported separately: a change can pass one
and fail the other.

## 1. Pin the fixed point

Use the ref the user gave; default to `main`. Run `git rev-parse <ref>`. The diff is
`git diff --merge-base <ref>` plus `git ls-files --others --exclude-standard`; the commits are
`git log <ref>..HEAD --oneline`. Stop here if the ref is bad, or if both the diff and the untracked
list are empty. Read the untracked files too; the commands only name them.

Size it: the `--shortstat` total of `git diff --merge-base <ref>` plus the line count of each
untracked file (`git ls-files --others --exclude-standard | xargs wc -l`).

- **Small** (under about 400 changed lines): review both axes yourself, inline.
- **Large**: one sub-agent per axis, in parallel, each given the diff commands, its sources, and
  the brief below. Sub-agents start cold, so paste in what they need.

## 2. Find the spec

In order: an issue number in a commit message (`Closes #N`); a path or number the user gave; a
doc under `docs/` matching the branch. Read an issue with
`gh api repos/{owner}/{repo}/issues/<n> --jq '.title, .body'`; `gh issue view` and `gh pr view` fail
here with a GraphQL `projectCards` error. For a child ticket, read its parent spec too. No spec found: ask once; if there
is none, skip the Spec axis and say so.

## 3. Standards axis

Sources: `CLAUDE.md`, `CLAUDE-baseline.md`, `CLAUDE-domain-driven-design.md`, and the docs the
diff touches. Mechanical rules (gofmt, vet, markdownlint, the archtest rules, the image pin) belong
to the checks; skip them.

Report every documented-rule violation with the rule's file and wording, and the hunk. Check the
rules reviewers miss most: the docs-current rule (does each doc statement the diff touches or makes stale still hold),
test naming and Arrange/Act/Assert, exported doc comments, error wrapping, U.S. English,
Conventional Commit subject and the attribution line.

Then the smell baseline, as judgement calls only, never violations. A documented repo rule
beats it. Smells: Mysterious Name, Duplicated Code, Feature Envy, Data Clumps, Primitive
Obsession, Repeated Switches, Shotgun Surgery, Divergent Change, Speculative Generality,
Message Chains, Middle Man, Refused Bequest.

## 4. Spec axis

Quote the spec line for each finding:

- **Missing or partial**: an acceptance criterion with no matching change.
- **Scope creep**: behavior in the diff nobody asked for.
- **Wrong**: a criterion that looks done but is not (read the code, then check it against the
  criterion's exact words).
- **Unverified**: a criterion the diff cannot prove, such as a manual check. Say what evidence
  exists.

## 5. Report

Two sections, `## Standards` and `## Spec`, each ordered by severity, each finding as
`file:line - finding - quoted rule or spec line`. A skipped axis keeps its heading with one
line saying it was skipped and why. Do not merge or rerank across axes. End with
one line: the finding count per axis and the worst finding within each.

Done when every acceptance criterion and every changed file is accounted for on its axis.
