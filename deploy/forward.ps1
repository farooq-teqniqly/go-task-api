# Dot-sourced by up.ps1 and down.ps1, so both agree on which process is the Keycloak forward.

# Get-KeycloakForward returns the kubectl port-forwards to Keycloak in the kind cluster.
function Get-KeycloakForward {
    Get-Process -Name kubectl -ErrorAction SilentlyContinue | Where-Object {
        # CommandLine is empty on macOS, so ask ps there.
        $line = $IsMacOS ? (ps -ww -o command= -p $_.Id) : $_.CommandLine
        $line -match '--context kind-kind port-forward service/keycloak'
    }
}
