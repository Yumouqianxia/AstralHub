param(
    [string]$PPOCRPath = ""
)
$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
$targetDir = Join-Path $root 'src-tauri\resources\plugins'

if (-not $PPOCRPath) {
    $searchDirs = @(
        (Join-Path (Split-Path -Parent $root) 'yotta-ppocr-plugin\dist'),
        (Split-Path -Parent $root)
    )
    foreach ($dir in $searchDirs) {
        if (Test-Path -LiteralPath $dir) {
            $match = Get-ChildItem -LiteralPath $dir -Filter 'ppocr-*-windows-amd64.ynp' -File |
                Sort-Object {
                    if ($_.Name -match '^ppocr-(\d+\.\d+\.\d+)') { [version]$Matches[1] } else { [version]'0.0.0' }
                } -Descending |
                Select-Object -First 1
            if ($match) {
                $PPOCRPath = $match.FullName
                break
            }
        }
    }
}

if (-not $PPOCRPath -or -not (Test-Path -LiteralPath $PPOCRPath -PathType Leaf)) {
    throw "Cannot locate built-in PP-OCRv6 plugin package (ppocr-*-windows-amd64.ynp). Pass -PPOCRPath explicitly."
}

if (Test-Path -LiteralPath $targetDir) {
    Remove-Item -LiteralPath $targetDir -Recurse -Force
}
$null = New-Item -ItemType Directory -Force -Path $targetDir

$destFile = Join-Path $targetDir (Split-Path -Leaf $PPOCRPath)
Copy-Item -LiteralPath $PPOCRPath -Destination $destFile -Force

$sizeMB = [Math]::Round((Get-Item -LiteralPath $destFile).Length / 1MB, 2)
Write-Host "Staged built-in PP-OCRv6 plugin: $PPOCRPath -> $destFile ($sizeMB MB)"
