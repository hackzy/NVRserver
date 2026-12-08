# 前端源码按功能域拆分在 web/js/ 下，按文件名顺序合并为运行时 app.js。
# 之所以合并而不是使用 ES Module，是为了保持现有 index.html 单脚本加载方式不变。
$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
$sourceDir = Join-Path $root 'web\js'
$outputFile = Join-Path $root 'app.js'

if (-not (Test-Path -LiteralPath $sourceDir)) {
    throw "前端源码目录不存在: $sourceDir"
}

# 各模块之间保留一个空行，便于阅读；运行时仍是单文件脚本。
$parts = Get-ChildItem -LiteralPath $sourceDir -Filter '*.js' |
    Sort-Object Name |
    ForEach-Object { (Get-Content -LiteralPath $_.FullName -Raw) -replace "`r`n", "`n" }

$bundle = (($parts -join "`n").TrimEnd() + "`n") -replace "`n", "`r`n"
[System.IO.File]::WriteAllText($outputFile, $bundle, [System.Text.UTF8Encoding]::new($false))
Write-Host "已生成 $outputFile"