#Requires -Version 7
<#
.SYNOPSIS
Starts the kind cluster that down.ps1 stopped, cloud-provider-kind and the Keycloak
port-forward.

.DESCRIPTION
The cluster must already exist; docs/running-in-kind.md describes creating it. On Windows,
cloud-provider-kind opens in its own administrator window (expect a UAC prompt). The
port-forward opens in its own minimized window. Close a window to stop what runs in it.
Anything already running is left as it is.

.EXAMPLE
./deploy/up.ps1
#>
[CmdletBinding(SupportsShouldProcess)]
param(
    [int]$TimeoutSeconds = 300
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
. (Join-Path $PSScriptRoot 'forward.ps1')

function Assert-Success([string]$What) {
    if ($LASTEXITCODE -ne 0) { throw "$What failed (exit code $LASTEXITCODE)." }
}

function Wait-Until([string]$What, [scriptblock]$Condition) {
    Write-Host "Waiting for $What..."
    $deadline = (Get-Date).AddSeconds($TimeoutSeconds)
    while (-not (& $Condition)) {
        if ((Get-Date) -gt $deadline) { throw "Timed out waiting for $What." }
        Start-Sleep -Seconds 3
    }
}

function Invoke-Kubectl { kubectl --context kind-kind @args }

function Test-Url([string]$Url, [hashtable]$Headers = @{}) {
    try {
        $null = Invoke-WebRequest -Uri $Url -Headers $Headers -TimeoutSec 5
        $true
    }
    catch { $false }
}

foreach ($tool in 'podman', 'kubectl', 'cloud-provider-kind') {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) { throw "$tool is not on PATH." }
}

if (-not $PSCmdlet.ShouldProcess('kind cluster, cloud-provider-kind and Keycloak port-forward', 'Start')) {
    return
}

# Linux runs Podman without a machine.
if (-not $IsLinux) {
    $running = @(podman machine list --format '{{.Running}}')
    Assert-Success 'Listing Podman machines'
    if ($running -notcontains 'true') {
        podman machine start
        Assert-Success 'Starting the Podman machine'
    }
}

$nodes = @(podman ps --all --filter 'label=io.x-k8s.kind.cluster=kind' --format '{{.Names}}')
Assert-Success 'Listing kind nodes'
if ($nodes.Count -eq 0) {
    throw 'There is no kind cluster to start. See "Create the cluster" in docs/running-in-kind.md.'
}
podman start $nodes | Out-Null
Assert-Success 'Starting the kind nodes'

Wait-Until 'the Kubernetes API' { Invoke-Kubectl get nodes *> $null; $LASTEXITCODE -eq 0 }
Invoke-Kubectl wait --for=condition=Ready nodes --all "--timeout=${TimeoutSeconds}s"
Assert-Success 'Waiting for the nodes'
foreach ($workload in 'statefulset/postgres', 'deployment/keycloak', 'deployment/go-task-api') {
    Invoke-Kubectl rollout status $workload "--timeout=${TimeoutSeconds}s"
    Assert-Success "Waiting for $workload"
}

if (-not (Get-Process -Name cloud-provider-kind -ErrorAction SilentlyContinue)) {
    if ($IsWindows) {
        # An elevated window does not inherit this session's variables or PATH.
        $path = (Get-Command cloud-provider-kind).Source.Replace("'", "''")
        $command = "`$env:KIND_EXPERIMENTAL_PROVIDER = 'podman'; & '$path'"
        Start-Process pwsh -Verb RunAs -ArgumentList '-NoExit', '-Command', "`"$command`""
    }
    else {
        throw 'Run "sudo cloud-provider-kind" in another terminal, then run this script again.'
    }
}

# Right after a restart the rollouts above can pass on the status from before the shutdown, and
# the port-forward exits if Keycloak is not listening yet, so start it again until it answers.
$forwardUrl = 'http://localhost:8081/realms/go-task-api'
$script:forward = $null
Wait-Until 'Keycloak on localhost:8081 (if this times out, check that the port is free)' {
    if (Test-Url $forwardUrl) {
        # Another server on the port, such as the compose Keycloak, would answer too.
        if (Get-KeycloakForward) { return $true }
        throw 'Port 8081 is served by something other than the port-forward to kind. Stop it and run this script again.'
    }
    if (-not $script:forward -or $script:forward.HasExited) {
        $window = @{}
        if ($IsWindows) { $window.WindowStyle = 'Minimized' }
        $script:forward = Start-Process kubectl -PassThru @window -ArgumentList `
            '--context', 'kind-kind', 'port-forward', 'service/keycloak', '8081:8080'
    }
    $false
}

# The address in the Service can be stale until cloud-provider-kind updates it, so call it.
$script:apiUrl = $null
Wait-Until 'the API load balancer' {
    $ip = Invoke-Kubectl get service go-task-api -o 'jsonpath={.status.loadBalancer.ingress[0].ip}'
    if (-not $ip) { return $false }
    $script:apiUrl = "http://${ip}:8080"
    Test-Url "$script:apiUrl/openapi.yaml" @{ Host = 'localhost' }
}

Write-Host "`nAPI:      $script:apiUrl (send Host: localhost)"
Write-Host 'Keycloak: http://localhost:8081'
$pgAdmin = Invoke-Kubectl get service pgadmin --ignore-not-found -o 'jsonpath={.status.loadBalancer.ingress[0].ip}'
if ($pgAdmin) { Write-Host "pgAdmin:  http://${pgAdmin}:5050" }
