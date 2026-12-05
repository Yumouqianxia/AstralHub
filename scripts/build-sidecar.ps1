$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$config = Get-Content -Raw -LiteralPath "$root/src-tauri/tauri.conf.json" | ConvertFrom-Json

$updateRepo = ""
$updateMirror = ""
$releaseCfgPath = Join-Path $root 'release.config.json'
if (Test-Path -LiteralPath $releaseCfgPath) {
    $releaseCfg = Get-Content -Raw -LiteralPath $releaseCfgPath | ConvertFrom-Json
    if ($releaseCfg.githubRepo) { $updateRepo = [string]$releaseCfg.githubRepo }
    if ($releaseCfg.mirrorUrl) { $updateMirror = [string]$releaseCfg.mirrorUrl }
}

$ldflags = "-s -w -X main.version=$($config.version)"
if ($updateRepo) { $ldflags += " -X main.defaultUpdateRepo=$updateRepo" }
if ($updateMirror) { $ldflags += " -X main.defaultUpdateMirror=$updateMirror" }

$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
$env:CGO_ENABLED = '0'
Push-Location $root
try {
    $null = New-Item -ItemType Directory -Force -Path 'src-tauri/binaries'
    & go build -trimpath "-ldflags=$ldflags" -o 'src-tauri/binaries/astralhub-console-x86_64-pc-windows-gnu.exe' ./cmd/astralhub-console
    if ($LASTEXITCODE -ne 0) { throw 'AstralHub console build failed' }
} finally {
    Pop-Location
}
