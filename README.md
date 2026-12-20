# NAS NVR 网页录像系统

把支持 ONVIF / RTSP 的摄像头接入后，用浏览器完成实时预览、录像、回放、导出和报警查看。程序自带录像、转码和网页服务，不依赖云平台。

适合家庭、店铺、小型园区在 Windows 电脑、Linux 主机或 NAS 上自建使用。

## 主要功能

- **实时预览**：多路画面同屏，支持单路放大和抓图。
- **录像回放**：按日期和时间轴查看录像，事件片段会单独标出。
- **录像导出**：在回放页选择起止时间，直接下载 MP4。
- **移动侦测**：接收摄像头报警，自动保存报警前后片段，并在报警中心提示。
- **存储管理**：可指定录像保存目录，按天数自动清理旧录像。
- **用户权限**：支持多账号和功能权限分配。

## 运行环境

- Windows 10 / 11、Windows Server 2019 及以上
- Linux x86_64 / ARM64（Ubuntu、Debian、麒麟、统信、Rocky 等）
- 4 GB 内存以上；接入路数较多时建议 8 GB 以上
- 系统盘之外准备一块用于保存录像的硬盘
- 摄像头支持 ONVIF 或 RTSP，并与 NVR 电脑在同一局域网

## 支持的系统

| 系统 | 安装包 |
| --- | --- |
| Windows 10 / 11、Windows Server 2019+ | `NVRserver-windows-x64.zip` |
| Linux x86_64（Ubuntu、Debian、麒麟、统信等） | `NVRserver-linux-amd64.tar.gz` |
| Linux ARM64（ARM 版 NAS、树莓派等） | `NVRserver-linux-arm64.tar.gz` |
| 支持 Docker 的 NAS | 见文末 Docker 部署 |

发布包内已经包含 ffmpeg 和 MediaMTX，正常解压即可运行，不需要单独安装。

## Windows 安装

1. 打开本项目的 **Releases** 页面，下载 `NVRserver-windows-x64.zip`。
2. 解压到一个固定目录，例如 `D:\NVRserver`。不要放在桌面或含中文的临时目录。
3. 双击目录里的 `start.bat`。第一次启动会创建数据目录，等待窗口提示启动完成。
4. 浏览器打开 <http://127.0.0.1:8088>。
5. 使用初始账号登录：
   - 用户名：`admin`
   - 密码：`admin`
6. 登录后立即到 **用户管理** 修改管理员密码。

> 发布包默认密码为 `admin`，建议首次启动前修改 `backend/config.yaml` 里的 `auth.admin_password`。初始密码只在第一次创建数据库时生效，之后修改密码不会改动配置文件。

## 第一次使用

### 1. 添加摄像头

进入 **设备管理**，点击 **扫描设备**。扫描不到时也可以手动添加：

- 输入摄像头 IP 地址
- 填写摄像头后台的用户名和密码
- 协议选择 ONVIF，端口一般填 `80`
- 保存后点 **测试连接**

摄像头后台需要开启 ONVIF。海康、大华等品牌如果关闭了 ONVIF，需要先在摄像头设置里单独打开，并创建 ONVIF 用户。

### 2. 确认实时画面

进入 **实时预览**，确认每路画面正常。第一次打开会有几秒加载时间。

如果画面黑屏或一直转圈，先检查摄像头账号密码和 RTSP 地址，再检查电脑的 8554、8889、9997 端口是否被其他程序占用。

### 3. 设置录像计划

进入 **录像回放**，打开 **录像计划与事件联动**，为每个通道选择录像方式：

| 模式 | 说明 |
| --- | --- |
| 全天连续 | 7×24 小时连续录像，每 10 分钟一个文件 |
| 定时录像 | 只在设定的时间段录像 |
| 移动侦测 | 计划时间内只在收到移动侦测事件时录像（含事前预录 + 事后时长），没有事件不录 |
| 报警联动 | 收到摄像头报警时录像 |
| 不录像 | 只预览，不占录像空间 |

需要报警前后画面时，把 **事前预录秒数** 设为 30 秒。摄像头后台也要同时开启移动侦测。

### 4. 设置录像保存位置

进入 **存储管理**，确认录像目录所在磁盘和剩余空间。建议：

- 录像目录放在容量较大的数据盘
- 保留天数按硬盘容量设置，默认 7 天
- 确认目录无误后再开启“空间不足时覆盖最旧录像”

## 日常使用

- **看实时画面**：实时预览页，双击画面可放大。
- **查录像**：回放页选择通道和日期，在时间轴上点选时间点后播放。播放会沿录像自动接续，遇到事件片段或报警点不会卡住。
- **导出录像**：回放页设置起止时间，点 **导出下载**。导出使用原始录像，画质不降低。
- **看报警**：报警中心显示报警截图和时间；移动侦测按黄色警告显示，需要人工处理的报警为红色。
- **清理空间**：存储管理会按保留天数自动清理，也可以在页面手动调整策略。

## 配置文件

Windows 发布包解压后，配置文件在 `backend\config.yaml`。常用项目：

| 配置项 | 说明 |
| --- | --- |
| `server.listen` | 网页服务端口，默认 `:8088` |
| `server.base_url` | 浏览器访问地址，例如 `http://192.168.1.10:8088` |
| `auth.admin_password` | 首次建库时的管理员密码 |
| `storage.record_root` | 录像保存目录 |
| `storage.keep_days` | 录像保留天数 |
| `storage.min_free_gb` | 磁盘剩余空间低于该值时停止写入 |
| `media.record_enabled` | 是否启用录像，接入摄像头后设为 `true` |
| `media.demo` | 是否创建演示通道，正式使用设为 `false` |

修改配置后需要重启服务。端口、录像目录和管理员密码也可以在网页的 **系统设置 / 存储管理 / 用户管理** 中调整。

## 升级和备份

**升级**：先停止 NVR 窗口或服务，替换 `backend\bin\nvr-server.exe`，保留 `backend\config.yaml` 和 `backend\data` 不动，再重新启动。

**备份**：至少备份以下两项：

- `backend\config.yaml`
- `backend\data\nvr.db`

录像文件在 `backend\data\record`，需要保留录像时一并备份。不要删除 `backend\data` 目录，否则设备、用户和报警记录都会丢失。

## 常见问题

**扫描不到摄像头**

确认摄像头和 NVR 电脑在同一网段；摄像头后台已开启 ONVIF；Windows 防火墙放行 UDP 3702。仍扫描不到时，直接在设备管理里手动填写 IP 和 RTSP 地址。

**实时预览没有画面**

确认 `backend\third_party\windows-amd64` 下有 `ffmpeg.exe` 和 `mediamtx.exe`。缺失时在 `backend` 目录执行：

```powershell
.\bin\nvr-server.exe -fetch-deps
```

**回放黑屏**

回放画质先保持默认的“流畅 540p”。只有确认电脑显卡支持 H.265 硬解时，才选择“原画直连”。

**手机端回放打不开**

iPhone / iPad 的回放会自动改用 HLS 转码，首次打开需要等几秒生成前两个分片。若仍失败：

- 确认手机和 NVR 在同一局域网，能打开 `http://NVR地址:8088`
- 先选“流畅 540p”，不要用“原画直连”（录像可能是 H.265）
- 强制关闭浏览器标签页后重新打开

**8088 端口被占用**

修改 `backend\config.yaml` 里的 `server.listen` 和 `server.base_url`，重启后使用新端口访问。

**忘记管理员密码**

不要直接删除 `backend\data`。先备份 `nvr.db`，再联系维护人员重置账号。

## 源码运行（需要 Go 1.24 及以上）

如果下载的是源码而不是 Windows 发布包：

```powershell
cd backend
go build -o bin\nvr-server.exe .\cmd\nvr-server
copy config.example.yaml config.yaml
.\bin\nvr-server.exe -fetch-deps
.\bin\nvr-server.exe -config config.yaml
```

`-fetch-deps` 会把 ffmpeg 和 MediaMTX 下载到 `backend\third_party`。之后每次启动只需执行最后一行。

## Linux / NAS 部署

先执行 `uname -m` 确认架构：

- `x86_64`：下载 `NVRserver-linux-amd64.tar.gz`
- `aarch64` / `arm64`：下载 `NVRserver-linux-arm64.tar.gz`

```bash
tar -xzf NVRserver-linux-amd64.tar.gz
cd NVRserver-linux-amd64
chmod +x start.sh backend/bin/nvr-server backend/third_party/linux-*/*
./start.sh
```

Linux 首次启动同样使用用户名 `admin`、密码 `admin` 登录，登录后立即修改密码。

启动后，用浏览器打开 `http://<这台机器的IP>:8088`。如果要从其他电脑访问，把 `backend/config.yaml` 里的 `server.base_url` 改成这台机器的实际地址，例如 `http://192.168.1.10:8088`。

需要开机自启时，按下面的方式注册为系统服务：

```bash
sudo useradd -r -s /usr/sbin/nologin nvr
sudo mkdir -p /opt/nvrserver
sudo cp -r NVRserver-linux-amd64/. /opt/nvrserver/
sudo chown -R nvr:nvr /opt/nvrserver
sudo cp /opt/nvrserver/deploy/nvr-server.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now nvr-server
```

查看运行状态：

```bash
sudo systemctl status nvr-server
```

## Docker 部署（可选）

适合群晖、威联通等支持 Docker 的 NAS。先修改 `backend/docker-compose.yml` 里的录像、快照、导出目录，然后在项目根目录执行：

```bash
echo "NVR_ADMIN_PASSWORD=admin" > .env
docker compose -f backend/docker-compose.yml up -d --build
```

容器使用 host 网络，方便直接访问摄像头的 RTSP 和 ONVIF 端口。构建镜像时需要访问 GitHub 下载 MediaMTX；构建完成后启动不再依赖外网。

## 目录说明

```text
NVRserver/
├─ start.bat                 Windows 启动脚本
├─ index.html / app.js       网页控制台（app.js 由 web/js 合并生成）
├─ web/js/                   前端源码，按功能域拆分
├─ docs/                     代码规范与模块说明
├─ scripts/                  前端合并、发布打包脚本
├─ backend/
│  ├─ bin/                   服务程序
│  ├─ config.yaml            配置文件
│  ├─ data/                  数据库、录像、快照（重要，勿删）
│  └─ third_party/           ffmpeg、MediaMTX
└─ deploy/                   Linux 系统服务文件
```

## 开发说明

前端源码在 `web/js/`，按功能域拆分；根目录 `app.js` 是合并后的运行时文件。修改后执行：

```powershell
.\scripts\build-frontend.ps1
node --check app.js
```

后端验证：

```powershell
cd backend
go test ./...
go vet ./...
```

命名、注释和模块边界见 [docs/CODE_STYLE.md](docs/CODE_STYLE.md)。

## 获取帮助

提交问题时，请说明：

- 操作系统和版本
- 摄像头品牌、型号
- 是实时预览、回放还是录像计划的问题
- 页面提示或 `backend\data` 目录外的日志内容

请勿上传摄像头密码、公网地址或包含个人信息的录像截图。
