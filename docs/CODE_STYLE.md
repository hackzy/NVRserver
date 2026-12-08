# 代码规范与模块划分

本文档约定 NVRserver 的命名、注释、模块边界和验证方式。重构目标是**行为不变**：接口、数据库结构、页面交互和部署方式都保持原样。

## 总体约定

- Go 与 JavaScript 的标识符统一使用英文，业务说明和注释使用中文。
- 变量名描述“是什么”，函数名描述“做什么”；避免 `data`、`tmp`、`obj` 这类无信息量命名。
- 一个函数只做一件事；超过约 80 行时优先拆成私有辅助函数。
- 导出的类型、函数和跨模块接口必须有注释；复杂分支解释“为什么”，不重复代码表面含义。
- 不引入新的框架、构建工具或运行时依赖，避免重构改变部署形态。

## Go 后端

### 目录职责

| 目录 | 职责 |
| --- | --- |
| `backend/cmd/nvr-server` | 进程入口、配置加载、依赖组装、优雅退出 |
| `backend/internal/api` | HTTP/WebSocket 接口、鉴权、静态页面托管 |
| `backend/internal/recorder` | 录像、预录缓冲、事件片段、抓图 |
| `backend/internal/mediamtx` | MediaMTX 子进程与按通道取流路径 |
| `backend/internal/onvif` | ONVIF 设备能力、事件订阅 |
| `backend/internal/store` | SQLite 持久化，按领域拆分文件 |
| `backend/internal/media` | 录像索引、导出、磁盘工具 |
| `backend/internal/netscan` | ONVIF WS-Discovery 局域网发现 |

### 命名

- 包名使用小写单词，不用下划线或复数。
- 构造函数使用 `NewXxx`；接口实现使用具体名词，不用 `Manager2`、`Helper`。
- `Server` 的依赖字段按实际职责命名：`store`、`indexer`、`recorder`、`exporter`，不再使用 `st`、`idx`、`rec`、`exp`。
- 方法接收者保持短名：`Server` 用 `s`，`Manager` 用 `m`；这是 Go 的惯例，不属于不规范命名。
- 局部变量优先使用领域词：`device`、`rule`、`segment`、`channel`、`profile`，避免单字母变量承载业务含义。

### 注释

- 每个包至少有一段包注释，说明该包解决什么问题。
- 导出类型和导出函数使用 `// Name ...` 形式。
- 对并发、重试、文件写入、时间边界等容易出错的逻辑，注释解释约束和原因。
- 不为显而易见的赋值写重复注释。

### 大文件拆分

原 `api/devices.go`、`api/playback.go`、`recorder/manager.go`、`mediamtx/manager.go` 已按职责拆分：

- 设备：`devices_crud.go`、`devices_discovery.go`、`devices_preview.go`、`devices_rules.go`
- 回放：`playback_segments.go`、`playback_stream.go`、`playback_snapshot.go`、`playback_export.go`、`playback_helpers.go`
- 录像：`types.go`、`manager.go`、`recording_worker.go`、`event_recording.go`、`storage.go`、`prebuffer.go`、`snapshot.go`
- 流媒体：`types.go`、`manager.go`、`paths.go`、`janitor.go`、`info.go`、`http.go`

拆分只移动代码，不改变函数签名和调用关系。

## 前端

`web/js/` 是源文件，按功能域和加载顺序命名：

```text
web/js/
  00-utils.js
  01-api.js
  02-state.js
  03-navigation.js
  04-preview.js
  05-playback.js
  06-schedule-events.js
  07-export.js
  08-devices.js
  09-storage.js
  10-alarms.js
  11-logs.js
  12-users.js
  13-network.js
  14-settings.js
  15-main.js
```

`scripts/build-frontend.ps1` 会按文件名顺序合并为根目录 `app.js`。这样做是为了保持 `index.html` 的单脚本加载方式不变，同时让源码可以按领域维护。修改前端时只改 `web/js/`，然后执行：

```powershell
.\scripts\build-frontend.ps1
node --check app.js
```

### 命名

- DOM 查询使用 `queryOne` / `queryAll`，不再使用 `$` / `$$`。
- 格式化函数使用完整动词：`formatShortTimestamp`、`formatFullTimestamp`、`formatGigabytes`。
- API 客户端统一命名为 `apiClient`，错误处理统一为 `handleAPIError`。
- 业务函数保留领域前缀：`pb*` 表示 playback，`whep*` 表示预览连接；新增函数应使用完整单词，例如 `playbackLoadSegments`。

## 验证

后端：

```powershell
cd backend
go test ./...
go vet ./...
go build ./cmd/nvr-server
```

前端：

```powershell
.\scripts\build-frontend.ps1
node --check app.js
```

仓库根目录的 `app.js` 是生成产物，提交时同时提交 `web/js/` 源文件和生成后的 `app.js`。