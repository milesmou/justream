#Requires -Version 7.0
param(
    [string]$OutDir,
    [switch]$WithInstaller,
    [ValidateRange(1, 20)]
    [int]$KeepReleases = 1
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot
$revision = git -C $repo rev-parse HEAD
if ($LASTEXITCODE -ne 0) { throw 'Run from a Git checkout.' }
if (git -C $repo status --porcelain) { throw 'Commit the source before building a snapshot.' }
$managedOut = -not $OutDir
if ($managedOut) { $OutDir = Join-Path $repo "build.noindex/release-$($revision.Substring(0,12))" }
$OutDir = [IO.Path]::GetFullPath($OutDir)
$outExisted = Test-Path $OutDir
$succeeded = $false
$tempRoot = Join-Path ([IO.Path]::GetTempPath()) "justream-build/$(Get-Date -Format yyyy-MM-dd)"
$work = Join-Path $tempRoot "mydouyin-build-$([Guid]::NewGuid().ToString('N'))"
New-Item -ItemType Directory -Path $work -Force | Out-Null
$previousSigningKey = $env:MYGO_UPDATER_PRIVATE_KEY
try {
    git -C $repo archive --format=zip -o (Join-Path $work 'source.zip') $revision
    if ($LASTEXITCODE -ne 0) { throw 'Cannot archive the source commit.' }
    $source = Join-Path $work 'source'
    Expand-Archive (Join-Path $work 'source.zip') $source
    if (-not $previousSigningKey) {
        $keyPath = Join-Path $env:APPDATA 'mygo/update-keys/JuStream/mygo-update.key'
        if (Test-Path -LiteralPath $keyPath -PathType Leaf) {
            $env:MYGO_UPDATER_PRIVATE_KEY = (Get-Content -LiteralPath $keyPath -Raw).Trim()
        }
    }
    Push-Location $source
    try {
        $buildArgs = @('tool','mygo','build','-platform','windows/amd64','-o',$OutDir)
        if (-not $WithInstaller) { $buildArgs += '-skip-installer' }
        & go @buildArgs
        if ($LASTEXITCODE -ne 0) { throw 'Windows build failed.' }
    } finally { Pop-Location }
    $succeeded = $true
    if ($managedOut) {
        $buildRoot = Join-Path $repo 'build.noindex'
        $oldReleases = Get-ChildItem -Path $buildRoot -Directory -Filter 'release-*' -ErrorAction SilentlyContinue |
            Where-Object { $_.FullName -ne $OutDir } |
            Sort-Object LastWriteTimeUtc -Descending |
            Select-Object -Skip ([Math]::Max(0, $KeepReleases - 1))
        foreach ($old in $oldReleases) {
            Remove-Item $old.FullName -Recurse -Force
        }
    }
    Write-Host "Source commit: $revision"
    Write-Host "Artifacts: $OutDir/windows-amd64"
} finally {
    $env:MYGO_UPDATER_PRIVATE_KEY = $previousSigningKey
    Remove-Item $work -Recurse -Force
    if (-not $succeeded -and $managedOut -and -not $outExisted -and (Test-Path $OutDir)) {
        Remove-Item $OutDir -Recurse -Force
    }
}
