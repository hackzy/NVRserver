# NAS NVR · 网页版录像管理系统（B/S 架构）

配套界面原型：`nas-nvr-console.html`（单文件，浏览器直接打开）。
本文件是架构与部署说明书，配置片段可直接复制落地。

---

## 一、整体架构

```
摄像机(ONVIF/RTSP) → 流媒体层(MediaMTX + ffmpeg) → 业务层(Go API/WS) → 数据层(SQLite + NAS 磁盘池)
                                                        ↑
                                          展现层(Vue3 SPA，PC/手机浏览器)
                                            ↑ Nginx 反代 + TLS（可选外网）
```

| 层 | 职责 | 关键实现 |
| --- | --- | --- |
| 接入层 | 设备发现、鉴权、拉流 | ONVIF WS-Discovery、RTSP over TCP、断线指数退避重连（1→30s） |
| 流媒体层 | 转封装、切片、分发 | MediaMTX（RTSP→WebRTC/WHEP、HLS）、ffmpeg（切片/转码/抽帧） |
| 业务层 | 通道、录像计划、回放、导出、报警、权限 | Go 1.22 + chi + WebSocket，单进程多协程 |
| 数据层 | 索引与文件 | SQLite（WAL）存通道/任务/日志/片段索引；录像与快照写 NAS 磁盘卷 |
| 展现层 | 全部人机交互 | Vue3 + Vite SPA，无任何桌面客户端 |

三条关键链路：

- **写**：IPC → RTSP 拉流 → 10 分钟切片（`-c copy` 不重编码）→ 磁盘卷 → 索引入库
- **预览读**：浏览器 ← WebRTC/WHEP ← MediaMTX ← 服务端 H.264 转码（960 宽、无 B 帧）← IPC
- **回放读**：时间轴 → 索引查询 → 按需转封装 fMP4 → HTTP 分段流

核心取舍：**预览统一转码成低码率 H.264（无 B 帧）**，保证浏览器兼容与长时间稳定；回放不做软解，单路内存约 30–45 MB。只有导出才转原画质。

## 二、技术选型

| 组件 | 选型 | 理由 |
| --- | --- | --- |
| 流媒体 | MediaMTX 1.9 + ffmpeg 6 | Go 单二进制、常驻内存低，原生 RTSP→WebRTC/HLS |
| 后端 | Go 1.24+ + chi + WebSocket | 协程适合百路长连接，可交叉编译 x86/ARM NAS；实现见 `backend/` |
| 数据库 | SQLite 3（WAL） | 零运维、随 NAS 文件存放，按天分表避免锁竞争 |
| 前端 | Vue 3 + Vite + Pinia | SPA，路由懒加载，移动端自适应 |
| 播放 | WHEP(WebRTC) / fMP4 MSE | 预览追低延迟，回放走 HTTP 分段，兼容 iOS Safari |
| 部署 | Docker Compose 或 二进制 + systemd | 群晖/威联通优先容器，通用 Linux 用 systemd |

## 三、模块设计

| 模块 | 核心职责 | 关键接口 | 存储依赖 |
| --- | --- | --- | --- |
| 设备接入 | ONVIF 发现、RTSP 手填、批量添加、凭据、重连 | `GET /api/devices` `POST /api/devices/scan` | devices 表 |
| 实时预览 | 1/4/9/16 分屏、拖拽换位、自动重连、全屏复用、PTZ、截图、对讲 | `POST /api/preview/:ch/whep`、`DELETE` 释放会话 | 服务端 H.264 转码（约 1.2 Mbps/路） |
| 录像策略 | 定时 / 移动侦测 / 报警触发，预录后录 | `PUT /api/record/rules` | record_rules 表 |
| 录像回放 | 时间轴片段、按时间/通道/类型筛选、0.25–16×、单帧 | `GET /api/playback/segments` | rec_YYYYMMDD |
| 录像导出 | 任务队列、ffmpeg 转码、进度回显、截图同发、下载 | `POST /api/exports` `WS /ws/tasks` | export_tasks 表 |
| 存储管理 | 目录绑定、多盘轮巡、容量检测、自动覆盖、告警 | `GET /api/storage` `PUT /api/storage/policy` | storage 表 |
| 报警中心 | 移动/越界/遮挡/硬盘告警、快照、WS 弹窗 | `WS /ws/alarms` | alarms 表 + 快照目录 |
| 日志中心 | 上下线/录像/导出/登录/配置，180 天滚动 | `GET /api/logs?type=&q=` | logs 表 |
| 用户权限 | 账号/角色/模块级权限矩阵、bcrypt、登录锁定 | `GET /api/users` `PUT /api/roles` | users / roles |
| 网络配置 | 端口、HTTPS、CORS 白名单、设备网关、并发上限 | `PUT /api/net` | config.yaml |
| 系统设置 | 重启、开机自启、NTP、组件健康 | `POST /api/sys/restart` `GET /api/health` | systemd/容器 |

## 四、存储与索引

```
/volume1/nvr_rec/
├─ 2026-12-07/
│  ├─ CH01/  08-00-00.mp4  08-10-00.mp4 …
│  └─ CH04/  13-02-11.m4s  13-03-11.m4s …   # 事件片段
├─ 2026-12-06/ …
└─ index.sqlite                            # 片段索引（可从文件重建）
/volume1/nvr_snap/2026-12-07/CH04_142207.jpg
/volume1/share/export/EX-2041.mp4
```

- 分片 10 分钟；索引表 `rec_20261207(ch, start, end, type)`
- 覆盖规则：占用 ≥90% 按目录 LRU 删最旧
- 盘位策略：按通道轮巡 / 剩余空间优先
- 断电只会损坏当前分片，历史回放不受影响

## 五、容量规划

| 单路码率 | 每小时 | 每日 | 8 路 · 30 天 |
| --- | --- | --- | --- |
| 1024 kbps | 0.45 GB | 10.8 GB | 2.6 TB |
| 2048 kbps | 0.90 GB | 21.6 GB | 5.2 TB |
| 4096 kbps | 1.80 GB | 43.2 GB | 10.4 TB |

内存经验值：转封装 ≈ 40 MB/路 + 后端常驻 200 MB；8 路约 550 MB。建议磁盘预留 20% 余量。

## 六、部署步骤

1. **建目录**：`/volume1/nvr_rec`（录像）、`/volume1/nvr_snap`（快照）、`/volume1/share/export`（导出），录像目录仅系统账号可读写。
2. **固定 NAS IP**：路由器绑定静态 DHCP（如 192.168.1.10），NAS 与摄像机同二层网段。
3. **部署**：群晖 Container Manager → 项目 → 指向 `/volume1/docker/nvr` 的 compose；通用 Linux 用下方 systemd。
4. **初始化**：访问 `http://NAS_IP:8088`，用 `.env` 管理员密码登录，自动建库。
5. **接设备**：设备管理 → 局域网搜索 → 批量添加；私有协议用手动 RTSP。
6. **配策略**：绑定录像目录、开启自动覆盖（90%）与多盘轮巡，为各通道选录像计划。
7. **开机自启**：容器靠 `restart: unless-stopped` + NAS 开机启动项；二进制执行 `systemctl enable nvr-web`。重启验证通道自动恢复。
8. **外网（可选）**：只映射 443/8443 到反向代理，启用 HTTPS 与登录锁定；**不要**暴露 RTSP 554。

## 七、可运行配置

### docker-compose.yml（`/volume1/docker/nvr/docker-compose.yml`）

```yaml
services:
  nvr:
    image: ghcr.io/your-org/nvr-nas:2.4.1     # 替换为实际镜像
    container_name: nvr
    restart: unless-stopped                   # NAS 重启后自动拉起
    network_mode: host                        # 直连摄像机网段，免 NAT 打洞
    environment:
      TZ: Asia/Shanghai
      NVR_PORT: "8088"
      NVR_RTSP_PORT: "8554"
      NVR_DB: /data/nvr.db
      NVR_RECORD_ROOT: /record
      NVR_SNAPSHOT_ROOT: /snapshot
      NVR_EXPORT_ROOT: /export
      NVR_MAX_STREAMS: "12"                   # 同时拉流上限，按内存调整
      NVR_ADMIN_PASSWORD: ${NVR_ADMIN_PASSWORD:?请在 .env 设置}
    volumes:
      - /volume1/docker/nvr/data:/data
      - /volume1/nvr_rec:/record
      - /volume1/nvr_snap:/snapshot
      - /volume1/share/export:/export
    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://192.168.1.10:8088/api/health"]
      interval: 30s
      timeout: 5s
      retries: 3
      start_period: 20s
```

### .env（`chmod 600`）

```ini
NVR_ADMIN_PASSWORD=ChangeMe_Str0ng!
ACME_EMAIL=you@example.com
ACME_DOMAIN=nvr.example.com
```

### nvr-web.service（`/etc/systemd/system/nvr-web.service`）

```ini
[Unit]
Description=NAS NVR Web Service
Documentation=http://192.168.1.10:8088
After=network-online.target remote-fs.target
Wants=network-online.target

[Service]
Type=simple
User=nvr
Group=nvr
WorkingDirectory=/opt/nvr
EnvironmentFile=/etc/nvr/config.env
ExecStart=/opt/nvr/nvr-server serve --config /etc/nvr/config.yaml
Restart=always
RestartSec=5s
LimitNOFILE=65536
MemoryMax=2G
OOMScoreAdjust=-500
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/volume1/nvr_rec /volume1/nvr_snap /volume1/share/export /var/lib/nvr

[Install]
WantedBy=multi-user.target
```

```bash
sudo useradd -r -s /usr/sbin/nologin nvr
sudo mkdir -p /opt/nvr /etc/nvr /var/lib/nvr
sudo cp nvr-server /opt/nvr/ && sudo chmod +x /opt/nvr/nvr-server
sudo cp config.yaml /etc/nvr/ && sudo cp nvr-web.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now nvr-web      # enable 即开机自启
sudo systemctl status nvr-web --no-pager
```

### nginx.conf（反代 + TLS，`/etc/nginx/conf.d/nvr.conf`）

```nginx
server {
    listen 443 ssl http2;
    server_name nvr.example.com;

    ssl_certificate     /etc/nginx/certs/fullchain.pem;
    ssl_certificate_key /etc/nginx/certs/privkey.pem;
    client_max_body_size 0;

    add_header X-Frame-Options SAMEORIGIN always;
    add_header X-Content-Type-Options nosniff always;

    location / {                       # Web 控制台 + REST
        proxy_pass http://192.168.1.10:8088;
        proxy_http_version 1.1;
        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade           $http_upgrade;
        proxy_set_header Connection        "upgrade";
        proxy_read_timeout 3600s;      # 长连接录像推流
        proxy_buffering off;
    }

    location /whep/ {                  # MediaMTX WebRTC 出流
        proxy_pass http://192.168.1.10:8889/;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_buffering off;
    }
}
```

## 八、部署前校验

```bash
# 1) 摄像机 RTSP 可达性（不解码）
ffprobe -v error -rtsp_transport tcp -select_streams v:0 \
  -show_entries stream=codec_name,width,height,avg_frame_rate \
  -of default=nw=1 \
  "rtsp://admin:pass@192.168.1.64:554/Streaming/Channels/101"

# 2) ONVIF 局域网发现（pip install WSDiscovery）
python3 - <<'PY'
from wsdiscovery.discovery import ThreadedWSDiscovery as D
d = D(); d.start()
for s in d.searchServices(types="dn:NetworkVideoTransmitter"):
    print(s.getXAddrs())
d.stop()
PY

# 3) 转封装切片录制（-c copy，CPU 占用最低）
ffmpeg -hide_banner -rtsp_transport tcp -i "$RTSP" -c copy \
  -f segment -segment_time 600 -reset_timestamps 1 -strftime 1 \
  "/volume1/nvr_rec/$(date +%F)/CH01/%H%M%S.mp4"

# 4) 健康检查
curl -s http://192.168.1.10:8088/api/health | jq .
```

## 九、开机自启矩阵

| 平台 | 方式 | 要点 |
| --- | --- | --- |
| 群晖 DSM 7 | Container Manager 项目 | `restart: unless-stopped` + 勾选开机自动启动 |
| 威联通 QTS | Container Station | 应用设置→自动启动；或 `autorun.sh` 拉起 compose |
| 通用 Linux NAS | systemd | `systemctl enable --now nvr-web` |
| OpenWrt / 软路由 | init.d + procd | 守护进程 + 崩溃重启 |

共同前提：容器使用 `network_mode: host` 或加入摄像机同网段 macvlan，否则无法直连 RTSP 554。

## 十、后端实现（`backend/`）

Go 后端已落地，承担 REST/WebSocket 业务、ffmpeg 切片录制、文件索引回放、导出队列、
报警与权限；同时把控制台（`index.html + app.js`）内联后托管在同一端口。

```bash
cd backend
go build -o bin/nvr-server ./cmd/nvr-server        # Windows 为 nvr-server.exe
./bin/nvr-server -config config.yaml               # 默认 :8088
make linux-amd64 linux-arm64                       # 交叉编译 NAS 版本
```

- `GET /api/health` 免登录；其余接口需会话（Cookie `nvr_session` 或 Bearer Token）
- 未登录访问 `/` 返回登录页；账号密码存 SQLite，bcrypt 哈希 + 失败锁定
- 权限矩阵七个模块：实时预览 / 录像回放 / 录像导出 / 设备配置 / 存储策略 / 用户管理 / 系统设置
- 录像落盘 `record_root/YYYY-MM-DD/CHxx/HHMMSS.mp4`，索引可随时从文件重建
- WebSocket：`/ws/alarms`、`/ws/tasks`、`/ws/channels`
- 首次启动写入 8 路演示通道；`media.record_enabled: true` 后才会真正拉起 ffmpeg

控制台页面已与上述接口全量对接（预览走 WHEP、回放走片段索引 + `<video>`、导出走任务队列
与 WebSocket 进度、设备/存储/报警/日志/用户/网络/系统全部读写数据库），权限矩阵控制导航可见性。
预览依赖 MediaMTX、录制与导出依赖 ffmpeg，两者缺一时页面会明确提示，不会伪造成功状态。

完整接口表、配置项、Docker 构建与安全说明见 `backend/README.md`。

---

> 说明：`nas-nvr-console.html` 仍是可双击打开的单文件演示版（模拟数据）；
> 通过后端访问 `http://NAS_IP:8088/` 时，页面由服务端注入 SQLite 实时数据，
> 通道、磁盘、日志、报警、权限矩阵均来自数据库，所有增删改操作都写入后端。
> 唯一未接入的是 ONVIF PTZ 云台指令（界面会提示未接入），如需可在此基础上补 `/api/ptz/{ch}`。
