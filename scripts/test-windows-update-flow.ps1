#requires -Version 7.0
[CmdletBinding()]
param([switch]$DisposableMachine)
$ErrorActionPreference = 'Stop'
$project = Join-Path $PSScriptRoot '../desktop/windows.update-tests/UpdateFlow.csproj'
# The console fixture needs only the reference packs installed with the SDK.
& dotnet restore $project --source (Split-Path $project) -p:NuGetAudit=false
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
& dotnet run --no-restore --project $project --configuration Release
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
if ($env:RUNNER_TEMP) {
    @{ success = $true; phase = 'disabled'; downloadRequests = 0 } | ConvertTo-Json |
        Set-Content -LiteralPath (Join-Path $env:RUNNER_TEMP 'cage-smoke-update-disabled.json')
}
