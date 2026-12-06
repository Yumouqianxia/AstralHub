param(
    [switch]$MockUpdate
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $root 'src-tauri\target\debug\AstralHub.exe'
$sidecarDst = Join-Path $root 'src-tauri\target\debug\astralhub-console.exe'

# Refresh Go sidecar quickly (~2s) before launching debug desktop app
& powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'build-sidecar.ps1') -TargetTriple 'x86_64-pc-windows-gnu'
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

if ($MockUpdate) {
    $mockPath = Join-Path $env:TEMP 'astralhub-mock-release.json'
    $mock = @{
        tag_name = 'v1.0.5'
        name = '星枢 · AstralHub v1.0.5 (本地预览)'
        body = @"
## 星枢 · AstralHub v1.0.5 更新日志

### 界面与体验优化
- **更新日志 Markdown 渲染**：完整支持标题、无序/有序列表、**加粗**、*斜体*、`行内代码`、引用块与分割线。
- **弹窗按钮垂直居中修复**：修复「下载更新」与「立即安装更新」按钮文字偏上的对齐问题。
- **启动预检提示**：未开启游戏时在 `<50ms` 内直接提示，不再等待 20 秒超时。

> 这是一条来自本地模拟 JSON（`astralhub-mock-release.json`）的测试预览，用于验收热更新弹窗样式与排版效果。

---

### 验证清单
1. 点击底部「下载更新」观察按钮文字是否严格居中
2. 滚动此区域检查深色/亮色模式下的 Markdown 排版
"@
        draft = $false
        prerelease = $false
        published_at = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
        html_url = 'https://github.com/Yumouqianxia/AstralHub/releases/tag/v1.0.5'
        assets = @(
            @{
                name = 'AstralHub_1.0.5_x64-setup.exe'
                size = 91922157
                browser_download_url = 'https://github.com/Yumouqianxia/AstralHub/releases/download/v1.0.4/AstralHub_1.0.4_x64-setup.exe'
            }
        )
    } | ConvertTo-Json -Depth 5
    [IO.File]::WriteAllText($mockPath, $mock, (New-Object Text.UTF8Encoding $false))
    $env:ASTRALHUB_UPDATER_MOCK_JSON = $mockPath
    Write-Host "Enabled local mock release JSON: $mockPath (v1.0.5)"
} else {
    Remove-Item Env:ASTRALHUB_UPDATER_MOCK_JSON -ErrorAction SilentlyContinue
}

Start-Process -FilePath $exe -WorkingDirectory (Split-Path -Parent $exe)
Write-Host "Launched AstralHub dev window: $exe"
