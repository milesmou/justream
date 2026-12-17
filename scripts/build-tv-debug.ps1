#Requires -Version 7.0
[CmdletBinding()]
param(
    [switch]$Test,
    [switch]$Offline,
    [switch]$Install,
    [string]$Serial
)

$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot
$android = Join-Path $repo 'tv/android'
$sdk = $env:ANDROID_HOME ?? $env:ANDROID_SDK_ROOT
if (!$sdk) { throw 'Set ANDROID_HOME to your Android SDK directory.' }
$tools = Get-ChildItem -Directory -LiteralPath (Join-Path $sdk 'build-tools') |
    Where-Object { $_.Name -match '^\d+\.\d+\.\d+$' -and (Test-Path -LiteralPath (Join-Path $_ 'apksigner.bat')) } |
    Sort-Object { [version]$_.Name } -Descending | Select-Object -First 1
if (!$tools) { throw 'Install Android SDK Build Tools with apksigner.' }
$revision = git -C $repo rev-parse --short HEAD
if ($LASTEXITCODE) { throw 'Run from a Git checkout.' }
if (git -C $repo status --porcelain) { $revision += '-dirty' }

$gradleArgs = @('--console=plain', '-PusePrebuiltTvCore=false', '-Papi22=false')
if ($Offline) { $gradleArgs += '--offline' }
if ($Test) { $gradleArgs += ':app:testDebugUnitTest' }
$gradleArgs += ':app:assembleDebug'
& (Join-Path $android 'gradlew.bat') -p $android @gradleArgs
if ($LASTEXITCODE) { throw 'Gradle build failed.' }

$build = Join-Path $android 'app/build'
$dir = Join-Path $build 'outputs/apk/debug'
$meta = (Get-Content -Raw -LiteralPath (Join-Path $dir 'output-metadata.json') | ConvertFrom-Json).elements[0]
$apk = Join-Path $dir $meta.outputFile
& (Join-Path $tools.FullName 'apksigner.bat') verify --verbose $apk | Select-String '^Verified using'
if ($LASTEXITCODE) { throw 'APK signature verification failed.' }

$libs = @(
    'arm64-v8a/libmydouyin_core.so',
    'x86_64/libmydouyin_core.so'
)
$zip = [IO.Compression.ZipFile]::OpenRead($apk)
try {
    if ($zip.Entries.FullName | Where-Object { $_ -match '^lib/(?!arm64-v8a/|x86_64/)' }) { throw 'Unexpected ABI in APK.' }
    foreach ($lib in $libs) {
        $coreHash = (Get-FileHash -LiteralPath (Join-Path $build "generated/tvCore/$lib")).Hash
        $entry = $zip.GetEntry("lib/$lib")
        if (!$entry) { throw "Missing Go core: $lib" }
        $stream = $entry.Open()
        try {
            if ((Get-FileHash -InputStream $stream).Hash -ne $coreHash) { throw "Packaged Go core differs from build output: $lib" }
        } finally { $stream.Dispose() }
    }
} finally { $zip.Dispose() }

$out = New-Item -Force -ItemType Directory -Path (Join-Path $repo 'build.noindex/android-tv')
$dest = Join-Path $out.FullName "justream-tv-$($meta.versionName)-$revision-arm64-v8a-x86_64-debug.apk"
Copy-Item -LiteralPath $apk -Destination $dest
Write-Host "Verified $dest"
if ($Install) {
    $adb = Join-Path $sdk 'platform-tools/adb.exe'
    $target = @()
    if ($Serial) { $target = @('-s', $Serial) }
    & $adb @target install -r $dest
    if ($LASTEXITCODE) { throw 'ADB install failed. Existing app data was not cleared.' }
}
