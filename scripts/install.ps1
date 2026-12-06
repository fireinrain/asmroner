#Requires -Version 5.1
$ErrorActionPreference = "Stop"

$Repo = "fireinrain/asmroner"
$Bin = "asmroner"

$Version = $env:ASMRONER_VERSION
if (-not $Version) {
    $release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -UseBasicParsing -Headers @{ "User-Agent" = "asmroner-installer" }
    $Version = $release.tag_name
}
$Version = $Version.TrimStart("v")
if (-not $Version) { throw "无法获取最新版本，可设置 ASMRONER_VERSION 指定" }

$Arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
$Asset = "asmroner_{0}_windows_{1}.zip" -f $Version, $Arch
$Url = "https://github.com/$Repo/releases/download/v$Version/$Asset"

$Dest = $env:ASMRONER_INSTALL_DIR
if (-not $Dest) { $Dest = Join-Path $env:LOCALAPPDATA "asmroner\bin" }
New-Item -ItemType Directory -Force -Path $Dest | Out-Null

$Tmp = Join-Path $env:TEMP ("asmroner-" + [guid]::NewGuid().ToString())
New-Item -ItemType Directory -Force -Path $Tmp | Out-Null

try {
    Write-Host "下载 $Url"
    $Zip = Join-Path $Tmp "pkg.zip"
    Invoke-WebRequest -Uri $Url -OutFile $Zip -UseBasicParsing
    Expand-Archive -Path $Zip -DestinationPath $Tmp -Force
    Copy-Item -Path (Join-Path $Tmp "asmroner.exe") -Destination (Join-Path $Dest "asmroner.exe") -Force
}
finally {
    Remove-Item -Recurse -Force $Tmp -ErrorAction SilentlyContinue
}

Write-Host "已安装 $Bin $Version -> $Dest\asmroner.exe"

$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($UserPath -notlike "*$Dest*") {
    [Environment]::SetEnvironmentVariable("Path", "$UserPath;$Dest", "User")
    Write-Host "已把 $Dest 加入用户 PATH，重新打开终端后生效"
}