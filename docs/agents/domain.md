# Domain docs

How skills consume this repo's domain documentation. The layout is multi-context.

## Before exploring, read these

- [`GLOSSARY-MAP.md`](../../GLOSSARY-MAP.md), then the `internal/<context>/GLOSSARY.md` of each
  context relevant to the topic.
- The ADRs in [`docs/adr/`](../adr/) that touch the area. All ADRs live there; contexts have
  none of their own.

## Use the glossary's vocabulary

When naming a domain concept (in an issue title, a proposal, a test name), use the glossary's
term and none it lists under _Avoid_. A missing term means either invented language or a real
gap; note a gap for `/domain-modeling`.

## Flag ADR conflicts

If your output contradicts an ADR, say so rather than silently overriding it.
