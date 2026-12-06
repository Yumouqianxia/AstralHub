param(
    [string]$ToolRoot,
    [string]$YottaSourceDir,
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
Push-Location (Split-Path -Parent $PSScriptRoot)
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
} finally {
    Pop-Location
}

