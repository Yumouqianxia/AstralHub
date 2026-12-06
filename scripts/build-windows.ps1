param(
    [string]$ToolRoot,
    [string]$YottaSourceDir,
    [string]$SigningKeyPath,
    [switch]$Debug,
    [switch]$NoBundle
)
$ErrorActionPreference = 'Stop'
if ($ToolRoot) {
    $ToolRoot = (Resolve-Path -LiteralPath $ToolRoot).Path
    $env:CARGO_HOME = Join-Path $ToolRoot 'cargo'
    $env:RUSTUP_HOME = Join-Path $ToolRoot 'rustup'
    $env:PATH = "$(Join-Path $ToolRoot 'w64devkit/bin');$(Join-Path $env:CARGO_HOME 'bin');$env:PATH"
}
$env:CARGO_TARGET_X86_64_PC_WINDOWS_GNU_LINKER = 'gcc.exe'
$env:CC = 'gcc.exe'
$env:RUSTFLAGS = '-C link-self-contained=yes'
$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot
try {
    $stageArgs = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', (Join-Path $PSScriptRoot 'stage-yotta.ps1'))
    if ($YottaSourceDir) { $stageArgs += @('-SourceDir', $YottaSourceDir) }
    & powershell @stageArgs
    if ($LASTEXITCODE -ne 0) { throw 'stage-yotta failed' }
    $pluginStageArgs = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', (Join-Path $PSScriptRoot 'stage-plugins.ps1'))
    & powershell @pluginStageArgs
    if ($LASTEXITCODE -ne 0) { throw 'stage-plugins failed' }
    & pnpm install --frozen-lockfile
    if ($LASTEXITCODE -ne 0) { throw 'pnpm install failed' }
    $arguments = @('exec', 'tauri', 'build')
    if ($Debug) { $arguments += '--debug' }
    if ($NoBundle) { $arguments += '--no-bundle' }
    & pnpm @arguments
    if ($LASTEXITCODE -ne 0) { throw 'Tauri build failed' }

    # Auto-generate SHA256SUMS.txt + Ed25519 signature (SHA256SUMS.txt.sig) for release bundles
    if (-not $NoBundle -and -not $Debug) {
        $tauriCfg = Get-Content -Raw -Encoding UTF8 -LiteralPath (Join-Path $repoRoot 'src-tauri/tauri.conf.json') | ConvertFrom-Json
        $nsisDir = Join-Path $repoRoot 'src-tauri/target/release/bundle/nsis'
        $setupExe = Join-Path $nsisDir "AstralHub_$($tauriCfg.version)_x64-setup.exe"
        if (Test-Path -LiteralPath $setupExe) {
            $keyToUse = $SigningKeyPath
            if (-not $keyToUse) {
                $defaultKey = Join-Path (Split-Path -Parent $repoRoot) 'astralhub-release-publisher.key'
                if (Test-Path -LiteralPath $defaultKey) {
                    $keyToUse = $defaultKey
                }
            }
            if ($keyToUse -or $env:ASTRALHUB_RELEASE_SIGNING_KEY) {
                $signArgs = @('run', './cmd/astralhub-release-sign', 'sign', '-in', $setupExe, '-out-dir', $nsisDir)
                if ($keyToUse) { $signArgs += @('-key', $keyToUse) }
                & go @signArgs
                if ($LASTEXITCODE -ne 0) { throw 'Release Ed25519 signing failed' }
            } else {
                Write-Warning "No release signing key found (set -SigningKeyPath or ASTRALHUB_RELEASE_SIGNING_KEY). Skipping SHA256SUMS.txt.sig generation."
            }
        }
    }
} finally {
    Pop-Location
}
