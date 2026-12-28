# agent.md — NVRserver 工程指南

> 给接手本项目的 AI Agent / 开发者。先读本文件，再读 `README.md` 和 `nas-nvr-deploy.md`。
> 本文件是工程约定与排障地图；用户使用说明以 README 为准。
> 最后更新：2026-12-08（实时预览稳定性、报警中心修复之后）。

## 1. 一句话架构

NAS NVR 网页版：**一个 Go 单二进制控制面**（`nvr-server`）+ **按需拉起的媒体进程**（MediaMTX / ffmpeg）+ **纯前端 SPA**（`index.html` / `app.js` / `style.css`）+ **SQLite**。

控制面负责设备、计划、录像索引、报警、权限、Web API；真正的取流、转码、切片交给外部进程。这个边界不要随意打破。

## 2. 硬规则（Agent 必须遵守）

1. **保持单二进制部署**。不要把 API、录像、流媒体拆成多个 Go 服务。原因见第 4 节；拆分带来的运维/协议成本远大于那点内存收益。
2. **不要删除用户数据**：`data/record`、`data/snap`、`data/export`、`data/nvr.db` 是用户资产。调试优先用测试通道/临时目录。
3. **不要伪造成功**。改完必须用 `/api/health`、相关 API 或浏览器实测确认；失败就明确说明。
4. **前端不要写死业务数字**。报警数、通道数、在线数必须来自 API/`CH` 数据；之前踩过铃铛写死 `2` 的坑。
5. **警告级别判定用“移动”关键词**，不要用“侦测”：`store.AlarmLevel` 只把移动侦测映射为 `warning`，否则“越界侦测”会被误判。
6. **预览转码必须无 B 帧**。WebRTC 对 H.264 B 帧零容忍，MediaMTX 会直接 `closed: WebRTC doesn't support H264 streams with B-frames`。
7. **不要用 `httputil.ReverseProxy` 代理 WHEP**。它是长连接 SDP 交换，流式代理会让浏览器拿不到完整 answer。
8. **重启服务会杀掉正在写的 ffmpeg**，留下无 `moov` 的残片。非必要不重启；要重启就接受当前分片作废。
9. **批量改 Go/大段中文文件优先用 Python 脚本**（`io.open(..., newline='')` + `assert count==1`）。PowerShell 的引号/反引号转义很容易写坏文件。
10. **不提交密钥/摄像头密码**。`config.yaml` 里的 `admin_password` 只用于本地开发；生产必须改。

## 3. 目录地图

```text
D:\CODE\NVRserver
├─ index.html              前端主页面（登录后控制台）
├─ app.js                  前端全部业务逻辑（约 4k 行，无构建步骤）
├─ style.css               深色主题与响应式布局
├─ data.js                 角色权限等静态数据
├─ nas-nvr-console.html    早期单文件控制台（历史参考，非当前入口）
├─ README.md               功能/接口/部署说明
├─ nas-nvr-deploy.md       NAS/Docker/systemd/Nginx 架构与容量规划
├─ agent.md                本文件
├─ deploy/nvr-server.service
└─ backend
   ├─ cmd/nvr-server/      进程入口、依赖查找、模块装配
   ├─ internal/api/        chi 路由与 HTTP 处理
   ├─ internal/store/      SQLite schema 与 CRUD
   ├─ internal/recorder/   录像切片、预录环、事件片段、快照清理
   ├─ internal/onvif/      ONVIF 设备发现、RTSP 解析、事件订阅
   ├─ internal/events/     ONVIF 事件 → 报警 → 触发录像
   ├─ internal/mediamtx/   MediaMTX 托管、路径登记、转码、WHEP 代理
   ├─ internal/media/      MP4 完整性、片段索引、导出
   ├─ internal/volmgr/     多盘容量与切盘
   ├─ internal/ws/         WebSocket 广播
   ├─ internal/config/     YAML + 环境变量
   ├─ config.yaml          Windows 本地配置
   ├─ config.linux.yaml    Linux / 国产系统示例
   ├─ third_party/         内置 ffmpeg / mediamtx
   └─ data/                运行时数据库、录像、快照、导出、流媒体日志
```

## 4. 资源模型：单文件真的浪费吗？

**单文件本身不浪费。** Go 静态二进制不是“启动时把 20MB 全读进内存”：代码段由操作系统按页按需映射，实际常驻的是 Go 运行时、SQLite 页缓存、索引和连接。实测本机：

- `nvr-server.exe` 工作集约 **27 MB**，私有内存约 **59 MB**；
- 内置 `mediamtx` 工作集约 **61 MB**（独立进程，不在 nvr-server 内）；
- 每路 ffmpeg 只在录制/预览转码时存在，内存按分辨率和编码器变化。

所以把单二进制拆成多个服务，只能拆走这 27MB 控制面的一部分，却会新增：进程间协议、端口/权限、启动顺序、版本一致性、日志分散、升级回滚、systemd 多单元等成本。**当前规模不推荐拆。**

真正需要“按需”的是重资源模块，项目已经这样做了：

| 模块 | 生命周期 | 说明 |
| --- | --- | --- |
| HTTP / SQLite / WS | 常驻 | 控制面，很轻 |
| 录像 ffmpeg | 按录像计划 | `off` 不启动；`cont/schedule` 常驻拉流切片；`motion/alarm` 只常驻预录缓冲，事件触发才生成片段 |
| 预录环 `_prebuf` | 仅事件模式需要 | 2 秒一片、约 130 秒环形 |
| ONVIF 事件订阅 | 按 `events=true` 计划 | 每 30 秒 Sync，20 秒长轮询 |
| 预览转码 ffmpeg | 第一次 WHEP 时 | 有读者就续命，最后读者离开 3 分钟后退出 |
| 回放转码 ffmpeg | 点回放时 | 最多 3 路，超了返回 `429` |
| 导出任务 | 提交导出时 | 队列串行/限并发 |
| 网段扫描 | 点扫描时 | 不常驻 |
| MediaMTX | 进程启动时托管 | 约 61MB；`mediamtx_autostart:false` 可交给外部 |

如果未来真要做“模块化”，正确方向是**按功能域拆服务**（多节点/多租户时拆 recorder、streaming），而不是把当前单机程序拆碎。现阶段保持单二进制 + 按需媒体进程即可。

可选的省资源开关：

- `media.preview_transcode: false`：预览改为“能直通就直通”，省 CPU，但 H.265/B 帧设备会重新断流，不推荐；
- `media.mediamtx_autostart: false`：MediaMTX 交给外部 systemd/Docker 管理；
- 减少同时上墙路数 / 降低预览分辨率，是最直接的 CPU 控制手段。

## 5. 运行与构建

### Windows 本地

```powershell
$env:Path = 'C:\Users\joker\sdk\go\bin;' + $env:Path
cd D:\CODE\NVRserver\backend
go build -o bin\nvr-server.exe .\cmd\nvr-server
.\bin\nvr-server.exe -config config.yaml
```

或直接：

```powershell
cd D:\CODE\NVRserver\backend
.\run.ps1
```

- 控制台：`http://127.0.0.1:8088`，默认 `admin/admin`。
- 端口：HTTP `8088`、MediaMTX RTSP `8554`、WebRTC/WHEP `8889`、管理 API `9997`。
- 工作目录必须是 `backend`（配置里的相对路径按配置文件目录解析，但内置依赖查找依赖工作目录）。

### Linux / NAS

```bash
cd backend
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/nvr-server-linux-amd64 ./cmd/nvr-server
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o bin/nvr-server-linux-arm64 ./cmd/nvr-server
```

部署时同时需要：`nvr-server`、`ffmpeg`、可选 `ffprobe`、`mediamtx`、前端三个文件（`index.html/app.js/style.css/data.js`）。systemd 示例见 `deploy/nvr-server.service`。

### 测试与静态检查

```bash
cd backend
go test ./... -count=1
go vet ./...
gofmt -w ./internal ./cmd
node --check ../app.js
```

## 6. 数据与存储布局

SQLite 表：`roles/users/sessions/devices/record_rules/segments/alarms/logs/export_tasks/disks/settings`。

录像目录（`storage.record_roots` 可多个盘）：

```text
<root>/YYYY-MM-DD/CHxx/HHMMSS.mp4        连续录像，默认 10 分钟一片
<root>/YYYY-MM-DD/CHxx_EV/HHMMSS.mp4     事件片段，含事前 30 秒 + 事后 30 秒
<root>/_prebuf/CHxx/seg_%05d.mp4         2 秒环形预录，约 130 秒
<snapshot_root>/YYYY-MM-DD/CHxx_HHMMSS.jpg
<snapshot_root>/_still/
<export_root>/...
```

关键规则：

- 连续分片写完后才入 `segments` 索引；正在写的 MP4 在 Windows 上 mtime 不更新是正常的。
- `indexRecent()` 每分钟把每路最近几个已封口且 `MP4Complete` 的分片补索引，解决“有文件但回放看不到”。
- 报警快照保留 **7 天**，`cleanupSnapshots()` 启动时先跑一次，之后每小时一次。
- 多盘用 `volmgr.PickFor` + `recorder.needGB`；空间不足不硬截当前分片，等新分片边界再换盘。
- 事件片段文件名回推到事件前 30 秒（14:00:00 触发 → `135930.mp4`），写完立即入索引。
- `pre_sec` 合法范围 0–30；改成不同值会重建预录环。

## 7. 关键业务不变量

### 7.1 实时预览（WHEP）

- 前端每路一个 `RTCPeerConnection`，媒体流来自 `POST /api/preview/{ch}/whep`。
- 后端把 SDP 转发给 MediaMTX，**不用 ReverseProxy**；拿到完整 answer 再写回。
- MediaMTX 未出帧时后端返回 **425 Too Early + `Retry-After: 1`**，前端短延迟重试，不阻塞其它通道。
- WHEP 应答里的 `Location` 通过 `X-Whep-Location` 带回前端；切页/关窗时 `DELETE /api/preview/{ch}/whep?loc=...` 释放会话。
- 预览统一转码：960 宽、H.264 main、`-bf 0`、`-g 40`、约 1200k。**不要去掉 `-bf 0`**。
- 转码进程巡检必须查 MediaMTX `readers`：有读者就续命，查询失败时保守不杀；最后读者离开 3 分钟后才退出。
- 前端：每路独立状态机、指数退避、6 秒画面不动看门狗、首屏最多 2 路并发、隐藏/切页释放、全屏复用同一 `MediaStream`。

### 7.2 报警与事件

- ONVIF `PropertyOperation=Initialized` 只在订阅建立后 **5 秒内**当初始快照丢弃；之后必须当真实事件处理（DM36X 会持续用 Initialized 上报运动）。
- 同通道同一大类事件（`motion` / `alarm`）**60 秒**内只落一条报警；窗口必须大于 30 秒事件录像，否则片段永远收不了尾。
- 单段事件录像最长 **5 分钟**（`maxEventSpan`），防止持续运动无限延长。
- 移动侦测报警 `level=warning`，其它 `level=alarm`；前端黄色“警告”/红色“报警”。
- 旧报警 `alarms.ch` 可能是设备名而不是 `CHxx`；回放匹配要同时支持 `CHxx` 精确匹配和 `meta.ip` 兜底。
- `POST /api/events/{ch}/test` 会写真实报警和事件片段，仅联调用，用完必须清理。

### 7.3 前端

- 入口是 `app.js` 的 `init()`；`go(page)` 切页。
- 顶部提示统一 `toast()`，不要用底部文字。
- 移动端断点已有响应式规则；改布局要同时看 1/4/9/16 分屏和手机宽度。
- 当前已知取舍：主/子码流按钮只影响 OSD 文案，预览统一走 960 转码；PTZ/音频开关是 UI 占位，未接 ONVIF PTZ/对讲。改之前先确认是否要补后端能力。

## 8. API 速查

认证：`POST /api/auth/login`，之后带 session cookie。

| 领域 | 接口 |
| --- | --- |
| 设备 | `GET/POST /api/devices/`、`GET/PUT/DELETE /api/devices/{id}`、`POST /api/devices/{id}/snapshot`、`POST /api/devices/{id}/test`、`POST /api/devices/{id}/onvif/resolve` |
| 预览 | `POST/DELETE /api/preview/{ch}/whep` |
| 录像计划 | `GET /api/record/rules`、`GET/PUT /api/record/rules/{ch}`、`PUT /api/record/rules` |
| 事件 | `GET /api/events/status`、`POST /api/events/{ch}/test` |
| 回放 | `GET /api/playback/segments?ch=&date=`、`GET /api/playback/stream?path=&q=&t=`、`POST /api/playback/snapshot`、`GET /api/playback/export` |
| 导出 | `GET/POST /api/exports/`、`DELETE /api/exports/{id}`、`GET /api/exports/{id}/download` |
| 存储 | `GET /api/storage/`、`PUT /api/storage/policy`、`POST/DELETE /api/storage/disks`、`POST /api/storage/scan` |
| 报警 | `GET /api/alarms/`、`POST /api/alarms/{id}/ack`、`POST /api/alarms/ack-all` |
| 日志 | `GET /api/logs?limit=`、`DELETE /api/logs/` |
| 用户/角色 | `GET/POST /api/users/`、`GET/PUT /api/roles/` |
| 系统 | `GET /api/health`、`GET /api/sys/info`、`GET/PUT /api/sys/settings`、`GET/PUT /api/net` |

WebSocket：`/ws/{topic}`，报警 topic 为 `alarms`，前端据此即时刷新。

## 9. 常见故障 → 先看哪里

| 现象 | 优先检查 |
| --- | --- |
| 预览几十秒/几分钟后消失 | `data/mediamtx/server.log` 是否有 `B-frames`；转码进程是否被巡检杀掉；`preview_transcode` 是否为 true |
| 某路预览黑屏/一直转圈 | `/api/events/status` 与 MediaMTX 日志；WHEP 是否 425/400；摄像头 RTSP 是否可达 |
| 部分摄像头出画面慢 | 是否多路同时冷启动；检查 `ffmpeg-chXX.log`；首屏并发是否被改大 |
| 回放看不到刚录的片段 | 分片是否封口、`MP4Complete`、`indexRecent` 日志、`segments` 是否有记录 |
| 移动侦测不报警 | `/api/events/status` 的 `state/events/last_ts`；摄像头侧移动侦测开关/区域；是否被 60 秒去重 |
| 移动侦测只有告警没有录像 | 预录/事件录像日志里的 ffmpeg 退出原因；ffmpeg 版本与 RTSP 读超时参数是否匹配（老版本只能用 `-stimeout`，新版本才是 `-timeout`，见 `recorder/rtsp_opts.go`）；`_prebuf/CHxx` 是否有切片 |
| 报警串到别的通道 | `alarms.ch` 是否是设备名；按 `meta.ip` 兜底匹配 |
| 服务起不来/预览全挂 | 端口 8088/8554/8889/9997 是否被占；`third_party` 下 ffmpeg/mediamtx 是否存在；`/api/health` |
| 磁盘满/不切盘 | `GET /api/storage/` 的 roots/free；`min_free_gb`、`overwrite_percent`、`volmgr` 日志 |

常用命令：

```powershell
(Invoke-WebRequest 'http://127.0.0.1:8088/api/health' -UseBasicParsing).Content
Get-Content D:\CODE\NVRserver\backend\data\mediamtx\server.log -Tail 40
Get-Content D:\CODE\NVRserver\backend\data\mediamtx\ffmpeg-ch14.log -Tail 30
Get-CimInstance Win32_Process -Filter "Name='ffmpeg.exe'" | Select-Object ProcessId,CommandLine
```

## 10. 改动工作流

1. 先定位：`Grep` 相关 handler/manager，读完整函数，不要只看片段。
2. 改后端：保持包边界；配置新增字段要同时改 `defaults()`、YAML 示例、README。
3. 改前端：`app.js` 没有构建步骤，改完必须 `node --check`；涉及接口先看 `api` 封装和错误处理。
4. 格式化/测试：`gofmt`、`go test ./...`、`go vet ./...`。
5. 部署 Windows：构建 `bin\nvr-server-new.exe` → 停 `nvr-server,ffmpeg` → 覆盖 `bin\nvr-server.exe` → 启动 → 等 12–20 秒 → 查 `/api/health`。
6. 浏览器实测：登录 → 预览/回放/报警对应页面；必要时用 CDP 脚本抓 `connectionState/currentTime`。
7. 更新 `README.md` 和本文件（如果改变了架构/接口/运维方式）。
8. 需要交付 NAS 时重建 Linux amd64/arm64，并注明是否包含最新改动。

## 11. 已知限制 / 后续方向

- 单机单实例；没有多节点调度、租户隔离。要做集群时再拆 recorder/streaming，不要现在拆。
- 主/子码流切换未真正改变取流路径；预览固定 960 转码。需要“单画面高清”时应增加 `main` / `sub` 两条 MediaMTX path，而不是改现有 `chXX`。
- PTZ、预置位、音频监听/对讲是 UI 占位，未接 ONVIF PTZ / G.711。
- MediaMTX 启动即常驻（约 61MB）。若极致省内存，可做“首次预览再拉起 + 空闲 15 分钟退出”，但要同步改 `/api/health` 的可用性语义和前端探测逻辑。
- 预览转码是 CPU 换兼容性；16 路上墙前应评估 NAS CPU，必要时限制同时上墙路数或改用摄像头子码流直通。
- 浏览器不支持 H.265，统一转码是当前最稳方案；不要为了省 CPU 直接 copy H.265 流。

## 12. 完成定义（DoD）

- [ ] `go test ./...` 与 `go vet ./...` 通过；`app.js` 通过 `node --check`。
- [ ] `/api/health` 为 `ok`，相关组件为 `true`。
- [ ] 改动的页面在 1/4 分屏和手机宽度下都能用。
- [ ] 没有写死计数、没有泄露密码、没有删除用户数据。
- [ ] README/agent.md 已同步；Linux 包如需要已重建。
- [ ] 交付说明写清“改了什么、验证了什么、还有什么限制”，不夸大。
