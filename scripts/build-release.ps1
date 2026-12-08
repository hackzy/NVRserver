# 生成 Windows 发布包：dist\NVRserver-windows-x64.zip
# 用法：在项目根目录执行 .\scripts\build-release.ps1
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$backend = Join-Path $root 'backend'
$exe = Join-Path $backend 'bin\nvr-server.exe'
$deps = Join-Path $backend 'third_party\windows-amd64'
$stage = Join-Path $root 'dist\NVRserver'
$zip = Join-Path $root 'dist\NVRserver-windows-x64.zip'

if (-not (Test-Path $exe)) {
    Write-Host '未找到 nvr-server.exe，正在编译...'
    Push-Location $backend
    try { go build -trimpath -ldflags '-s -w' -o bin\nvr-server.exe .\cmd\nvr-server } finally { Pop-Location }
}
if (-not (Test-Path (Join-Path $deps 'ffmpeg.exe')) -or -not (Test-Path (Join-Path $deps 'mediamtx.exe'))) {
    Write-Host '正在下载 ffmpeg / MediaMTX...'
    & $exe -config (Join-Path $backend 'config.example.yaml') -fetch-deps
}

if (Test-Path $stage) { Remove-Item $stage -Recurse -Force }
New-Item -ItemType Directory -Force (Join-Path $stage 'backend\bin'), (Join-Path $stage 'backend\third_party\windows-amd64'), (Join-Path $stage 'backend\web'), (Join-Path $stage 'deploy') | Out-Null

Copy-Item (Join-Path $root 'index.html'), (Join-Path $root 'app.js'), (Join-Path $root 'style.css'), (Join-Path $root 'data.js'), (Join-Path $root 'README.md'), (Join-Path $root 'start.bat') $stage
Copy-Item $exe (Join-Path $stage 'backend\bin\nvr-server.exe')
Copy-Item (Join-Path $backend 'config.example.yaml') (Join-Path $stage 'backend\config.yaml')
Copy-Item (Join-Path $backend 'web\*') (Join-Path $stage 'backend\web')
Copy-Item (Join-Path $backend 'third_party\windows-amd64\ffmpeg.exe') (Join-Path $stage 'backend\third_party\windows-amd64')
Copy-Item (Join-Path $backend 'third_party\windows-amd64\mediamtx.exe') (Join-Path $stage 'backend\third_party\windows-amd64')
Copy-Item (Join-Path $root 'deploy\nvr-server.service') (Join-Path $stage 'deploy')

Compress-Archive -Path (Join-Path $stage '*') -DestinationPath $zip -Force
Write-Host ('已生成: ' + $zip)
