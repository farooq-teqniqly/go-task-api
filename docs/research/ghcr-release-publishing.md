# Publishing the container image to GHCR on release

Researched 2026-12-19. Sources are GitHub, Docker, and Podman documentation, the action
repositories, the GitHub API, and the `farooq-teqniqly/trainfree` repository. Nothing in either
repository or in GitHub settings was changed by the research, and the workflow has not been run on GitHub.

## Short answer: public or private?

The image belongs to your personal account, not to the repository. You choose whether it is
public or private.

**Do not assume which one the first publish produces -- check it.** GitHub's docs disagree:

- "When you first publish a package that is scoped to your personal account, the default
  visibility is private and only you can see the package."
  ([access control and visibility][vis])
- "When you first publish a package, the default visibility is private."
  ([Container registry][cr])
- "by default if a workflow creates a package using the `GITHUB_TOKEN`, then: The package
  inherits the visibility and permissions model of the repository where the workflow is run."
  ([publishing with Actions][pub])
- "the package automatically inherits the access permissions (but not the visibility) of the
  linked repository." ([access control and visibility][vis])

This repository is public and the plan is to publish from a workflow, which is exactly where
the statements conflict. The image could come out public or private. After the first release,
read the setting on the package page, or try an anonymous pull after `podman logout ghcr.io`.

- If it is private, you can make it public: package page, **Package settings**, **Danger Zone**,
  **Change visibility**.
- **Making a package public is one-way.** "Once you make a package public, you cannot make it
  private again." ([access control and visibility][vis])
- If the image must never be public, do not rely on the default. Check it right after the first
  publish. If it came out public, the quoted rule says it cannot be switched back.

## Current state (GitHub API, 2026-12-19)

| Item | Result |
| --- | --- |
| `farooq-teqniqly/go-task-api` | Public, owned by a user account; no tags or releases returned |
| `farooq-teqniqly/trainfree` | Public, owned by a user account; has releases up to `v2.1.1` |
| Existing container packages | **Not verified.** `GET /user/packages?package_type=container` returned 403: `You need at least read:packages scope to list packages.` Token scopes were not changed. |
| Workflows that push images | None in `go-task-api` (`.github/workflows/ci.yaml` only builds and runs one). trainfree's workflows deploy to Cloudflare Workers, not to a registry. |
| Default `GITHUB_TOKEN` permission here | `read` (`GET .../actions/permissions/workflow`), so a publish job must declare `packages: write` |

## 1. How GHCR works

- Images are named `ghcr.io/NAMESPACE/IMAGE_NAME:TAG`, where `NAMESPACE` is "the personal
  account or organization to which you want the image to be scoped." ([Container registry][cr])
  Here that is `ghcr.io/farooq-teqniqly/go-task-api`.
- Image names must be lowercase. `docker/metadata-action` lowercases the image name for you
  ([metadata-action README][meta], "Image name and tag sanitization").
- A package is scoped to a personal account or an organization and has its own visibility and
  access list, separate from any repository ([permissions][perm]). Teams cannot be given access
  to a personal-account package ([access control and visibility][vis]).
- Limits: 10 GB per layer and a 10-minute upload timeout ([Container registry][cr]).

### Linking to the repository

- Linking shows the repository's information and README on the package page, and lets the
  package inherit the repository's access permissions ([connecting a repository][link]).
  Inherited access is about who has read, write, or admin -- see the conflict above for
  visibility.
- Publishing from a workflow with `GITHUB_TOKEN` links the workflow's repository automatically
  ([Container registry][cr]). The `org.opencontainers.image.source` label does the same for
  images pushed by hand. `docker/metadata-action` emits that label in its `labels` output
  ([metadata-action README][meta]), so the Dockerfile needs no change.
- Automatic inheritance applies only when the link exists before the first publish
  ([access control and visibility][vis]).
- **Do not push by hand first.** "the `GITHUB_TOKEN` will not have permission to push the
  package if you have previously pushed a package to the same namespace, but have not connected
  the package to the repository." ([Container registry][cr]) If that happens, connect the
  package to the repository, or add the repository under **Manage Actions access**.

### Publishing with `GITHUB_TOKEN`

No personal access token (PAT) or stored secret is needed. Give the job `packages: write` and
log in to `ghcr.io` with `${{ github.actor }}` and `${{ secrets.GITHUB_TOKEN }}`
([publishing Docker images][docker-pub]).

## 2. Pulling with Podman

| Package visibility | Authentication |
| --- | --- |
| Public | None: "public packages allow anonymous access and can be pulled without authentication" ([permissions][perm]) |
| Private | A PAT (classic) with `read:packages` |

The Container registry page also says "You need an access token to publish, install, and delete
private, internal, and public packages" ([Container registry][cr]). That conflicts with the
container-specific statement above, which this note follows.

GitHub Packages supports only PATs (classic), not fine-grained tokens ([Container registry][cr]).
Scopes: `read:packages` to pull, `write:packages` to push, `delete:packages` to delete. For
local pulls, create a token with only `read:packages`:
<https://github.com/settings/tokens/new?scopes=read:packages>.

PowerShell, with the token in `$env:CR_PAT`:

```powershell
$env:CR_PAT | podman login ghcr.io -u farooq-teqniqly --password-stdin
podman pull ghcr.io/farooq-teqniqly/go-task-api:0.1.0
podman run --rm -p 127.0.0.1:8080:8080 ghcr.io/farooq-teqniqly/go-task-api:0.1.0
```

`--password-stdin` is documented in [podman login][podman]. The credential is saved
base64-encoded, not encrypted; on Windows the documented primary file is
`$HOME/.config/containers/auth.json` ([containers-auth.json][authjson]). Run
`podman logout ghcr.io` to remove it. Keep the `127.0.0.1:` prefix: the API has no
authentication.

## 3. Cost, storage, and bandwidth

- **Container registry today:** "Container image storage and bandwidth for the Container
  registry is currently free. If you use Container registry, you'll be informed at least one
  month in advance of any change to this policy." ([Packages billing][bill])
- **GitHub Packages in general:** free for public packages. Private packages draw on a plan
  quota -- GitHub Free: 500 MB storage (shared with Actions artifacts) and 1 GB transfer per
  month; Pro: 2 GB and 10 GB ([Packages billing][bill]). This would matter for private images
  only if the free container policy ends.
- Transfer for downloads made from Actions with `GITHUB_TOKEN` is not counted
  ([Packages billing][bill]).

## 4. The trainfree release tag pattern

Source: `.github/workflows/deploy.yaml` and `CLAUDE.md` in `farooq-teqniqly/trainfree` (local
clone at `C:\src\my\trainfree`, commit `1e9dfc7`).

| Aspect | What trainfree does |
| --- | --- |
| Trigger | `on.push.tags: "v*.*.*"`, plus `workflow_dispatch` (`deploy.yaml`) |
| Format | `vMAJOR.MINOR.PATCH`. `CLAUDE.md` ("Deploy: tag-per-slice") says `v0.0.N`, bumping to `v0.1.0` at a milestone; actual tags have since reached `v2.1.1`. |
| Validation of format | Only the glob. It would also match `v1.2.3-rc.1` or `va.b.c`, because `*` matches any characters except `/` ([workflow syntax][syntax]). |
| Validation of source | The tagged commit must be an ancestor of `origin/main` (`git merge-base --is-ancestor`), with `fetch-depth: 0` |
| Version stamp | `version=$GITHUB_REF_NAME` (keeps the `v`) and the 7-character commit SHA; compiled in as `<tag>+<sha>` |
| GitHub release | A separate `create-release` job with `contents: write`, only on tag push, after deploy succeeds: `gh release create <tag> --title <tag> --generate-notes`, skipped if the release exists |
| Image tags | **None.** trainfree publishes no container image, so how image tags are derived is a new choice for this repository (below). |

So "creating a release" in trainfree means **pushing the tag**; the workflow creates the GitHub
release afterward. Copy that direction. A release created by a workflow with `GITHUB_TOKEN`
does not trigger another `on: release` workflow ([GITHUB_TOKEN][token]).

```bash
git switch main && git pull
git tag -a v0.1.0 -m v0.1.0
git push origin v0.1.0
```

Do not push more than three tags at once; no event is created for them ([events][events]).

## 5. Recommended workflow

### Image tags

For git tag `v1.2.3` ([metadata-action README][meta]):

| Image tag | Note |
| --- | --- |
| `1.2.3` | No `v`; use `pattern={{raw}}` to keep it |
| `1.2` | Moves with each patch |
| `1` | Moves with each minor; disabled for `v0.x` in the workflow |
| `latest` | Added automatically by default (`flavor: latest=auto`) |

- A prerelease such as `v1.3.0-rc.1` gets only its full version from the `semver` patterns.
- By default, releasing an older line (`v1.0.1` after `v2.0.0`) moves `latest` back to it. The
  workflow sets `flavor: latest=false` and moves `latest`, `X`, and `X.Y` only forward.

### Action versions

This repository pins actions to a commit SHA with a version comment (`ci.yaml`), and
`.github/dependabot.yml` updates the pins. trainfree mostly uses major tags; the workflow follows
this repository. Latest releases, resolved through the GitHub API on 2026-12-19:

| Action | Version | Commit |
| --- | --- | --- |
| [actions/checkout](https://github.com/actions/checkout/releases) | v7.0.1 | `3d3c42e5aac5ba805825da76410c181273ba90b1` |
| [docker/setup-buildx-action](https://github.com/docker/setup-buildx-action/releases) | v4.4.1 | `f87e5991a6d7451dcb8d9637bfbc97413f497069` |
| [docker/login-action](https://github.com/docker/login-action/releases) | v4.8.0 | `8aa5831fb8d48d8f76594c7ddde61ae58019f550` |
| [docker/metadata-action](https://github.com/docker/metadata-action/releases) | v6.2.0 | `dc802804100637a589fabce1cb79ff13a1411302` |
| [docker/build-push-action](https://github.com/docker/build-push-action/releases) | v7.4.0 | `c3c9e263c25d99ce0380d002d59b67737d91b0dc` |

### The workflow

Adopted as [`.github/workflows/release.yaml`](../../.github/workflows/release.yaml), with a smoke
test of the image before the push. It pushes that tested image with `docker push`, so the
published image carries no BuildKit provenance. Decided: public image, tags without `v`, `linux/amd64` only,
no signed attestation, first version `v0.1.0`.

- `context: .` builds from the checked-out files; without it the action uses the Git context
  ([build-push-action README][bpa]).
- For public repositories, `build-push-action` adds `mode=max` provenance by default when it
  pushes ([Docker attestations][attest-docker]). The workflow loads the image instead, with
  provenance off.
- `ci.yaml` does not run on tags; the ancestor check only shows the commit is on `main`, not
  that its CI run passed.

### Multi-arch

The workflow builds `linux/amd64` only, which covers a typical x86-64 Windows machine with Podman
and x86-64 Linux hosts. For `linux/arm64` too:

- The final image stage and a `CGO_ENABLED=0` Go build suit cross-compiling.
- As written, the Dockerfile would compile the arm64 binary under QEMU emulation, which also
  needs `docker/setup-qemu-action` on the runner and can be much slower
  ([Docker multi-platform][multi]).
- Better: cross-compile. Change the build stage to
  `FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27.3 AS build`, add
  `ARG TARGETOS TARGETARCH`, and pass `GOOS=$TARGETOS GOARCH=$TARGETARCH` to `go build`
  ([Docker multi-platform][multi]). Then set `platforms: linux/amd64,linux/arm64`. Check that
  the Podman builds used locally and in CI still work after that change.

## Not verified

- Which visibility the first workflow publish from this public repository produces.
- Whether any container package already exists under the account (no `read:packages`).
- The workflow has not been run.

[cr]: https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry
[vis]: https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility
[perm]: https://docs.github.com/en/packages/learn-github-packages/about-permissions-for-github-packages
[link]: https://docs.github.com/en/packages/learn-github-packages/connecting-a-repository-to-a-package
[pub]: https://docs.github.com/en/packages/managing-github-packages-using-github-actions-workflows/publishing-and-installing-a-package-with-github-actions
[docker-pub]: https://docs.github.com/en/actions/tutorials/publish-packages/publish-docker-images
[bill]: https://docs.github.com/en/billing/concepts/product-billing/github-packages
[syntax]: https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax
[events]: https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows
[token]: https://docs.github.com/en/actions/concepts/security/github_token
[meta]: https://github.com/docker/metadata-action/blob/master/README.md
[bpa]: https://github.com/docker/build-push-action/blob/master/README.md
[attest-docker]: https://docs.docker.com/build/ci/github-actions/attestations/
[multi]: https://docs.docker.com/build/building/multi-platform/
[podman]: https://docs.podman.io/en/latest/markdown/podman-login.1.html
[authjson]: https://github.com/containers/container-libs/blob/main/image/docs/containers-auth.json.5.md
