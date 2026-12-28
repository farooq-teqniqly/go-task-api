#Requires -Version 7
<#
.SYNOPSIS
Shuts down everything this repo runs locally: the Keycloak port-forward, cloud-provider-kind,
the kind cluster, the compose services and leftover test containers.

.DESCRIPTION
Data is kept by default: the kind nodes are stopped, not deleted, and compose volumes stay.
Start everything again with up.ps1.

Containers that do not belong to this repo, kind or Testcontainers are left alone.
Testcontainers ones are removed whichever project started them, so do not run this during a
test run. One cloud-provider-kind serves every kind cluster on the machine, so stopping it also
cuts off the load balancers of any other cluster.

.PARAMETER DeleteCluster
Delete the kind cluster instead of stopping it. Its database and Keycloak users are lost.

.EXAMPLE
./deploy/down.ps1 -WhatIf

.EXAMPLE
./deploy/down.ps1 -DeleteCluster
#>
[CmdletBinding(SupportsShouldProcess)]
param(
    [switch]$DeleteCluster
)

Set-StrictMode -Version Latest
$script:failed = $false
. (Join-Path $PSScriptRoot 'forward.ps1')

function Invoke-Step([string]$Target, [string]$Action, [scriptblock]$Command) {
    if (-not $PSCmdlet.ShouldProcess($Target, $Action)) { return }

    Write-Host "${Action}: $Target"
    $global:LASTEXITCODE = 0
    # A failed step must not keep the later ones from running.
    try {
        & $Command
        if ($LASTEXITCODE -ne 0) { throw "exit code $LASTEXITCODE" }
    }
    catch {
        Write-Warning "$Action failed for ${Target}: $_"
        $script:failed = $true
    }
}

function Assert-Stopped([int]$Id) {
    Wait-Process -Id $Id -Timeout 10 -ErrorAction SilentlyContinue
    if (Get-Process -Id $Id -ErrorAction SilentlyContinue) { throw 'the process is still running' }
}

function Get-Container([string]$Filter) {
    $names = @(podman ps --all --filter $Filter --format '{{.Names}}')
    if ($LASTEXITCODE -ne 0) {
        # An empty result here would read as nothing to clean up.
        Write-Warning "Listing containers with $Filter failed (exit code $LASTEXITCODE)."
        $script:failed = $true
    }
    $names
}

foreach ($process in @(Get-KeycloakForward)) {
    Invoke-Step "Keycloak port-forward (PID $($process.Id))" 'Stop' {
        # A kubectl shim and its child both match, and stopping one can end the other.
        Stop-Process -Id $process.Id -Force -ErrorAction SilentlyContinue
        Assert-Stopped $process.Id
    }
}

# Before the containers, or it recreates the load balancer ones removed below.
foreach ($process in @(Get-Process -Name cloud-provider-kind -ErrorAction SilentlyContinue)) {
    Invoke-Step "cloud-provider-kind (PID $($process.Id))" 'Stop' {
        try {
            Stop-Process -Id $process.Id -Force -ErrorAction Stop
        }
        catch {
            if (-not $IsWindows) { throw }
            # It runs as administrator on Windows, so stopping it needs elevation too.
            Start-Process taskkill -ArgumentList '/PID', $process.Id, '/F' -Verb RunAs -Wait
        }
        Assert-Stopped $process.Id
    }
}

if (-not (Get-Command podman -ErrorAction SilentlyContinue)) {
    throw 'podman is not on PATH.'
}

foreach ($name in Get-Container 'label=io.x-k8s.cloud-provider-kind.cluster=kind') {
    Invoke-Step $name 'Remove load balancer' { podman rm --force $name | Out-Null }
}

if ($DeleteCluster) {
    Invoke-Step 'kind cluster' 'Delete' {
        $env:KIND_EXPERIMENTAL_PROVIDER = 'podman'
        kind delete cluster
    }
}
else {
    foreach ($name in Get-Container 'label=io.x-k8s.kind.cluster=kind') {
        Invoke-Step $name 'Stop kind node' { podman stop $name | Out-Null }
    }
}

# Compose needs the credentials in compose.yaml even to stop, and a kind-only setup has none, so
# run it only when there is something to stop.
if (Get-Container 'label=com.docker.compose.project=go-task-api') {
    Invoke-Step 'compose services' 'Stop' {
        $compose = Join-Path $PSScriptRoot '..' 'compose.yaml'
        podman compose --file $compose --profile api --profile tools down
    }
}

foreach ($name in Get-Container 'label=org.testcontainers=true') {
    Invoke-Step $name 'Remove test container' { podman rm --force --volumes $name | Out-Null }
}

if ($script:failed) { exit 1 }
