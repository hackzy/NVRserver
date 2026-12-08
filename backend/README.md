# NVR Server（Go 后端）

NAS NVR 的业务后端：接入 ONVIF/RTSP 摄像机、按计划切片录像、建立文件索引、回放与导出、
报警/日志/用户权限管理，并把前端控制台（`index.html + app.js`）直接托管在同一端口。

- 语言：**Go 1.24+**（单二进制、协程模型、可交叉编译到 x86/ARM NAS，无 CGO）
- 存储：SQLite（WAL 模式，纯 Go 驱动 `modernc.org/sqlite`）
- 流媒体：ffmpeg 负责切片/转码/抽帧，MediaMTX 负责 WebRTC(WHEP) 预览
- 接口：REST + WebSocket，会话 Cookie / Bearer Token 双认证

## 目录结构

```
backend/
├─ cmd/nvr-server/main.go      进程入口：配置、DB、调度、HTTP、优雅退出
├─ internal/config/            YAML 配置 + 环境变量覆盖
├─ internal/store/             SQLite 建表与各业务表读写（设备/规则/片段/任务/用户…）
├─ internal/api/               REST 路由、鉴权、权限矩阵、控制台与登录页托管
├─ internal/recorder/          ffmpeg 拉流切片监管（指数退避 1s→30s）
├─ internal/media/             文件索引、容量覆盖、导出队列（进度回传）
├─ internal/netscan/           ONVIF WS-Discovery 局域网发现
├─ internal/ws/                WebSocket 主题广播（alarms / tasks / channels）
├─ web/login.html              登录页（未登录访问控制台时返回）
├─ config.yaml                 默认配置
└─ Dockerfile / Makefile
```

## 快速开始

```bash
# 1. 编译（Windows 产物为 exe）
go build -o bin/nvr-server ./cmd/nvr-server

# 2. 启动（默认 :8088，首次启动自动建库并创建 admin）
./bin/nvr-server -config config.yaml

# 3. 打开控制台
#    http://127.0.0.1:8088/          登录后进入实时预览
#    http://127.0.0.1:8088/api/health 健康检查（免登录）
```

初始管理员密码来自 `config.yaml` 的 `auth.admin_password`（默认 `ChangeMe_Str0ng!`），
**只在该账号首次创建时写入数据库**，登录后请立即在“用户管理”里修改。

## 配置要点

| 配置项 | 说明 |
| --- | --- |
| `server.listen` | 监听地址，默认 `:8088` |
| `server.cors_origins` | 允许跨域的前端来源，留空则只允许同源 |
| `web_root` | 前端目录，默认 `..`（即项目根，含 index.html/app.js/style.css） |
'| `storage.record_root` | 主录像目录（单目录写法，兼容旧配置），按 `YYYY-MM-DD/CHxx/HHMMSS.mp4` 落盘 |
| `storage.record_roots` | 录像目录数组，每一项当一块硬盘：按顺序写满切换，按盘各自清理最旧 |
| `storage.min_free_gb` | 切盘门槛：当前盘剩余低于该值就换下一块（全都不足时写剩余最多的一块） |'
| `storage.overwrite_enabled` | 达到阈值后按最旧优先覆盖，**确认目录无误再开启** |
| `media.record_enabled` | 是否真正拉起 ffmpeg 录制，接入摄像机后再打开 |
| `media.mediamtx_api / whep_base` | MediaMTX 控制接口与 WebRTC 出流地址 |

环境变量可覆盖：`NVR_PORT`、`NVR_DB`、`NVR_RECORD_ROOT`、`NVR_ADMIN_PASSWORD`、
`NVR_MAX_STREAMS`、`NVR_DEMO`、`NVR_RECORD_ENABLED` 等。

## API 一览

除 `/api/health` 与 `/api/auth/login` 外，全部需要会话（Cookie `nvr_session` 或
`Authorization: Bearer <token>`）。权限按“实时预览 / 录像回放 / 录像导出 / 设备配置 /
存储策略 / 用户管理 / 系统设置”七个模块校验。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/health` | 组件健康：DB、ffmpeg、MediaMTX、剩余空间 |
| POST | `/api/auth/login` | 登录，返回 token 并写 HttpOnly Cookie |
| GET | `/api/auth/me` | 当前用户与角色权限 |
| POST | `/api/auth/logout` | 退出登录 |
| POST | `/api/auth/password` | 修改自己的密码 |
| GET/POST | `/api/devices` | 通道列表（含录像计划与运行状态）/ 新增通道 |
| GET/PUT/DELETE | `/api/devices/{id}` | 通道详情 / 修改 / 删除 |
| POST | `/api/devices/scan` | ONVIF WS-Discovery 扫描（2.5s） |
| POST | `/api/devices/{id}/test` | TCP 连通性测试 |
| POST | `/api/devices/{id}/snapshot` | 实时抓图 |
| POST | `/api/preview/{ch}/whep` | 反向代理 MediaMTX WHEP 出流 |
| GET | `/api/record/rules` | 全部录像计划 |
| GET | `/api/record/rules/{ch}` | 单通道录像计划（含周计划 ranges、事件开关） |
| PUT | `/api/record/rules/{ch}` | 修改某通道计划（cont/schedule/motion/alarm/off，可带 `ranges`/`events`/`event_sec`/`pre_sec` 0–30） |
| PUT | `/api/record/rules` | 批量下发计划（body 为 `[{ch, mode, ranges, ...}]`） |
| GET | `/api/events/status` | ONVIF 事件订阅状态、设备支持的事件主题、最近事件 |
| POST | `/api/events/{ch}/test` | 手动触发一次事件（走真实报警 + 事件录像链路） |
| GET | `/api/playback/segments?ch=&date=` | 时间轴片段（当天秒偏移 + 文件路径）；`url` 默认带 `q=540`，另有 `orig_url` 原画；`type=alarm` 的点来自 alarms 表（20 秒宽、无 path，点它落到连续片段）；`level=warning` 表示移动侦测预警，`alarm` 表示需要人工处理的报警 |
| GET | `/api/playback/stream?path=&q=540\|720\|360\|orig&t=<秒>` | `q` 非 `orig` 时服务端实时转码低码率 H.264（默认 540p，最多 3 路并发）；`orig` 用原文件 + Range 直出（响应头 `X-Playback-Mode: direct`） |
| GET | `/api/playback/export?ch=&date=&from=&to=` | 起止时间为当天秒偏移，直接返回 mp4 附件下载（原文件 `-c copy`，临时文件下载后自动删除） |
| POST | `/api/playback/snapshot` | 指定时间点抽帧，body `{ch, path, off, still}`；`still=true` 存 `snap/_still/` 供单帧步进，不写操作日志 |
| GET/POST | `/api/exports` | 导出任务列表 / 新建导出 |
| DELETE | `/api/exports/{id}` | 删除任务与文件 |
| GET | `/api/exports/{id}/download` | 下载导出文件 |
| GET | `/api/storage` | 磁盘容量、录像索引统计、存储策略 |
| PUT | `/api/storage/policy` | 覆盖阈值 / 保留天数 / 切片时长 / `record_roots`（目录数组）/ `min_free_gb` |
| POST/DELETE | `/api/storage/disks[/{id}]` | 绑定 / 解绑存储目录 |
| GET | `/api/alarms` | 报警列表（`?unacked=1` 只看未确认）；返回 `level=warning`（移动侦测预警）/ `alarm`（需要人工处理的报警），`unacked` 为未确认总数 |
| POST | `/api/alarms/{id}/ack`、`/api/alarms/ack-all` | 单条 / 批量确认 |
| POST | `/api/alarms` | 外部事件源上报（同时 WS 弹窗） |
| GET | `/api/logs?type=&q=` | 日志检索（报警/导出/设备/录像/登录/配置） |
| GET/POST/PUT/DELETE | `/api/users[/{name}]` | 账号管理 |
| GET | `/api/roles`、PUT `/api/roles/{name}` | 角色权限矩阵 |
| GET/PUT | `/api/net` | 端口、HTTPS、CORS、网关 |
| GET/PUT | `/api/sys/settings` | NTP、开机自启 |
| GET | `/api/sys/info` | 主机、CPU、内存、Go 运行时、库大小 |
| POST | `/api/sys/restart` | 优雅退出并交由 systemd/容器拉起 |
| WS | `/ws/alarms`、`/ws/tasks`、`/ws/channels` | 报警/导出进度/通道状态推送 |

示例：

```bash
TOKEN=$(curl -s -X POST http://127.0.0.1:8088/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"name":"admin","password":"ChangeMe_Str0ng!"}' | jq -r .token)

curl -s -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8088/api/devices | jq '.[].device.name'
curl -s -H "Authorization: Bearer $TOKEN" \
  'http://127.0.0.1:8088/api/playback/segments?ch=1&date=2026-12-07' | jq '.total'
```

## 录像与索引链路

1. `recorder` 按通道启动 `ffmpeg -rtsp_transport tcp -c copy -f segment -segment_time 600`
   输出 `record_root/YYYY-MM-DD/CHxx/HHMMSS.mp4`，全程不重编码。
2. `indexer` 启动时全量扫描、之后每分钟增量扫描，把文件登记进 `segments` 表；
   索引丢失时可完全从文件重建。
3. 回放按 `ch + day` 查索引，HTTP Range 直接输出 MP4，不做转码；
   导出才调用 ffmpeg（`-c copy` 或 `H.264` 转码），进度经 WebSocket 推送。
4. 容量治理：`keep_days` 到期清理；开启 `overwrite_enabled` 后在超过阈值时
   按最旧片段覆盖，只删除录像根目录内匹配命名的文件。

## 安全

- 密码 bcrypt 加盐哈希；连续失败 `auth.max_fail` 次锁定 `auth.lock_minutes` 分钟。
- 会话 `HttpOnly + SameSite=Lax`，HTTPS 下自动加 `Secure`；服务端可随时吊销。
- 登录接口按 IP 限流（每分钟 12 次），WebSocket 校验 Origin。
- 回放/下载/导出路径均做根目录前缀校验，防目录穿越。
- 未登录访问控制台先返回登录页，避免通道与报警信息泄露。

## 构建与部署

```bash
make build            # 本机
make linux-amd64      # NAS x86_64
make linux-arm64      # ARM64 NAS / 树莓派
make test             # 单元测试
```

Docker：

```bash
docker build -t nvr-nas:2.5.0 .
docker run -d --name nvr --network host --restart unless-stopped \
  -e NVR_ADMIN_PASSWORD='ChangeMe_Str0ng!' \
  -v /volume1/docker/nvr/data:/app/data \
  -v /volume1/nvr_rec:/record -v /volume1/nvr_snap:/snapshot -v /volume1/share/export:/export \
  nvr-nas:2.5.0
```

> 镜像内置 ffmpeg；`--network host` 是为了直连摄像机 RTSP 554 与 ONVIF 组播发现。