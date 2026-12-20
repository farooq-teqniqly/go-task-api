# Running the API in kind

A companion to the [developer onboarding guide](developer-onboarding.md). It runs the API in a
local [kind](https://kind.sigs.k8s.io/) cluster, reachable at `http://localhost:8080` with no
port-forward.

## Contents

- [Prerequisites](#prerequisites)
- [Create the cluster](#create-the-cluster)
- [Deploy the released image](#deploy-the-released-image)
- [Run your own code](#run-your-own-code)
- [Settings and logs](#settings-and-logs)
- [Probes and the Host check](#probes-and-the-host-check)
- [Clean up](#clean-up)
- [Troubleshooting](#troubleshooting)

## Prerequisites

- [Podman](https://podman.io/), with its machine started on Windows and macOS
  (`podman machine start`).
- [kind](https://kind.sigs.k8s.io/docs/user/quick-start/#installation).
- [kubectl](https://kubernetes.io/docs/tasks/tools/).
- Port 8080 free on your machine. Stop any `go run ./cmd/api` or port-forward first.

## Create the cluster

A kind node is itself a container, so a NodePort is reachable from your machine only if the
port is published when the cluster is created. Save this as `kind-config.yaml`:

```yaml
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
  - role: control-plane
    extraPortMappings:
      - containerPort: 30910 # the Service's node port
        hostPort: 8080 # the port on your machine
        listenAddress: "127.0.0.1"
```

Keep `listenAddress`. The API has no authentication, and without it the port is published to
your network.

```sh
kind create cluster --config kind-config.yaml
```

This creates a cluster named `kind` and points `kubectl` at it. If that cluster already exists,
it has to be deleted first (see [Clean up](#clean-up)); a port cannot be added to a running one.

## Deploy the released image

```sh
kubectl create deployment go-task-api --image=ghcr.io/farooq-teqniqly/go-task-api:0.1.0
kubectl create service nodeport go-task-api --tcp=8080:8080 --node-port=30910
kubectl rollout status deployment/go-task-api
curl -i localhost:8080/openapi.yaml
```

In PowerShell, use `curl.exe`. The Service finds the pods by the label `app=go-task-api`, so
keep its name the same as the Deployment's.

To check the whole API, run the [Bruno collection](developer-onboarding.md#end-to-end-tests-with-bruno)
with the `local` environment.

Run one replica, the default. Storage is in memory, so each pod has its own tasks, and they are
lost when the pod restarts.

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

## Settings and logs

```sh
kubectl set env deployment/go-task-api LOG_LEVEL=debug   # starts a new pod
kubectl set env deployment/go-task-api --list
kubectl logs -f deployment/go-task-api
```

[Running the API](developer-onboarding.md#running-the-api) describes the settings and headers.

## Probes and the Host check

The image sets `REQUIRE_LOOPBACK_HOST=true`, so it answers only requests whose `Host` is
`localhost` or a loopback IP, and returns 421 otherwise. Calls to `localhost:8080` pass, so
leave the setting alone.

An HTTP probe from the kubelet gets 421. Keep the check on and add
`httpHeaders: [{name: Host, value: localhost}]` to the probe's `httpGet`.

Calling the Service from another pod, by its Service name, also gets 421. Allowing that takes
`REQUIRE_LOOPBACK_HOST=false`, which turns off the protection against DNS rebinding, and then
any pod that can reach the Service can act as any owner. Do not do it in a cluster shared with
workloads you do not trust, or expose the Service outside your machine.

## Clean up

```sh
kind delete cluster
```

This removes the cluster and everything in it.

## Troubleshooting

| Symptom | Cause and fix |
|---------|---------------|
| Connection refused on `localhost:8080` | The cluster was created without the config above, or the Service's node port is not 30910. Check `podman ps` and `kubectl get service`. |
| `port is already allocated` or `address already in use` when creating the cluster | Something else holds port 8080. Stop it, or change `hostPort`. |
| `ErrImagePull` for a `localhost/...` image | The image was not loaded. Repeat `podman save` and `kind load`. |
| 421 | See [Probes and the Host check](#probes-and-the-host-check). |
