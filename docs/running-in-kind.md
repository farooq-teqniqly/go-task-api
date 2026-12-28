# Running the API in kind

A companion to the [developer onboarding guide](developer-onboarding.md). It runs the API in a
local [kind](https://kind.sigs.k8s.io/) cluster, with Postgres and [Keycloak](keycloak.md#in-kind), and exposes it with a `LoadBalancer` Service,
which [cloud-provider-kind](https://github.com/kubernetes-sigs/cloud-provider-kind) fulfills.

Every task route needs a Keycloak token (see [Running the API](developer-onboarding.md#running-the-api)),
but there is no TLS. The load balancer address is reachable from your host, and any pod in the
cluster can reach the Service. The `Host` check described in
[Probes and the Host check](#probes-and-the-host-check) is not access control: a client sets
that header itself. Use this setup only on a machine and a cluster you trust, and do not publish
the address to a network.

## Contents

- [Prerequisites](#prerequisites)
- [Create the cluster](#create-the-cluster)
- [Create the database Secret](#create-the-database-secret)
- [Send errors to Sentry](#send-errors-to-sentry)
- [Deploy](#deploy)
- [Start and stop](#start-and-stop)
- [Run your own code](#run-your-own-code)
- [Connect with pgAdmin](#connect-with-pgadmin)
- [Startup order](#startup-order) and [Data lifetime](#data-lifetime)
- [Settings and logs](#settings-and-logs)
- [Probes and the Host check](#probes-and-the-host-check)
- [Clean up](#clean-up)
- [Troubleshooting](#troubleshooting)

## Prerequisites

- [Podman](https://podman.io/), with its machine started on Windows and macOS
  (`podman machine start`).
- [kind](https://kind.sigs.k8s.io/docs/user/quick-start/#installation).
- [kubectl](https://kubernetes.io/docs/tasks/tools/).
- [cloud-provider-kind](https://github.com/kubernetes-sigs/cloud-provider-kind#install),
  which gives `LoadBalancer` Services an external address.
- [PowerShell 7](https://learn.microsoft.com/powershell/scripting/install/installing-powershell),
  which runs the start and stop scripts.

Set the cluster up once ([create it](#create-the-cluster), [its Secrets](#create-the-database-secret),
[deploy](#deploy)); after that, [start and stop](#start-and-stop) it with the scripts.

## Create the cluster

The cluster config is [`deploy/kind/cluster.yaml`](../deploy/kind/cluster.yaml): one control-plane
node and one worker. It pins the node image by digest. Keep the pin: cloud-provider-kind needs
Kubernetes 1.31 or later, and a kind release can default to an image its own kubeadm config
format does not support. When you upgrade kind, take a new image and digest from that release's
notes.

```sh
kind create cluster --config deploy/kind/cluster.yaml
kubectl version
```

This creates a cluster named `kind` and points `kubectl` at it. If that cluster already exists,
you do not need to create it: go to [Start and stop](#start-and-stop). The server version must be
1.31 or later.

## Create the database Secret

The base deploys Postgres beside the API, and both read their credentials from one Secret,
`postgres-credentials`. Kustomize generates it from a gitignored env file, so nothing secret is
committed. From the repo root:

To use the same credentials as compose, run this from the repo root in a Bash shell (Git Bash
on Windows):

```sh
bash deploy/k8s/env.sh
```

[`env.sh`](../deploy/k8s/env.sh) writes `postgres.env`, Keycloak's
[`keycloak.env`](../deploy/keycloak/keycloak.env.example), [`sentry.env`](#send-errors-to-sentry) and the pgAdmin add-on's `pgadmin.env`
from your exported variables and `.env`, taking any value they do not set from `.env.example`,
and overwrites existing files. It does not write `pgadmin.env` while the pgAdmin password is
the placeholder, nor `keycloak.env` while the Keycloak admin password or test client secret is. On a database that already exists, new credentials also need
[Changing the password](#changing-the-password). To set values by hand instead:

```sh
cp deploy/k8s/base/postgres.env.example deploy/k8s/base/postgres.env
```

Edit `postgres.env` and set `POSTGRES_PASSWORD`; the keys are listed in
[`postgres.env.example`](../deploy/k8s/base/postgres.env.example). Keep the password free of
characters that need escaping in a URL (`@ : / ? # %`), because the API's `DATABASE_URL` is built
from it. `kubectl apply -k` fails until the file exists, and until
`deploy/keycloak/keycloak.env` and `deploy/k8s/base/sentry.env` exist too (copy each `.example`
when setting values by hand). The Postgres image tag in
[`postgres.yaml`](../deploy/k8s/base/postgres.yaml) must match `compose.yaml` and the test
support package; a test fails if it does not.

## Send errors to Sentry

The API reports to [Sentry](sentry.md) when `deploy/k8s/base/sentry.env` holds a DSN. The file
is gitignored and must exist, but the DSN may be empty, which leaves Sentry off.

`bash deploy/k8s/env.sh` writes it from `SENTRY_DSN`, exported or in `.env`; an exported empty value leaves Sentry off. It also rewrites
the other env files, as [above](#create-the-database-secret). To write only this one, copy the
example and set the DSN:

```sh
cp deploy/k8s/base/sentry.env.example deploy/k8s/base/sentry.env
```

A cluster that was set up before this file existed needs it too, or `kubectl apply -k` fails.
After changing the DSN, run `kubectl apply -k deploy/k8s/base` again; it replaces the pod.

Events from the cluster have the environment `kind`, so 1 request in 10 is traced; every error
is sent. The release is the image tag in
[`deployment.yaml`](../deploy/k8s/base/deployment.yaml), which
[`kustomization.yaml`](../deploy/k8s/base/kustomization.yaml) copies into `SENTRY_RELEASE`.

## Deploy

The manifests run the released image whose tag is set in
[`deployment.yaml`](../deploy/k8s/base/deployment.yaml). To run unreleased changes instead, see
[Run your own code](#run-your-own-code).

```sh
kubectl apply -k deploy/k8s/base
```

Then run [`up.ps1`](#start-and-stop), which waits for the pods and prints the API's address.

This was verified on Windows 11 with Podman (a WSL2 machine) and cloud-provider-kind in its
tunnel mode, where the tool prints `Starting tunnel on 10.89.3.9:8080` and that address is
reachable directly from the Windows host. On other platforms the address and how you reach it
may differ; read the address cloud-provider-kind prints.

```sh
curl -i -H "Host: localhost" http://<EXTERNAL-IP>:8080/openapi.yaml
```

The address changes each time cloud-provider-kind restarts, so take it from the latest `up.ps1`
output or from `kubectl get service go-task-api`.

In PowerShell, use `curl.exe`.

The Service is [`service.yaml`](../deploy/k8s/base/service.yaml). The published image is
`linux/amd64` only, so on an arm64 machine the pod fails with an exec format error; build and load
your own image instead (see [Run your own code](#run-your-own-code)).

To check the whole API, run the [Bruno collection](developer-onboarding.md#end-to-end-tests-with-bruno)
with the `kind` environment. The Service's address changes whenever cloud-provider-kind
restarts, so read it from the cluster on each run instead of storing it:

The collection signs in with Google through Keycloak, on the port-forward that `up.ps1`
starts. The app signs in for you. The CLI
cannot, so it needs a test service account's token, and the API, which accepts the `go-task-api`
realm in kind, must be switched to the test realm first:

```sh
kubectl set env deployment/go-task-api \
  OIDC_ISSUER=http://localhost:8081/realms/go-task-api-test \
  OIDC_KEYS_URL=http://keycloak:8080/realms/go-task-api-test/protocol/openid-connect/certs
kubectl rollout status deployment/go-task-api
```

Then get `TOKEN` as in [Running the API](developer-onboarding.md#running-the-api), with the
`KEYCLOAK_TEST_CLIENT_SECRET` from `deploy/keycloak/keycloak.env`, and pass it:

```sh
cd bruno
bru run --env kind --env-var "accessToken=$TOKEN" --env-var baseUrl=http://$(kubectl get service go-task-api -o jsonpath='{.status.loadBalancer.ingress[0].ip}'):8080
```

In PowerShell, with the token in `$token`:

```powershell
$ip = kubectl get service go-task-api -o jsonpath='{.status.loadBalancer.ingress[0].ip}'
if (-not $ip) { throw 'EXTERNAL-IP is still pending; is cloud-provider-kind running?' }
bru run --env kind --env-var "accessToken=$token" --env-var baseUrl=http://${ip}:8080
```

[`kind.bru`](../bruno/environments/kind.bru) holds a placeholder `baseUrl`, so a run without
`--env-var` fails with a DNS error for `pass-baseUrl-with-env-var.invalid` instead of calling a
stale address.

The environment also sets `hostHeader: localhost`, which
[`collection.bru`](../bruno/collection.bru) sends as the `Host` header so the API's Host check
passes.

## Start and stop

In PowerShell 7, from the repo root (from another shell, `pwsh deploy/up.ps1`):

```powershell
./deploy/up.ps1     # start
./deploy/down.ps1   # stop, keeping the data
```

[`up.ps1`](../deploy/up.ps1) starts the Podman machine if needed, the kind nodes,
cloud-provider-kind and a port-forward to Keycloak on `localhost:8081`, waits until they answer,
and prints the API and pgAdmin addresses. It leaves what is already running alone, so you can run
it again. Stop a compose Keycloak first (`podman compose down`): it uses the same port, and the
script stops with an error when something else answers there.

On Windows, cloud-provider-kind must run as administrator, so the script opens it in its own
window after a UAC prompt. Without that, the Service can still get an `EXTERNAL-IP`, but the
tunnel to the address does not come up and every request to it times out. On macOS and Linux the
script does not start it: run `sudo cloud-provider-kind` in another terminal and leave it running.
If it is not running, the script stops and asks for it.

[`down.ps1`](../deploy/down.ps1) stops the port-forward, cloud-provider-kind and the kind nodes,
runs `compose down` for every profile, and removes leftover Testcontainers containers, so do not
run it during a test run. It keeps the cluster's data and the compose volumes. `-WhatIf` lists
what it would do. On macOS and Linux, stop cloud-provider-kind with Ctrl+C first. One
cloud-provider-kind serves every kind cluster on the machine, so stopping it also cuts off the
load balancers of any other cluster.

The scripts were run on Windows 11 with Podman; they have not been run on macOS or Linux.

## Run your own code

Build the image, then copy it into the cluster, which cannot see your local images. Run from
the repo root:

```sh
podman build -t go-task-api:dev .
podman save -o go-task-api.tar localhost/go-task-api:dev
kind load image-archive go-task-api.tar
kubectl set image deployment/go-task-api go-task-api=localhost/go-task-api:dev
kubectl rollout status deployment/go-task-api
```

Delete `go-task-api.tar` afterwards; do not commit it.

After another change, repeat with a new tag (`dev2`, and so on). Reusing a tag leaves the
Deployment unchanged, so no new pod starts.

`SENTRY_RELEASE` still names the released image. If Sentry is on, set it to tell your build
apart: `kubectl set env deployment/go-task-api SENTRY_RELEASE=dev`.

`kubectl set image` and `kubectl set env` change the live Deployment only. Running
`kubectl apply -k deploy/k8s/base` again reverts them to what the manifests say.

## Connect with pgAdmin

[`deploy/k8s/tools`](../deploy/k8s/tools/) is an optional add-on, like the compose `tools`
profile. It runs pgAdmin in the cluster, behind its own `LoadBalancer` Service, so Postgres
itself stays inside the cluster. Deploy the base first, then from the repo root:

```sh
bash deploy/k8s/env.sh   # login from .env; see "Create the database Secret"
# if you wrote postgres.env by hand, do not run env.sh, which overwrites it; instead copy
# deploy/k8s/tools/pgadmin.env.example to pgadmin.env and set your own email and password
kubectl apply -k deploy/k8s/tools
kubectl rollout status deployment/pgadmin
kubectl get service pgadmin
```

Open `http://<EXTERNAL-IP>:5050` and log in with the values from `pgadmin.env`. The
`go-task-api` server is already registered; enter the database password from
`deploy/k8s/base/postgres.env` when you connect.

After changing `pgadmin.env`, run `kubectl apply -k deploy/k8s/tools` again; it replaces the pod.

The connection is plain HTTP, so do not publish the address to a network. pgAdmin has no
volume, so its saved settings are lost when the pod restarts. Remove it with
`kubectl delete -k deploy/k8s/tools`.

## Startup order

Apply everything at once. The API retries its first database connection for a while and applies
its migrations, so it can start before Postgres is ready. Its readiness probe (`/readyz`) keeps
the pod out of the Service until the database answers, and a pod that gives up before then is
restarted by the kubelet. Postgres has its own `pg_isready` probes.

## Data lifetime

Postgres is a single-replica StatefulSet whose 1Gi volume comes from kind's default storage
class. Tasks survive deleting the API pod or the Postgres pod (`kubectl delete pod postgres-0`):
the replacement mounts the same volume. They do not survive `kind delete cluster`, which removes
the volumes with the cluster. Deleting the StatefulSet leaves its volume claim behind; delete
`pvc/data-postgres-0` to start with an empty database.

### Changing the password

Postgres keeps the password it was first initialized with, so editing `postgres.env` alone leaves
the API unable to log in. To rotate without losing tasks, change the role's password in the
running database (`tasks` is the example user; use your `POSTGRES_USER`), then update the Secret and restart the API:

```sh
echo "ALTER ROLE tasks PASSWORD 'new-password';" | kubectl exec -i postgres-0 -- sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"'
# edit POSTGRES_PASSWORD in deploy/k8s/base/postgres.env, then:
kubectl apply -k deploy/k8s/base
kubectl rollout restart deployment/go-task-api
kubectl rollout restart statefulset/postgres
```

Deleting `pvc/data-postgres-0` instead resets the database, and its data with it.

## Settings and logs

The base manifest sets `LOG_LEVEL=info`, so the Debug-level access log is off. To turn it on,
edit the value in [`deployment.yaml`](../deploy/k8s/base/deployment.yaml) and apply again, or
override it on the live Deployment (a later `kubectl apply` reverts that):

```sh
kubectl set env deployment/go-task-api LOG_LEVEL=debug   # starts a new pod
kubectl set env deployment/go-task-api --list
kubectl logs -f deployment/go-task-api
```

[Running the API](developer-onboarding.md#running-the-api) describes the settings and headers.

## Probes and the Host check

The image sets `REQUIRE_LOOPBACK_HOST=true`, so it answers only requests whose `Host` is
`localhost` or a loopback IP, and returns 421 otherwise. The `EXTERNAL-IP` is not a loopback
address, so a call to it gets 421 unless it sends `Host: localhost`. Send the header instead of
turning the check off.

An HTTP probe from the kubelet gets 421 unless it sends a loopback `Host`. The manifest's probes
set `httpHeaders: [{name: Host, value: localhost}]` on their `httpGet`; keep it if you add a probe.
The readiness probe calls `GET /readyz`, which pings the database: a database outage takes the
pod out of the Service (503) and puts it back when the database answers, with no restart. The
liveness probe does not touch the database.

Calling the Service from another pod, by its Service name, also gets 421. Allowing that takes
`REQUIRE_LOOPBACK_HOST=false`, which turns off the protection against DNS rebinding, and then
a web page may be able to reach the API by DNS rebinding. Do not do it in a cluster shared with
workloads you do not trust, or expose the Service outside your machine.

## Clean up

To remove the cluster and everything in it, including its database and Keycloak users:

```powershell
./deploy/down.ps1 -DeleteCluster
```

To use it again, set it up from [Create the cluster](#create-the-cluster).

## Troubleshooting

| Symptom | Cause and fix |
|---------|---------------|
| `EXTERNAL-IP` stays `<pending>` | cloud-provider-kind is not running. Run [`up.ps1`](#start-and-stop). |
| `isIP` or `Failed to install Gateway API CRDs` from cloud-provider-kind | The cluster runs Kubernetes older than 1.31. Recreate it from `deploy/kind/cluster.yaml`. |
| `failed to init node with kubeadm` ... `old API spec` | The node image is newer than this kind release supports. Use the pinned image. |
| `ErrImagePull` for a `localhost/...` image | The image was not loaded. Repeat `podman save` and `kind load`. |
| Requests to `EXTERNAL-IP` time out, but the pod is ready and its probes pass | cloud-provider-kind is not running (the Service keeps its last `EXTERNAL-IP`) or, on Windows, is not running as administrator, in which case it logs `error setting up tunnels`. Stop it if it is running, then run [`up.ps1`](#start-and-stop) and use the address it prints. The probes run inside the cluster, so they pass either way. |
| `up.ps1` reports that port 8081 is served by something else, or times out waiting for Keycloak | Something else holds port 8081, such as the compose Keycloak or a port-forward you started yourself. Stop it and run the script again. |
| 421 | See [Probes and the Host check](#probes-and-the-host-check). |
