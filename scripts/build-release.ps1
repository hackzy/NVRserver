# 生成发布包：
#   dist\NVRserver-windows-x64.zip
#   dist\NVRserver-linux-amd64.tar.gz
#   dist\NVRserver-linux-arm64.tar.gz
#
# 用法（在项目根目录执行）：
#   .\scripts\build-release.ps1                 # 三个包都生成
#   .\scripts\build-release.ps1 -WindowsOnly    # 只生成 Windows 包
#   .\scripts\build-release.ps1 -LinuxOnly      # 只生成两个 Linux 包
#   .\scripts\build-release.ps1 -FetchLinuxDeps # Linux 依赖缺失时自动下载
param(
    [switch]$WindowsOnly,
    [switch]$LinuxOnly,
    [switch]$FetchLinuxDeps
)

$ErrorActionPreference = 'Stop'
$root    = Split-Path $PSScriptRoot -Parent
$backend = Join-Path $root 'backend'
$dist    = Join-Path $root 'dist'
$depCache = Join-Path $dist '_linux_deps'
$stageRoot = Join-Path $dist '_stage'
$script:gnuTar = ((& tar.exe --version | Select-Object -First 1) -match 'GNU tar')

function Find-Go {
    $candidates = @()
    if ($env:GOROOT) { $candidates += (Join-Path $env:GOROOT 'bin\go.exe') }
    $cmd = Get-Command go -ErrorAction SilentlyContinue
    if ($cmd) { $candidates += $cmd.Source }
    $candidates += 'C:\Program Files\Go\bin\go.exe'
    $candidates += (Join-Path $env:USERPROFILE 'sdk\go\bin\go.exe')
    foreach ($c in $candidates) {
        if ($c -and (Test-Path $c)) { return $c }
    }
    throw '未找到 Go，请先安装 Go 或设置 GOROOT'
}

function Build-Go([string]$goos, [string]$goarch, [string]$out) {
    $go = Find-Go
    Write-Host "编译 $goos/$goarch -> $out"
    Push-Location $backend
    try {
        $env:CGO_ENABLED = '0'
        $env:GOOS = $goos
        $env:GOARCH = $goarch
        & $go build -trimpath -ldflags '-s -w' -o $out .\cmd\nvr-server
    } finally {
        Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
        Pop-Location
    }
}

function Download-LinuxDep([string]$file, [string]$url) {
    $out = Join-Path $depCache $file
    if ((Test-Path $out) -and (Get-Item $out).Length -gt 1MB) { return $out }
    New-Item -ItemType Directory -Force $depCache | Out-Null
    Write-Host "下载 $file"
    & curl.exe -L --fail --retry 2 --connect-timeout 15 --progress-bar -o "$out.part" $url
    if ($LASTEXITCODE -ne 0) { throw "下载失败: $url" }
    Move-Item "$out.part" $out -Force
    return $out
}

function Ensure-LinuxDeps([string]$arch) {
    $ff = Join-Path $depCache "ffmpeg-$arch.tar.xz"
    $mt = Join-Path $depCache "mediamtx-$arch.tar.gz"
    if ((Test-Path $ff) -and (Test-Path $mt)) { return @($ff, $mt) }

    if (-not $FetchLinuxDeps) {
        throw "缺少 Linux 依赖（$arch）：请先放入 $depCache，或加 -FetchLinuxDeps 自动下载"
    }
    $name = if ($arch -eq 'amd64') { 'linux64' } else { 'linuxarm64' }
    $ff = Download-LinuxDep "ffmpeg-$arch.tar.xz" "https://ghfast.top/https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-$name-gpl.tar.xz"
    $mt = Download-LinuxDep "mediamtx-$arch.tar.gz" "https://ghfast.top/https://github.com/bluenviron/mediamtx/releases/download/v1.22.1/mediamtx_v1.22.1_linux_$arch.tar.gz"
    return @($ff, $mt)
}

function Extract-Dep([string]$archive, [string]$pattern, [string]$dest) {
    $tmp = Join-Path $dist ('_extract_' + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Force $tmp | Out-Null
    try {
        if ($script:gnuTar) { & tar.exe --force-local -xf $archive -C $tmp } else { & tar.exe -xf $archive -C $tmp }
        if ($LASTEXITCODE -ne 0) { throw "解压失败: $archive" }
        $hit = Get-ChildItem $tmp -Recurse -File -Filter $pattern | Select-Object -First 1
        if (-not $hit) { throw "压缩包内未找到 $pattern：$archive" }
        Copy-Item $hit.FullName $dest -Force
    } finally {
        Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }
}

function New-CommonStage([string]$name) {
    $stage = Join-Path $stageRoot $name
    if (Test-Path $stage) { Remove-Item $stage -Recurse -Force }
    New-Item -ItemType Directory -Force `
        (Join-Path $stage 'backend\bin'), `
        (Join-Path $stage 'backend\web'), `
        (Join-Path $stage 'deploy') | Out-Null
    Copy-Item (Join-Path $root 'index.html'), (Join-Path $root 'app.js'), (Join-Path $root 'style.css'), `
        (Join-Path $root 'data.js'), (Join-Path $root 'README.md') $stage
    Copy-Item (Join-Path $backend 'web\*') (Join-Path $stage 'backend\web')
    Copy-Item (Join-Path $root 'deploy\nvr-server.service') (Join-Path $stage 'deploy')
    return $stage
}

function New-TarGz([string]$stage, [string]$out) {
    if (Test-Path $out) { Remove-Item $out -Force }
    if ($script:gnuTar) {
        # GNU tar：统一给可执行权限，Linux 解压后可直接运行
        & tar.exe --force-local --mode=0755 -C $stage -czf $out .
    } else {
        & tar.exe -C $stage -czf $out .
    }
    if ($LASTEXITCODE -ne 0) { throw "打包失败: $out" }
    Write-Host ('已生成: ' + $out)
}

# ---------- Windows ----------
if (-not $LinuxOnly) {
    $exe  = Join-Path $backend 'bin\nvr-server.exe'
    $wdeps = Join-Path $backend 'third_party\windows-amd64'
    if (-not (Test-Path $exe)) { Build-Go 'windows' 'amd64' 'bin\nvr-server.exe' }
    if (-not (Test-Path (Join-Path $wdeps 'ffmpeg.exe')) -or -not (Test-Path (Join-Path $wdeps 'mediamtx.exe'))) {
        Write-Host '正在下载 ffmpeg / MediaMTX...'
        & $exe -config (Join-Path $backend 'config.example.yaml') -fetch-deps
    }

    $stage = New-CommonStage 'NVRserver-windows-x64'
    New-Item -ItemType Directory -Force (Join-Path $stage 'backend\third_party\windows-amd64') | Out-Null
    Copy-Item (Join-Path $root 'start.bat') $stage
    Copy-Item $exe (Join-Path $stage 'backend\bin\nvr-server.exe')
    Copy-Item (Join-Path $backend 'config.example.yaml') (Join-Path $stage 'backend\config.yaml')
    Copy-Item (Join-Path $wdeps 'ffmpeg.exe'), (Join-Path $wdeps 'mediamtx.exe') (Join-Path $stage 'backend\third_party\windows-amd64')

    $zip = Join-Path $dist 'NVRserver-windows-x64.zip'
    if (Test-Path $zip) { Remove-Item $zip -Force }
    Compress-Archive -Path (Join-Path $stage '*') -DestinationPath $zip -Force
    Write-Host ('已生成: ' + $zip)
}

# ---------- Linux ----------
if (-not $WindowsOnly) {
    foreach ($arch in @('amd64', 'arm64')) {
        $binName = "nvr-server-linux-$arch"
        $bin = Join-Path $backend "bin\$binName"
        if (-not (Test-Path $bin)) { Build-Go 'linux' $arch "bin\$binName" }

        $ffArchive, $mtArchive = Ensure-LinuxDeps $arch
        $stage = New-CommonStage "NVRserver-linux-$arch"
        $tp = Join-Path $stage "backend\third_party\linux-$arch"
        New-Item -ItemType Directory -Force $tp | Out-Null

        Copy-Item (Join-Path $root 'start.sh') $stage
        Copy-Item $bin (Join-Path $stage 'backend\bin\nvr-server')
        Copy-Item (Join-Path $backend 'config.linux.yaml') (Join-Path $stage 'backend\config.yaml')
        Extract-Dep $ffArchive 'ffmpeg' (Join-Path $tp 'ffmpeg')
        Extract-Dep $ffArchive 'ffprobe' (Join-Path $tp 'ffprobe')
        Extract-Dep $mtArchive 'mediamtx' (Join-Path $tp 'mediamtx')

        New-TarGz $stage (Join-Path $dist "NVRserver-linux-$arch.tar.gz")
    }
}

Write-Host '全部完成，输出目录：' $dist