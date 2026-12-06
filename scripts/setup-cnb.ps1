$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)

function Invoke-Git {
    param([Parameter(ValueFromRemainingArguments = $true)][string[]]$GitArgs)
    $prev = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        & git @GitArgs
        return $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $prev
    }
}

$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot
try {
    Write-Host '=== 星枢 · AstralHub 腾讯 CNB 一键配置与推送 ===' -ForegroundColor Cyan
    Write-Host ''

    $defaultOrg = 'Yumouqianxia'
    $defaultRepo = 'AstralHub'
    $remotes = @()
    $prev = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        $remotes = (& git remote) -split "`r?`n" | ForEach-Object { $_.Trim() } | Where-Object { $_ }
        if ($remotes -contains 'cnb') {
            $existingUrl = (& git remote get-url cnb)
            if ($LASTEXITCODE -eq 0 -and $existingUrl -match '^https://cnb\.cool/([^/]+)/([^/.]+?)(?:\.git)?$') {
                $defaultOrg = $Matches[1]
                $defaultRepo = $Matches[2]
            }
        }
    } finally {
        $ErrorActionPreference = $prev
    }

    $orgInput = (Read-Host "请输入你的 CNB 组织名（回车默认：$defaultOrg）").Trim()
    $org = if ($orgInput) { $orgInput } else { $defaultOrg }
    if (-not $org) {
        throw '组织名不能为空。'
    }

    $repoInput = (Read-Host "请输入仓库名（回车默认：$defaultRepo）").Trim()
    $repoName = if ($repoInput) { $repoInput } else { $defaultRepo }

    $sec = Read-Host '请粘贴你的 CNB 访问令牌 (Token) 后回车（输入不会显示）' -AsSecureString
    $bstr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($sec)
    try {
        $token = [Runtime.InteropServices.Marshal]::PtrToStringAuto($bstr).Trim()
    } finally {
        [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($bstr)
    }
    if (-not $token) {
        throw '访问令牌不能为空。'
    }

    $headers = @{
        Authorization = "Bearer $token"
        Accept        = 'application/json'
    }

    Write-Host ''
    Write-Host "[1/4] 检查/创建 CNB 公开仓库 $org/$repoName ..." -ForegroundColor Yellow
    $createBody = @{
        name        = $repoName
        description = '星枢 · AstralHub'
        visibility  = 'public'
    } | ConvertTo-Json -Compress
    $createBytes = [Text.Encoding]::UTF8.GetBytes($createBody)

    try {
        $null = Invoke-RestMethod -Method Post `
            -Uri "https://api.cnb.cool/$org/-/repos" `
            -Headers $headers `
            -ContentType 'application/json; charset=utf-8' `
            -Body $createBytes
        Write-Host "  已自动创建公开仓库：https://cnb.cool/$org/$repoName" -ForegroundColor Green
    } catch {
        $statusCode = 0
        if ($_.Exception.Response) {
            $statusCode = [int]$_.Exception.Response.StatusCode
        }
        $errDetail = if ($_.ErrorDetails) { $_.ErrorDetails.Message } else { $_.Exception.Message }
        if ($statusCode -eq 409 -or $errDetail -match 'exist|存在|already') {
            Write-Host "  仓库 $org/$repoName 已存在，将直接复用。" -ForegroundColor Green
        } else {
            Write-Host "  自动建仓返回状态 $statusCode（若已在网页建好可忽略）：$errDetail" -ForegroundColor DarkYellow
        }
    }

    Write-Host '[2/4] 写入 Windows Git 凭据管理器（不会明文保存进 .git/config）...' -ForegroundColor Yellow
    $credInput = "protocol=https`nhost=cnb.cool`nusername=cnb`npassword=$token`n`n"
    $prev = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        $credInput | & git credential approve
        $credExit = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $prev
    }
    if ($credExit -ne 0) {
        throw '写入 Git 凭据管理器失败。'
    }
    Write-Host '  凭据已安全保存。' -ForegroundColor Green

    Write-Host '[3/4] 配置 Git 远程仓库 cnb ...' -ForegroundColor Yellow
    $remoteUrl = "https://cnb.cool/$org/$repoName.git"
    if ($remotes -contains 'cnb') {
        $rc = Invoke-Git remote set-url cnb $remoteUrl
    } else {
        $rc = Invoke-Git remote add cnb $remoteUrl
    }
    if ($rc -ne 0) {
        throw '配置 cnb 远程仓库失败。'
    }
    Write-Host "  已绑定 cnb -> $remoteUrl" -ForegroundColor Green

    Write-Host '[4/4] 推送 main 分支与全部标签（含 v1.0.6）到腾讯 CNB ...' -ForegroundColor Yellow
    $pushExit = Invoke-Git push cnb main --tags
    if ($pushExit -ne 0) {
        throw '推送到 CNB 失败，请检查上方报错（确认组织名存在且 Token 具备仓库写入权限）。'
    }

    Write-Host ''
    Write-Host "全部完成！仓库地址：https://cnb.cool/$org/$repoName" -ForegroundColor Green
} finally {
    Remove-Variable token, sec, credInput, headers -ErrorAction SilentlyContinue
    Pop-Location
}
