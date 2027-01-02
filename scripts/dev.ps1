#!/usr/bin/env pwsh
# CobShortLink 本地调试启动脚本（优先 PowerShell 7 / pwsh，Windows 可直接运行）。
# app 模式：复用/构建 web/dist 后在前台运行 Go 服务（默认 :8080 / :8081）。
# dev 模式：后台启动 Go 服务，前台运行 Vite 开发服务器（http://localhost:5173）。

[CmdletBinding()]
param(
    [ValidateSet('app', 'dev')]
    [string]$Mode = 'app',

    [switch]$RebuildWeb,

    [string]$Version = 'local',

    [string]$AdminUser = 'admin',

    [string]$AdminPassword = 'devpassword123',

    [string]$AdminAddr = ':8080',

    [string]$ShortAddr = ':8081',

    [string]$PublicBaseUrl = 'http://127.0.0.1:8080',

    [string]$AdminPath = '/web',

    [switch]$NoOpen
)

$ErrorActionPreference = 'Stop'

$RepoRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$WebDir = Join-Path $RepoRoot 'web'
$DistIndex = Join-Path (Join-Path $WebDir 'dist') 'index.html'
$DevDir = Join-Path $RepoRoot 'dev'
$DevMasterKeyFile = Join-Path $DevDir '.master-key'
$ConfigRel = './dev/config.json'
$DataRel = './dev/data'
$DevLogDir = Join-Path ([System.IO.Path]::GetTempPath()) 'cob-short-link-dev-logs'
$DevServerOutLog = Join-Path $DevLogDir 'go-server.out.log'
$DevServerErrLog = Join-Path $DevLogDir 'go-server.err.log'

function Write-Step {
    param([string]$Message)
    Write-Host "[CobShortLink] $Message" -ForegroundColor Cyan
}

function Write-Banner {
    param(
        [string]$Title,
        [string[]]$Lines
    )
    Write-Host ''
    Write-Host "========== $Title ==========" -ForegroundColor Green
    foreach ($line in $Lines) {
        Write-Host "  $line"
    }
    Write-Host ''
}

function Get-RequiredCommand {
    param(
        [string]$Name,
        [string]$Hint
    )
    $command = Get-Command $Name -ErrorAction SilentlyContinue
    if ($null -eq $command) {
        throw "未找到命令 '$Name'。$Hint"
    }
    return $command.Source
}

function Import-LegacyDevMasterKey {
    param(
        [string]$ConfigFile,
        [string]$KeyFile
    )
    $envKeySet = -not [string]::IsNullOrWhiteSpace($env:COB_SHORT_LINK_MASTER_KEY)
    $configHasKey = $false
    if (Test-Path -LiteralPath $ConfigFile -PathType Leaf) {
        $rawConfig = Get-Content -LiteralPath $ConfigFile -Raw -Encoding UTF8
        if (-not [string]::IsNullOrWhiteSpace($rawConfig)) {
            try {
                $doc = $rawConfig | ConvertFrom-Json
                if ($null -ne $doc -and ($doc.PSObject.Properties.Name -contains 'masterKey')) {
                    if (-not [string]::IsNullOrWhiteSpace([string]$doc.masterKey)) {
                        $configHasKey = $true
                    }
                }
            } catch {
                # 配置文件不是合法 JSON 时交给应用报错，脚本不覆盖。
                return
            }
        }
    }
    if ($configHasKey) {
        if ($envKeySet) {
            Write-Step 'dev/config.json 已有 masterKey，将以配置文件为准；环境变量不同时应用会告警并忽略'
        }
        return
    }
    $legacyKey = ''
    if (Test-Path -LiteralPath $KeyFile -PathType Leaf) {
        $legacyKey = (Get-Content -LiteralPath $KeyFile -Raw -Encoding UTF8).Trim()
    }
    if ([string]::IsNullOrWhiteSpace($legacyKey)) {
        if ($envKeySet) {
            Write-Step 'dev/config.json 缺失 masterKey，将由应用使用环境变量 COB_SHORT_LINK_MASTER_KEY 并写回配置'
        } else {
            Write-Step '未检测到主密钥，将由应用自动生成并写入 dev/config.json（请妥善备份，不要提交）'
        }
        return
    }
    New-Item -ItemType Directory -Path (Split-Path -Parent $ConfigFile) -Force | Out-Null
    $doc = $null
    $rawConfig = ''
    if (Test-Path -LiteralPath $ConfigFile -PathType Leaf) {
        $rawConfig = Get-Content -LiteralPath $ConfigFile -Raw -Encoding UTF8
    }
    if (-not [string]::IsNullOrWhiteSpace($rawConfig)) {
        $doc = $rawConfig | ConvertFrom-Json
    }
    if ($null -eq $doc) {
        $doc = [pscustomobject]@{}
    }
    if ($doc.PSObject.Properties.Name -contains 'masterKey') {
        $doc.masterKey = $legacyKey
    } else {
        $doc | Add-Member -NotePropertyName 'masterKey' -NotePropertyValue $legacyKey
    }
    $json = $doc | ConvertTo-Json -Depth 100
    [System.IO.File]::WriteAllText($ConfigFile, $json + [Environment]::NewLine, (New-Object System.Text.UTF8Encoding($false)))
    Write-Step "已从旧 $KeyFile 导入主密钥到 dev/config.json（dev/ 已忽略，请勿提交；确认后可删除旧 .master-key）"
}

function Get-NpmSource {
    $command = Get-Command 'npm.cmd' -ErrorAction SilentlyContinue
    if ($null -eq $command) {
        $command = Get-Command 'npm' -ErrorAction SilentlyContinue
    }
    if ($null -eq $command) {
        throw "未找到 npm。请安装 Node.js 22.18+ 或 24.11+ 并确保 npm 在 PATH 中。"
    }
    return $command.Source
}

function Get-LocalHttpUrl {
    param(
        [string]$Address,
        [string]$Path = ''
    )
    $hostName = 'localhost'
    $port = '8080'
    if ($Address -match '^(.*):(\d+)$') {
        $hostPart = $Matches[1]
        $port = $Matches[2]
        if (-not [string]::IsNullOrWhiteSpace($hostPart)) {
            $trimmed = $hostPart.Trim('[', ']')
            if ($trimmed -ne '0.0.0.0' -and $trimmed -ne '::' -and $trimmed -ne '') {
                $hostName = $trimmed
            }
        }
    }
    $normalizedPath = ''
    if (-not [string]::IsNullOrWhiteSpace($Path)) {
        $normalizedPath = '/' + $Path.Trim().Trim('/')
    }
    return "http://${hostName}:${port}${normalizedPath}"
}

function Invoke-Npm {
    param(
        [Parameter(Mandatory = $true)]
        [string]$NpmPath,
        [string[]]$Arguments
    )
    Write-Step ("在 web/ 执行: npm " + ($Arguments -join ' '))
    Push-Location -LiteralPath $WebDir
    try {
        & $NpmPath @Arguments
        $code = $LASTEXITCODE
    } finally {
        Pop-Location
    }
    if ($code -ne 0) {
        throw "npm $($Arguments -join ' ') 失败，退出码 $code"
    }
}

function Ensure-WebAssets {
    param(
        [string]$NpmPath,
        [string]$ModeName
    )
    $hasDist = Test-Path -LiteralPath $DistIndex -PathType Leaf
    $nodeModules = Join-Path $WebDir 'node_modules'
    $hasModules = Test-Path -LiteralPath $nodeModules -PathType Container

    # dev 模式需要 node_modules 才能启动 Vite；即使复用 dist 也要补装依赖。
    $needBuild = $RebuildWeb.IsPresent -or (-not $hasDist)
    $needModules = (-not $hasModules) -or ($ModeName -eq 'dev' -and -not $hasModules)

    if (-not $needBuild -and -not $needModules) {
        Write-Step '检测到已有 web/dist/index.html，跳过前端构建（需要重建请加 -RebuildWeb）'
        return
    }

    if ($RebuildWeb.IsPresent -and $hasDist) {
        Write-Step '已指定 -RebuildWeb，将重新构建前端资源'
    } elseif (-not $hasDist) {
        Write-Step '未找到 web/dist/index.html，自动构建前端资源'
    }

    if (-not $hasModules) {
        Write-Step '未找到 web/node_modules，先执行 npm ci'
        Invoke-Npm -NpmPath $NpmPath -Arguments @('ci', '--no-audit', '--no-fund')
    }

    if ($needBuild) {
        Invoke-Npm -NpmPath $NpmPath -Arguments @('run', 'build')
        if (-not (Test-Path -LiteralPath $DistIndex -PathType Leaf)) {
            throw '前端构建完成，但未找到 web/dist/index.html'
        }
        Write-Step '前端构建完成，web/dist 已更新'
    }
}

function ConvertTo-ProcessArgument {
    param([string]$Argument)
    if ($Argument -notmatch '[\s"]') {
        return $Argument
    }
    # Windows 命令行参数包含空白或引号时使用双引号包裹并转义内部引号。
    return '"' + ($Argument -replace '"', '\"') + '"'
}

function Start-GoServerProcess {
    param(
        [string]$GoPath,
        [string[]]$Arguments
    )
    New-Item -ItemType Directory -Path $DevLogDir -Force | Out-Null
    Remove-Item -LiteralPath $DevServerOutLog -Force -ErrorAction SilentlyContinue
    Remove-Item -LiteralPath $DevServerErrLog -Force -ErrorAction SilentlyContinue
    $argumentString = ($Arguments | ForEach-Object { ConvertTo-ProcessArgument -Argument $_ }) -join ' '
    $startParams = @{
        FilePath               = $GoPath
        ArgumentList           = $argumentString
        WorkingDirectory       = $RepoRoot
        PassThru               = $true
        RedirectStandardOutput = $DevServerOutLog
        RedirectStandardError  = $DevServerErrLog
    }
    if ($env:OS -eq 'Windows_NT') {
        $startParams['WindowStyle'] = 'Hidden'
    }
    return Start-Process @startParams
}

function Wait-GoServerReady {
    param(
        [System.Diagnostics.Process]$Process,
        [string]$HealthUrl
    )
    Write-Step '等待 Go 服务就绪...'
    $deadline = (Get-Date).AddSeconds(90)
    while ((Get-Date) -lt $deadline) {
        if ($Process.HasExited) {
            throw "Go 服务提前退出（退出码 $($Process.ExitCode)），请查看日志：$DevServerErrLog"
        }
        try {
            $response = Invoke-WebRequest -UseBasicParsing -Uri $HealthUrl -TimeoutSec 1
            if ($response.StatusCode -eq 200) {
                return
            }
        } catch {
            # 服务尚未开始监听，继续等待。
        }
        Start-Sleep -Milliseconds 300
    }
    throw "等待 Go 服务就绪超时：$HealthUrl"
}

function Stop-ProcessTree {
    param([System.Diagnostics.Process]$Process)
    if ($null -eq $Process) {
        return
    }
    try {
        if ($Process.HasExited) {
            return
        }
        if ($env:OS -eq 'Windows_NT') {
            # go run 会编译并启动子进程，使用 taskkill /T 终止整棵进程树，避免端口残留。
            & taskkill.exe /PID $Process.Id /T /F 2>$null | Out-Null
        } else {
            Stop-Process -Id $Process.Id -Force -ErrorAction SilentlyContinue
        }
        [void]$Process.WaitForExit(5000)
        if (-not $Process.HasExited) {
            Stop-Process -Id $Process.Id -Force -ErrorAction SilentlyContinue
        }
    } catch {
        # 清理阶段的异常不再覆盖主流程退出码。
    }
}

function Start-BrowserWhenReady {
    param(
        [string]$Url,
        [string]$HealthUrl
    )
    if ($NoOpen) {
        return $null
    }
    try {
        return Start-Job -ScriptBlock {
            param($TargetUrl, $ProbeUrl)
            for ($i = 0; $i -lt 90; $i++) {
                try {
                    $response = Invoke-WebRequest -UseBasicParsing -Uri $ProbeUrl -TimeoutSec 1
                    if ($response.StatusCode -eq 200) {
                        Start-Process $TargetUrl
                        break
                    }
                } catch {
                    # 等待服务就绪。
                }
                Start-Sleep -Milliseconds 500
            }
        } -ArgumentList $Url, $HealthUrl
    } catch {
        Write-Host "[提示] 无法创建自动打开浏览器任务：$($_.Exception.Message)" -ForegroundColor Yellow
        return $null
    }
}

$exitCode = 0
$goProcess = $null
$browserJob = $null
$pushedRoot = $false
$envKeys = @(
    'COB_SHORT_LINK_MASTER_KEY',
    'COB_SHORT_LINK_INIT_ADMIN_USERNAME',
    'COB_SHORT_LINK_INIT_ADMIN_PASSWORD',
    'COB_SHORT_LINK_PUBLIC_BASE_URL',
    'COB_SHORT_LINK_ADMIN_PATH',
    'VITE_API_TARGET'
)
$savedEnv = @{}
foreach ($key in $envKeys) {
    $savedEnv[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
}

try {
    $Version = $Version.Trim()
    if ([string]::IsNullOrWhiteSpace($Version)) {
        throw '-Version 不能为空（例如 local、dev、v1.2.3）'
    }
    if ([string]::IsNullOrWhiteSpace($AdminUser)) {
        throw '-AdminUser 不能为空'
    }
    if ([string]::IsNullOrWhiteSpace($AdminPassword)) {
        throw '-AdminPassword 不能为空'
    }

    $GoExe = Get-RequiredCommand -Name 'go' -Hint '请安装 Go 1.27+ 并加入 PATH。'
    $NodeExe = Get-RequiredCommand -Name 'node' -Hint '请安装 Node 22.18+ 或 24.11+ 并加入 PATH。'
    $NpmExe = Get-NpmSource
    Write-Step ("环境检查通过: go=$GoExe, node=$NodeExe, npm=$NpmExe")

    $adminBaseUrl = Get-LocalHttpUrl -Address $AdminAddr
    $AdminPath = $AdminPath.Trim()
    if ($AdminPath -ne '' -and -not $AdminPath.StartsWith('/')) {
        $AdminPath = '/' + $AdminPath
    }
    $AdminPath = $AdminPath.TrimEnd('/')
    $adminUrl = $adminBaseUrl + '/'
    if ($AdminPath -ne '') {
        $adminUrl = $adminBaseUrl + $AdminPath + '/'
    }
    $healthUrl = $adminBaseUrl + '/healthz'
    $devUrl = 'http://localhost:5173/'

    New-Item -ItemType Directory -Path $DevDir -Force | Out-Null
    Ensure-WebAssets -NpmPath $NpmExe -ModeName $Mode
    # 主密钥默认由应用自动生成并写入 dev/config.json；仅兼容旧 dev/.master-key 时导入一次。
    Import-LegacyDevMasterKey -ConfigFile (Join-Path $DevDir 'config.json') -KeyFile $DevMasterKeyFile

    # 子进程继承当前进程环境变量；脚本结束时在 finally 中恢复原值。
    $env:COB_SHORT_LINK_INIT_ADMIN_USERNAME = $AdminUser
    $env:COB_SHORT_LINK_INIT_ADMIN_PASSWORD = $AdminPassword
    $env:COB_SHORT_LINK_PUBLIC_BASE_URL = $PublicBaseUrl
    $env:COB_SHORT_LINK_ADMIN_PATH = $AdminPath
    if ($Mode -eq 'dev') {
        $env:VITE_API_TARGET = $adminBaseUrl
    }

    $serverArgs = @(
        'run',
        '-ldflags',
        "-X main.version=$Version",
        './cmd/server',
        '--config',
        $ConfigRel,
        '--data-dir',
        $DataRel,
        '--admin-addr',
        $AdminAddr,
        '--short-addr',
        $ShortAddr,
        '--log-level',
        'debug'
    )
    if ($AdminPath -ne '') {
        $serverArgs += @('--admin-path', $AdminPath)
    }

    Push-Location -LiteralPath $RepoRoot
    $pushedRoot = $true

    if ($Mode -eq 'dev') {
        Write-Banner -Title 'CobShortLink 本地开发模式（dev）' -Lines @(
            "页面版本   : $Version（由 Go 服务启动参数注入）",
            "管理端地址 : $devUrl（Vite 开发服务器，支持热更新）",
            "后端地址   : $adminBaseUrl（Vite 代理 /api、/auth、/_media 到此地址）",
            "数据目录   : $(Join-Path $RepoRoot 'dev\data')",
            "配置文件   : $(Join-Path $RepoRoot 'dev\config.json')（主密钥自动生成并写入，请妥善备份）",
            "后端日志   : $DevServerErrLog",
            "初始账号   : $AdminUser / $AdminPassword",
            '按 Ctrl+C 停止 Vite 与 Go 服务'
        )

        $goProcess = Start-GoServerProcess -GoPath $GoExe -Arguments $serverArgs
        Wait-GoServerReady -Process $goProcess -HealthUrl $healthUrl
        Write-Step ("Go 后端已就绪: $adminBaseUrl/healthz")

        Push-Location -LiteralPath $WebDir
        try {
            Write-Step '启动 Vite 开发服务器（npm run dev）...'
            & $NpmExe run dev
            $exitCode = $LASTEXITCODE
            if ($exitCode -ne 0) {
                Write-Host "[错误] npm run dev 退出，退出码 $exitCode" -ForegroundColor Red
            }
        } finally {
            Pop-Location
        }
    } else {
        Write-Banner -Title 'CobShortLink 本地运行（app）' -Lines @(
            "页面版本   : $Version（由 Go 服务启动参数注入）",
            "管理端地址 : $adminUrl",
            "短链地址   : $(Get-LocalHttpUrl -Address $ShortAddr)/",
            "数据目录   : $(Join-Path $RepoRoot 'dev\data')",
            "配置文件   : $(Join-Path $RepoRoot 'dev\config.json')（主密钥自动生成并写入，请妥善备份）",
            "初始账号   : $AdminUser / $AdminPassword",
            '按 Ctrl+C 停止服务'
        )
        if (-not $NoOpen) {
            $browserJob = Start-BrowserWhenReady -Url $adminUrl -HealthUrl $healthUrl
        }
        Write-Step '启动 Go 服务（go run ./cmd/server）...'
        & $GoExe @serverArgs
        $exitCode = $LASTEXITCODE
        if ($exitCode -ne 0) {
            Write-Host "[错误] Go 服务退出，退出码 $exitCode" -ForegroundColor Red
        }
    }
} catch {
    Write-Host "[错误] $($_.Exception.Message)" -ForegroundColor Red
    if ($exitCode -eq 0) {
        $exitCode = 1
    }
} finally {
    if ($null -ne $goProcess) {
        Write-Step '正在停止后台 Go 服务进程树...'
        Stop-ProcessTree -Process $goProcess
    }
    if ($null -ne $browserJob) {
        Stop-Job -Job $browserJob -ErrorAction SilentlyContinue
        Remove-Job -Job $browserJob -Force -ErrorAction SilentlyContinue
    }
    if ($pushedRoot) {
        Pop-Location
    }
    foreach ($key in $envKeys) {
        $value = $savedEnv[$key]
        if ($null -eq $value) {
            Remove-Item -Path "Env:$key" -ErrorAction SilentlyContinue
        } else {
            Set-Item -Path "Env:$key" -Value $value
        }
    }
}

exit $exitCode
