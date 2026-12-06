$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $root 'src-tauri\target\debug\AstralHub.exe'
$sidecarDst = Join-Path $root 'src-tauri\target\debug\astralhub-console.exe'

# Refresh Go sidecar quickly (~2s) before launching debug desktop app
& powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'build-sidecar.ps1')
if ($LASTEXITCODE -ne 0) { throw 'build-sidecar failed' }

$builtSidecar = Join-Path $root 'src-tauri\binaries\astralhub-console-x86_64-pc-windows-gnu.exe'
if (Test-Path -LiteralPath $builtSidecar) {
    Copy-Item -LiteralPath $builtSidecar -Destination $sidecarDst -Force
}

if (-not (Test-Path -LiteralPath $exe)) {
    throw "Debug AstralHub.exe not found at $exe. Run tauri dev once to build it."
}

$env:ASTRALHUB_YOTTA_CLI = Join-Path $root 'src-tauri\resources\yotta\Yotta.CLI.exe'
$env:ASTRALHUB_BUNDLED_PLUGINS_DIR = Join-Path $root 'src-tauri\resources\plugins'
Start-Process -FilePath $exe -WorkingDirectory (Split-Path -Parent $exe)
Write-Host "Launched AstralHub dev window: $exe"
