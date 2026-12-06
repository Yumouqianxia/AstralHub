param(
    [string]$Tag = 'v1.0.6',
    [string]$CNBRepo = 'Yumouqianxia/AstralHub',
    [string]$GitHubRepo = 'Yumouqianxia/AstralHub',
    [switch]$SetGitHubSecret
)

$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)

$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot
try {
    Write-Host "=== 一键同步 GitHub Release ($Tag) 到腾讯 CNB ($CNBRepo) ===" -ForegroundColor Cyan

    # 1. Try reading CNB token from env or Windows Git Credential Manager
    $token = $env:CNB_TOKEN
    if (-not $token) {
        $prev = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        try {
            $credOut = "protocol=https`nhost=cnb.cool`nusername=cnb`n`n" | & git credential fill 2>$null
            if ($LASTEXITCODE -eq 0 -and $credOut) {
                foreach ($line in ($credOut -split "`r?`n")) {
                    if ($line -match '^password=(.+)$') {
                        $token = $Matches[1].Trim()
                        break
                    }
                }
            }
        } finally {
            $ErrorActionPreference = $prev
        }
    }
    if (-not $token) {
        $sec = Read-Host '未从凭据管理器读到 CNB Token，请粘贴后回车（输入不会显示）' -AsSecureString
        $bstr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($sec)
        try {
            $token = [Runtime.InteropServices.Marshal]::PtrToStringAuto($bstr).Trim()
        } finally {
            [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($bstr)
        }
    }
    if (-not $token) { throw 'CNB Token 不能为空。' }

    if ($SetGitHubSecret) {
        Write-Host '[0/4] 写入 GitHub Actions Secret: CNB_TOKEN ...' -ForegroundColor Yellow
        $token | & gh secret set CNB_TOKEN --repo $GitHubRepo
        if ($LASTEXITCODE -ne 0) { throw '设置 GitHub Secret CNB_TOKEN 失败。' }
        Write-Host '  已写入 GitHub Secret CNB_TOKEN，以后推送新 Tag 将自动双端发布！' -ForegroundColor Green
    }

    $tmpDir = Join-Path $env:TEMP ("astralhub-cnb-sync-" + $Tag)
    if (Test-Path -LiteralPath $tmpDir) { Remove-Item -LiteralPath $tmpDir -Recurse -Force }
    New-Item -ItemType Directory -Force -Path $tmpDir | Out-Null

    Write-Host "[1/4] 从 GitHub Release ($Tag) 下载已签名安装包与校验文件..." -ForegroundColor Yellow
    $metaJson = & gh release view $Tag --repo $GitHubRepo --json name,body,isPrerelease
    if ($LASTEXITCODE -ne 0) { throw "读取 GitHub Release $Tag 失败。" }
    $meta = $metaJson | ConvertFrom-Json
    $notesPath = Join-Path $tmpDir 'notes.md'
    [IO.File]::WriteAllText($notesPath, [string]$meta.body, [Text.UTF8Encoding]::new($false))

    & gh release download $Tag --repo $GitHubRepo --dir $tmpDir
    if ($LASTEXITCODE -ne 0) { throw "下载 GitHub Release $Tag 附件失败。" }
    $assets = Get-ChildItem -LiteralPath $tmpDir -File | Where-Object { $_.Name -ne 'notes.md' } | Select-Object -ExpandProperty FullName
    if (-not $assets -or $assets.Count -eq 0) { throw "未在 $Tag 中找到任何附件。" }

    Write-Host "[2/4] 推送到腾讯 CNB Release ($Tag) 并更新匿名清单 latest-meta/latest.json ..." -ForegroundColor Yellow
    $env:CNB_TOKEN = $token
    $syncArgs = @(
        'run', './cmd/astralhub-cnb-sync',
        '-repo', $CNBRepo,
        '-tag', $Tag,
        '-name', ([string]$meta.name),
        '-notes-file', $notesPath,
        '-target', 'main'
    )
    if ($meta.isPrerelease) { $syncArgs += '-prerelease=true' }
    $syncArgs += $assets
    & go @syncArgs
    if ($LASTEXITCODE -ne 0) { throw '同步到 CNB Release 失败。' }

    Write-Host '[3/4] 验证 CNB 匿名国内高速更新清单可直连访问...' -ForegroundColor Yellow
    $manifestUrl = "https://cnb.cool/$CNBRepo/-/releases/download/latest-meta/latest.json"
    $resp = Invoke-WebRequest -Uri $manifestUrl -TimeoutSec 15 -UseBasicParsing
    if ($resp.StatusCode -ne 200) { throw "验证失败：HTTP $($resp.StatusCode)" }
    Write-Host "  匿名验证通过（HTTP 200）：$manifestUrl" -ForegroundColor Green

    Write-Host "[4/4] 清理临时目录..." -ForegroundColor Yellow
    Remove-Item -LiteralPath $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
    Write-Host ''
    Write-Host "同步完成！CNB Release 地址：https://cnb.cool/$CNBRepo/-/releases/tag/$Tag" -ForegroundColor Green
} finally {
    Remove-Item Env:CNB_TOKEN -ErrorAction SilentlyContinue
    Remove-Variable token, sec -ErrorAction SilentlyContinue
    Pop-Location
}
