@echo off
setlocal
chcp 65001 >nul
cd /d "%~dp0backend"

if not exist "config.yaml" (
  if exist "config.example.yaml" (
    copy /Y "config.example.yaml" "config.yaml" >nul
    echo [提示] 已生成 config.yaml，请按需修改管理员密码和录像目录。
  ) else (
    echo [错误] 缺少 config.yaml 或 config.example.yaml。
    pause
    exit /b 1
  )
)

if not exist "bin\nvr-server.exe" (
  echo [错误] 未找到 bin\nvr-server.exe。
  echo 请下载 Releases 中的 Windows 发布包，或按 README 的“源码运行”章节自行构建。
  pause
  exit /b 1
)

echo 正在启动 NAS NVR，浏览器将打开 http://127.0.0.1:8088
start "" "http://127.0.0.1:8088"
bin\nvr-server.exe -config config.yaml

echo.
echo 服务已退出。按任意键关闭窗口。
pause >nul
