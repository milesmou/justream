#Requires -Version 7.0
[CmdletBinding()]
param([switch]$CheckOnly, [switch]$Android)
$ErrorActionPreference = 'Stop'
Push-Location (Split-Path $PSScriptRoot)
try {
    # Do not inherit build tags, -exec hooks or overlays from the Go environment.
    $previousFlags = $env:GOFLAGS
    $env:GOFLAGS = '-tags=unit'
    go test -short -count=1 -run '^(TestUnitTestsNeverOpenWildcardNetworkListeners|TestLoopbackPolicy|TestJuStreamPolicy|TestReleaseConfigInvariants)$' . ./internal/listener
    if ($LASTEXITCODE) { throw 'Preflight failed. No further tests were started.' }
    if (!$CheckOnly) {
        go test -short -parallel 4 -count=1 . ./internal/...
        if ($LASTEXITCODE) { throw 'Go unit tests failed.' }
        if ($Android) { & (Join-Path $PSScriptRoot 'build-tv-debug.ps1') -Offline -Test }
    }
} finally {
    $env:GOFLAGS = $previousFlags
    Pop-Location
}
