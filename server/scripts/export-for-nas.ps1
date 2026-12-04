# 一次性把本机正在用的服务打成 NAS 迁移包：
#   镜像 tar + 数据库快照（单词 / 复习 / 和风 Key / 设备）+ 图片 + 固件 + compose
# 用法（在任意目录）：
#   powershell -ExecutionPolicy Bypass -File server\scripts\export-for-nas.ps1
#   powershell -File server\scripts\export-for-nas.ps1 -Arch arm64
#   powershell -File server\scripts\export-for-nas.ps1 -AdminPass "你的管理密码"
param(
    [ValidateSet("amd64", "arm64")]
    [string]$Arch = "amd64",
    [string]$OutDir = "",
    [string]$Tag = "epd-server:nas",
    [string]$AdminUser = "admin",
    [string]$AdminPass = "",
    [int]$Port = 18080,
    [switch]$DataOnly
)

$ErrorActionPreference = "Stop"
$ServerRoot = Split-Path -Parent $PSScriptRoot
if (-not (Test-Path (Join-Path $ServerRoot "go.mod"))) {
    throw "找不到服务端目录：$ServerRoot"
}
if (-not $OutDir) {
    $OutDir = Join-Path $ServerRoot "dist\nas-bundle"
}
$OutDir = [IO.Path]::GetFullPath($OutDir)

function Write-UnixFile([string]$Path, [string]$Text) {
    $normalized = $Text -replace "`r`n", "`n" -replace "`r", "`n"
    if (-not $normalized.EndsWith("`n")) { $normalized += "`n" }
    $utf8 = New-Object System.Text.UTF8Encoding $false
    [IO.File]::WriteAllText($Path, $normalized, $utf8)
}

function Resolve-AdminPass {
    if ($AdminPass) { $script:PassSource = "param"; return $AdminPass }
    $envFile = Join-Path $ServerRoot ".env"
    if (Test-Path $envFile) {
        foreach ($line in Get-Content -LiteralPath $envFile) {
            if ($line -match '^\s*ADMIN_PASS\s*=\s*(.*)$') {
                $v = $Matches[1].Trim().Trim('"').Trim("'")
                if ($v -and $v -notmatch "请改成") { $script:PassSource = "dotenv"; return $v }
            }
        }
    }
    foreach ($scope in @("Process", "User", "Machine")) {
        $v = [Environment]::GetEnvironmentVariable("ADMIN_PASS", $scope)
        if ($v) { $script:PassSource = "env"; return $v }
    }
    $bundleEnv = Join-Path $OutDir ".env"
    if (Test-Path $bundleEnv) {
        foreach ($line in Get-Content -LiteralPath $bundleEnv) {
            if ($line -match '^\s*ADMIN_PASS\s*=\s*(.*)$') {
                $v = $Matches[1].Trim().Trim('"').Trim("'")
                if ($v) { $script:PassSource = "bundle"; return $v }
            }
        }
    }
    $script:PassSource = "generated"
    $chars = ([char[]](48..57 + 65..90 + 97..122))
    $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
    $bytes = New-Object byte[] 16
    $rng.GetBytes($bytes)
    $sb = New-Object System.Text.StringBuilder
    foreach ($b in $bytes) { [void]$sb.Append($chars[$b % $chars.Length]) }
    return $sb.ToString()
}

if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
    throw "未找到 docker，请先启动 Docker Desktop。"
}

# Docker Hub 在国内经常走不通。本机若开着代理（常见 7890），构建时借用它拉基础镜像。
if (-not $env:HTTPS_PROXY -and -not $env:HTTP_PROXY) {
    foreach ($port in @(7890, 7897, 10809, 1080)) {
        $client = New-Object System.Net.Sockets.TcpClient
        try {
            $wait = $client.BeginConnect("127.0.0.1", $port, $null, $null)
            if ($wait.AsyncWaitHandle.WaitOne(300) -and $client.Connected) {
                $env:HTTP_PROXY = "http://127.0.0.1:${port}"
                $env:HTTPS_PROXY = "http://127.0.0.1:${port}"
                $env:NO_PROXY = "localhost,127.0.0.1"
                Write-Host "拉取基础镜像走本机代理 $($env:HTTPS_PROXY)"
                break
            }
        } catch {
        } finally {
            $client.Close()
        }
    }
}
if (-not (Test-Path (Join-Path $ServerRoot "data\epd.db"))) {
    throw "没有 data\epd.db，没有可迁移的本地数据。"
}

$script:PassSource = "generated"
$pass = Resolve-AdminPass
if (Test-Path $OutDir) {
    Write-Host "清理旧迁移包 $OutDir"
    Remove-Item -LiteralPath $OutDir -Recurse -Force
}
New-Item -ItemType Directory -Force -Path (Join-Path $OutDir "data") | Out-Null

Write-Host "复制图片和固件..."
foreach ($sub in @("images", "firmware")) {
    $from = Join-Path $ServerRoot "data\$sub"
    $to = Join-Path $OutDir "data\$sub"
    New-Item -ItemType Directory -Force -Path $to | Out-Null
    if (Test-Path $from) {
        Copy-Item -Path (Join-Path $from "*") -Destination $to -Force -ErrorAction SilentlyContinue
    }
}

Write-Host "导出数据库快照（含 WAL 中尚未合并的写入）..."
$envFragment = Join-Path $OutDir ".env.weather"
Push-Location $ServerRoot
try {
    & go run ./scripts/nasbundle `
        -src (Join-Path $ServerRoot "data\epd.db") `
        -dst (Join-Path $OutDir "data\epd.db") `
        -data (Join-Path $OutDir "data") `
        -env-out $envFragment
    if ($LASTEXITCODE -ne 0) { throw "数据库快照失败" }
}
finally {
    Pop-Location
}

$weatherLines = @()
if (Test-Path $envFragment) {
    $weatherLines = @(Get-Content -LiteralPath $envFragment | Where-Object { $_.Trim() -ne "" })
    Remove-Item -LiteralPath $envFragment -Force
}

$dotenv = @(
    "# 迁移包生成，含管理密码。不要提交到 git。",
    "ADMIN_USER=$AdminUser",
    "ADMIN_PASS=$pass",
    "PORT=$Port",
    "ADMIN_READ_PUBLIC=false"
) + $weatherLines
Write-UnixFile (Join-Path $OutDir ".env") ($dotenv -join "`n")

$compose = @'
name: epd

services:
  epd-server:
    image: epd-server:nas
    container_name: epd-server
    restart: unless-stopped
    ports:
      - "${PORT:-8080}:8080"
    environment:
      PORT: "8080"
      DB_PATH: "/app/data/epd.db"
      FIRMWARE_DIR: "/app/data/firmware"
      TZ: "Asia/Shanghai"
      ADMIN_USER: "${ADMIN_USER:-admin}"
      ADMIN_PASS: "${ADMIN_PASS:?请在 .env 中设置 ADMIN_PASS}"
      QWEATHER_KEY: "${QWEATHER_KEY:-}"
      QWEATHER_HOST: "${QWEATHER_HOST:-}"
      ADMIN_READ_PUBLIC: "${ADMIN_READ_PUBLIC:-false}"
    volumes:
      - ./data:/app/data
'@
Write-UnixFile (Join-Path $OutDir "docker-compose.yml") ($compose.Replace("image: epd-server:nas", "image: $Tag"))

$importSh = @'
#!/bin/sh
# 在 NAS 上、本目录内执行：sh import.sh
set -eu
cd "$(dirname "$0")"

if ! command -v docker >/dev/null 2>&1; then
  echo "未找到 docker"
  exit 1
fi

echo "导入镜像..."
docker load -i epd-server.tar

mkdir -p data/images data/firmware
if chown -R 1000:1000 data 2>/dev/null; then
  echo "数据目录所有者已设为 uid 1000（容器内用户）"
else
  chmod -R a+rwX data
  echo "无法 chown，已改为目录可读写"
fi

if docker compose version >/dev/null 2>&1; then
  docker compose up -d
  docker compose ps
elif command -v docker-compose >/dev/null 2>&1; then
  docker-compose up -d
  docker-compose ps
else
  echo "未找到 docker compose。镜像已导入，可在群晖 Container Manager 里用本目录的 docker-compose.yml 建项目。"
  exit 1
fi

echo "服务已启动。管理后台：http://<NAS_IP>:${PORT:-8080}"
echo "账号密码见同目录 .env。设备若仍指向原来的电脑地址，请在配网页改成 NAS 的地址。"
'@
Write-UnixFile (Join-Path $OutDir "import.sh") $importSh

$readme = @"
墨水屏服务 NAS 迁移包
====================

这个目录是一次性导出结果，已经带上本机当前数据：
单词、例句、复习进度、设备 token、布局、备忘、和风天气配置、图片、固件。

推荐：镜像用 docker compose 拉取，数据在管理后台上传
----------
1. NAS 上用 docker compose pull && docker compose up -d 启动（主机端口 $Port）。
2. 浏览器打开 http://<NAS的IP>:$Port ，进入「设置」。
3. 上传同级目录里的 epd-data.zip（或本目录 data 打出来的 zip）。
   不用找容器里的数据路径。管理密码仍是 .env 里的 ADMIN_PASS。

也可以整包离线导入
----------
1. 把整个 nas-bundle 目录拷到 NAS。
2. SSH 进入该目录，执行 sh import.sh。
3. 浏览器打开 http://<NAS的IP>:$Port
   管理账号在同目录 .env 的 ADMIN_USER / ADMIN_PASS。
4. 墨水屏里如果还写着电脑的地址，在配网页改成：
     http://<NAS的IP>:$Port
   设备 token 在数据库里，改地址后不用重新注册。

架构：linux/$Arch
镜像标签：$Tag

不要删除 data 目录。以后升级只需要重新 docker load 新镜像再 compose up -d，
data 目录继续挂载即可保留单词和配置。
"@
Write-UnixFile (Join-Path $OutDir "导入说明.txt") $readme

$dataZip = Join-Path (Split-Path -Parent $OutDir) "epd-data.zip"
$stage = Join-Path ([IO.Path]::GetTempPath()) ("epd-data-" + [guid]::NewGuid().ToString("n"))
New-Item -ItemType Directory -Force -Path (Join-Path $stage "images") | Out-Null
New-Item -ItemType Directory -Force -Path (Join-Path $stage "firmware") | Out-Null
Copy-Item (Join-Path $OutDir "data\epd.db") $stage
$imgSrc = Join-Path $OutDir "data\images"
$fwSrc = Join-Path $OutDir "data\firmware"
if (Test-Path $imgSrc) { Copy-Item (Join-Path $imgSrc "*") (Join-Path $stage "images") -Force }
if (Test-Path $fwSrc) { Copy-Item (Join-Path $fwSrc "*") (Join-Path $stage "firmware") -Force }
if (Test-Path $dataZip) { Remove-Item -LiteralPath $dataZip -Force }
Compress-Archive -Path (Join-Path $stage "*") -DestinationPath $dataZip -Force
Remove-Item -LiteralPath $stage -Recurse -Force
Write-Host "页面导入用的数据包：$dataZip"

if ($DataOnly) {
    Write-Host "已跳过镜像构建。"
    return
}

Write-Host "构建 linux/$Arch 镜像 $Tag ..."
Push-Location $ServerRoot
try {
    & docker build --platform "linux/$Arch" -t $Tag -f Dockerfile .
    if ($LASTEXITCODE -ne 0) { throw "docker build 失败" }
    & docker save -o (Join-Path $OutDir "epd-server.tar") $Tag
    if ($LASTEXITCODE -ne 0) { throw "docker save 失败" }
}
finally {
    Pop-Location
}

$zip = Join-Path (Split-Path -Parent $OutDir) "epd-nas-bundle.zip"
if (Test-Path $zip) { Remove-Item -LiteralPath $zip -Force }
Write-Host "压缩 $zip ..."
Compress-Archive -Path (Join-Path $OutDir "*") -DestinationPath $zip -Force

Write-Host ""
Write-Host "迁移包目录：$OutDir"
Write-Host "压缩包：$zip"
Write-Host "管理账号：$AdminUser"
if ($script:PassSource -eq "generated") {
    Write-Host "本机没有可沿用的管理密码，已生成固定密码（写在迁移包 .env）：$pass"
} else {
    Write-Host "管理密码已写入迁移包 .env（来源：$($script:PassSource)）。"
}
Write-Host "和风 Key 在数据库 settings 中，已随 epd.db 带走；若数据库里有值，也写进了 .env。对话输出不会打印 Key。"
