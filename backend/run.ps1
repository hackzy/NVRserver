# 一键构建并启动（Windows）
$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot
if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    $candidate = "C:\Users\joker\sdk\go\bin"
    if (Test-Path $candidate) { $env:PATH = "$candidate;$env:PATH" }
    else { throw "未找到 go，请安装 Go 1.24+ 或把 go.exe 加入 PATH" }
}
New-Item -ItemType Directory -Force bin | Out-Null
go build -trimpath -o bin\nvr-server.exe .\cmd\nvr-server
Write-Host "启动 http://127.0.0.1:8088 ..." -ForegroundColor Cyan
.\bin\nvr-server.exe -config config.yaml
