param(
    [string]$TargetTriple = ""
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$config = Get-Content -Raw -Encoding UTF8 -LiteralPath "$root/src-tauri/tauri.conf.json" | ConvertFrom-Json

if (-not $TargetTriple) {
    if ($env:TAURI_ENV_TARGET_TRIPLE) {
        $TargetTriple = $env:TAURI_ENV_TARGET_TRIPLE.Trim()
    } else {
        $rustc = Get-Command rustc -ErrorAction SilentlyContinue
        if ($rustc) {
            $hostLine = (& rustc -vV 2>$null | Select-String '^host:\s*(.+)$')
            if ($hostLine) {
                $TargetTriple = $hostLine.Matches[0].Groups[1].Value.Trim()
            }
        }
    }
}
if (-not $TargetTriple) {
    $TargetTriple = 'x86_64-pc-windows-gnu'
}

$updateRepo = ""
$cnbBaseUrl = ""
$releasePubKeys = ""
$releaseCfgPath = Join-Path $root 'release.config.json'
if (Test-Path -LiteralPath $releaseCfgPath) {
    $releaseCfg = Get-Content -Raw -Encoding UTF8 -LiteralPath $releaseCfgPath | ConvertFrom-Json
    if ($releaseCfg.githubRepo) { $updateRepo = [string]$releaseCfg.githubRepo }
    if ($releaseCfg.cnbReleaseBaseUrl) { $cnbBaseUrl = [string]$releaseCfg.cnbReleaseBaseUrl }
    if ($releaseCfg.releasePublicKeys) {
        if ($releaseCfg.releasePublicKeys -is [System.Array]) {
            $releasePubKeys = ($releaseCfg.releasePublicKeys | ForEach-Object { [string]$_ }) -join ','
        } else {
            $releasePubKeys = [string]$releaseCfg.releasePublicKeys
        }
    }
}

$ldflags = "-s -w -X main.version=$($config.version)"
if ($updateRepo) { $ldflags += " -X main.officialUpdateRepo=$updateRepo" }
if ($cnbBaseUrl) { $ldflags += " -X main.officialCNBReleaseBaseURL=$cnbBaseUrl" }
if ($releasePubKeys) { $ldflags += " -X main.officialReleasePubKeys=$releasePubKeys" }

$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
$env:CGO_ENABLED = '0'
Push-Location $root
try {
    if ($env:ASTRALHUB_SKIP_UI_BUILD -ne '1') {
        $uiDir = Join-Path $root 'ui'
        $uiPkg = Join-Path $uiDir 'package.json'
        if (-not (Test-Path -LiteralPath $uiPkg)) {
            throw "Missing Vue console UI manifest: $uiPkg"
        }
        Push-Location $uiDir
        try {
            & pnpm install --frozen-lockfile
            if ($LASTEXITCODE -ne 0) { throw 'AstralHub UI pnpm install failed' }
            & pnpm build
            if ($LASTEXITCODE -ne 0) { throw 'AstralHub UI build failed' }
        } finally {
            Pop-Location
        }
    }

    $null = New-Item -ItemType Directory -Force -Path 'src-tauri/binaries'
    $outPath = "src-tauri/binaries/astralhub-console-$TargetTriple.exe"
    & go build -trimpath "-ldflags=$ldflags" -o $outPath ./cmd/astralhub-console
    if ($LASTEXITCODE -ne 0) { throw 'AstralHub console build failed' }
    Write-Host "Built sidecar: $outPath (v$($config.version))"
} finally {
    Pop-Location
}
