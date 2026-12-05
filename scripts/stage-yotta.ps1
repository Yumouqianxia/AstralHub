param(
    [string]$SourceDir = ""
)
$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
$target = Join-Path $root 'src-tauri\resources\yotta'

if (-not $SourceDir) {
    $candidates = @(
        (Join-Path (Split-Path -Parent $root) 'Yotta-Custom'),
        (Join-Path (Split-Path -Parent $root) 'Yotta-4.0.0-alpha.7\Yotta'),
        (Join-Path $root 'yotta')
    )
    foreach ($cand in $candidates) {
        if (Test-Path (Join-Path $cand 'Yotta.CLI.exe')) {
            $SourceDir = $cand
            break
        }
    }
}

if (-not $SourceDir -or -not (Test-Path (Join-Path $SourceDir 'Yotta.CLI.exe'))) {
    throw "Cannot locate clean Yotta runtime directory (missing Yotta.CLI.exe). Pass -SourceDir explicitly."
}

$requiredFiles = @(
    'Yotta.exe',
    'Yotta.CLI.exe',
    'capture_wgc.dll',
    'Yotta.ScriptWorker.exe',
    'Yotta.WasmPluginRunner.exe',
    'LICENSE',
    'THIRD_PARTY_NOTICES.txt'
)

foreach ($f in $requiredFiles) {
    $p = Join-Path $SourceDir $f
    if (-not (Test-Path -LiteralPath $p)) {
        throw "Required Yotta file missing: $p"
    }
}

if (Test-Path -LiteralPath $target) {
    Remove-Item -LiteralPath $target -Recurse -Force
}
$null = New-Item -ItemType Directory -Force -Path $target

foreach ($f in $requiredFiles) {
    Copy-Item -LiteralPath (Join-Path $SourceDir $f) -Destination (Join-Path $target $f) -Force
}

$platformSrc = Join-Path $SourceDir 'platform-tools'
if (Test-Path -LiteralPath $platformSrc) {
    $platformDst = Join-Path $target 'platform-tools'
    $null = New-Item -ItemType Directory -Force -Path $platformDst
    Get-ChildItem -LiteralPath $platformSrc -File | ForEach-Object {
        Copy-Item -LiteralPath $_.FullName -Destination (Join-Path $platformDst $_.Name) -Force
    }
}

Write-Host "Staged clean Yotta runtime from $SourceDir -> $target"
