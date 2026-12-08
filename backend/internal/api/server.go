// Package api 提供 REST/WebSocket 接口并托管前端控制台。
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"nvrserver/internal/config"
	"nvrserver/internal/events"
	"nvrserver/internal/media"
	"nvrserver/internal/mediamtx"
	"nvrserver/internal/recorder"
	"nvrserver/internal/store"
	"nvrserver/internal/volmgr"
	"nvrserver/internal/ws"
)

type Server struct {
	config    *config.Config
	store     *store.Store
	hub       *ws.Hub
	indexer   *media.Indexer
	recorder  *recorder.Manager
	exporter  *media.Exporter
	startedAt time.Time
	version   string

	// Restart 由 main 注入，用于优雅退出后由 systemd/容器拉起。
	Restart func()

	// Vol 是多录像目录（多块硬盘）管理器，由 main 注入。
	Vol *volmgr.Manager

	// MediaMTX 由 main 注入'，用于动态登记通道取流路径并托管内置流媒体进程。
	MediaMTX *mediamtx.Manager

	// Events 由 main 注入，用于查看 ONVIF 事件订阅状态与手动测试触发。
	Events interface {
		Status() []events.ChannelStatus
		Test(ch int64) (map[string]any, error)
		Sync()
	}

	loginMu   sync.Mutex
	loginHits map[string][]time.Time
	router    http.Handler

	// pbSem 限制同时进行的回放转码（每路约占 1 个核心），避免拖动时间轴时刷出多个 ffmpeg。
	pbSem chan struct{}

	// hlsMu/hlsSessions 管理手机端按需 HLS 回放会话。
	hlsMu       sync.Mutex
	hlsSessions map[string]*playbackHLSSession
}

func New(cfg *config.Config, st *store.Store, hub *ws.Hub, idx *media.Indexer,
	rec *recorder.Manager, exp *media.Exporter, version string) *Server {
	s := &Server{
		config: cfg, store: st, hub: hub, indexer: idx, recorder: rec, exporter: exp,
		startedAt: time.Now(), version: version, loginHits: make(map[string][]time.Time),
		pbSem: make(chan struct{}, 3), hlsSessions: make(map[string]*playbackHLSSession),
	}
	s.router = s.routes()
	return s
}

func (s *Server) Handler() http.Handler { return s.router }

func (s *Server) routes() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(s.cors)
	r.Use(s.requestLog)

	r.Get("/api/health", s.health)
	// HLS 播放列表和分片按随机会话 ID 授权，不依赖浏览器给 video 请求带 Cookie。
	r.Get("/api/playback/hls/{id}/playlist.m3u8", s.playbackHLSPlaylist)
	r.Get("/api/playback/hls/{id}/{file}", s.playbackHLSFile)
	r.Post("/api/auth/login", s.login)
	r.Post("/api/auth/logout", s.logout)
	r.Get("/api/auth/me", s.me)

	r.Group(func(g chi.Router) {
		g.Use(s.requireAuth)
		g.Get("/ws/{topic}", s.handleWS)

		g.Route("/api/devices", func(d chi.Router) {
			d.Use(s.requirePerm("devices"))
			d.Get("/", s.listDevices)
			d.Post("/", s.createDevice)
			d.Post("/scan", s.scanDevices)
			d.Get("/{id}", s.getDevice)
			d.Put("/{id}", s.updateDevice)
			d.Delete("/{id}", s.deleteDevice)
			d.Post("/{id}/snapshot", s.snapshotDevice)
			d.Post("/{id}/test", s.testDevice)
			d.Post("/{id}/onvif/resolve", s.resolveDeviceStream)
		})

		g.With(s.requirePerm("preview")).Post("/api/preview/{ch}/whep", s.previewWHEP)
		g.With(s.requirePerm("preview")).Delete("/api/preview/{ch}/whep", s.previewWHEPClose)

		g.Route("/api/record", func(d chi.Router) {
			d.With(s.requirePerm("preview")).Get("/rules", s.listRules)
			d.With(s.requirePerm("preview")).Get("/rules/{ch}", s.getRule)
			d.With(s.requirePerm("devices")).Put("/rules/{ch}", s.putRule)
			d.With(s.requirePerm("devices")).Put("/rules", s.putRules)
		})

		g.Route("/api/events", func(e chi.Router) {
			e.Get("/status", s.eventsStatus)
			e.With(s.requirePerm("devices")).Post("/{ch}/test", s.eventsTest)
		})

		g.With(s.requirePerm("playback")).Get("/api/playback/segments", s.playbackSegments)
		g.With(s.requirePerm("playback")).Get("/api/playback/stream", s.playbackStream)
		// 手机端（iOS WebKit）对无长度 fMP4 不稳定，单独提供 HLS 转码路径。
		g.With(s.requirePerm("playback")).Post("/api/playback/hls", s.playbackHLSStart)
		g.With(s.requirePerm("playback")).Delete("/api/playback/hls/{id}", s.playbackHLSStop)
		g.With(s.requirePerm("playback")).Post("/api/playback/snapshot", s.playbackSnapshot)
		// 回放页选好起止时间后直接下载，不经过导出队列
		g.With(s.requirePerm("playback")).Get("/api/playback/export", s.playbackExport)

		g.Route("/api/exports", func(e chi.Router) {
			e.Use(s.requirePerm("export"))
			e.Get("/", s.listExports)
			e.Post("/", s.createExport)
			e.Delete("/{id}", s.deleteExport)
			e.Get("/{id}/download", s.downloadExport)
		})

		g.Route("/api/storage", func(d chi.Router) {
			d.Get("/", s.listStorage)
			d.With(s.requirePerm("storage")).Put("/policy", s.putStoragePolicy)
			d.With(s.requirePerm("storage")).Post("/disks", s.addDisk)
			d.With(s.requirePerm("storage")).Delete("/disks/{id}", s.deleteDisk)
			d.With(s.requirePerm("storage")).Post("/scan", s.refreshDisks)
		})

		g.Route("/api/alarms", func(a chi.Router) {
			a.Get("/", s.listAlarms)
			a.Post("/{id}/ack", s.ackAlarm)
			a.Post("/ack-all", s.ackAllAlarms)
			a.Post("/", s.createAlarm)
		})

		g.Route("/api/logs", func(l chi.Router) {
			l.Get("/", s.listLogs)
			l.With(s.requirePerm("sys")).Delete("/", s.clearLogs)
		})

		g.Route("/api/users", func(u chi.Router) {
			u.Use(s.requirePerm("users"))
			u.Get("/", s.listUsers)
			u.Post("/", s.createUser)
			u.Put("/{name}", s.updateUser)
			u.Delete("/{name}", s.deleteUser)
		})

		g.Route("/api/roles", func(u chi.Router) {
			u.Use(s.requirePerm("users"))
			u.Get("/", s.listRoles)
			u.Put("/{name}", s.putRole)
		})

		g.Post("/api/auth/password", s.changePassword)

		g.With(s.requirePerm("sys")).Get("/api/net", s.getNet)
		g.With(s.requirePerm("sys")).Put("/api/net", s.putNet)
		g.With(s.requirePerm("sys")).Get("/api/sys/info", s.sysInfo)
		g.With(s.requirePerm("sys")).Post("/api/sys/restart", s.sysRestart)
		g.With(s.requirePerm("sys")).Put("/api/sys/settings", s.putSysSettings)
		g.With(s.requirePerm("sys")).Get("/api/sys/settings", s.getSysSettings)
		g.With(s.requirePerm("sys")).Get("/api/sys/health/detail", s.healthDetail)
	})

	r.Get("/media/snap/*", s.serveSnapshot)
	r.Get("/login", s.serveLogin)
	r.Get("/*", s.static)
	return r
}

/* ---------------- 通用工具 ---------------- */

type apiError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func fail(w http.ResponseWriter, code int, msg string) {
	var body apiError
	body.Error.Code = strconv.Itoa(code)
	body.Error.Message = msg
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

func ok(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if v == nil {
		_, _ = w.Write([]byte(`{"ok":true}`))
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

func decodeJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func (s *Server) clientIP(r *http.Request) string {
	if s.config.Server.TrustProxy {
		if v := r.Header.Get("X-Real-IP"); v != "" {
			return v
		}
		if v := r.Header.Get("X-Forwarded-For"); v != "" {
			return strings.TrimSpace(strings.Split(v, ",")[0])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) cors(next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, o := range s.config.Server.CORSOrigins {
		allowed[strings.TrimRight(o, "/")] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && (allowed[origin] || origin == "http://"+r.Host || origin == "https://"+r.Host) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type,Authorization")
			w.Header().Set("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			log.Printf("%s %s %d %s", r.Method, r.URL.RequestURI(), ww.Status(), time.Since(start).Round(time.Millisecond))
		}
	})
}

/* ---------------- 鉴权 ---------------- */

type ctxKey int

const ctxSession ctxKey = 1

type session struct {
	User  *store.User
	Role  *store.Role
	Token string
}

func (s *Server) current(r *http.Request) *session {
	v, _ := r.Context().Value(ctxSession).(*session)
	return v
}

func bearer(r *http.Request) string {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	}
	if c, err := r.Cookie("nvr_session"); err == nil {
		return c.Value
	}
	if t := r.URL.Query().Get("token"); t != "" {
		return t
	}
	return ""
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearer(r)
		if token == "" {
			fail(w, http.StatusUnauthorized, "未登录")
			return
		}
		u, err := s.store.SessionUser(token)
		if err != nil {
			fail(w, http.StatusUnauthorized, "登录已过期，请重新登录")
			return
		}
		role, err := s.store.GetRole(u.Role)
		if err != nil {
			fail(w, http.StatusForbidden, "账号角色不存在")
			return
		}
		ctx := context.WithValue(r.Context(), ctxSession, &session{User: u, Role: role, Token: token})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) requirePerm(module string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sess := s.current(r)
			if sess == nil {
				fail(w, http.StatusUnauthorized, "未登录")
				return
			}
			if !sess.Role.Allowed(module) {
				fail(w, http.StatusForbidden, "当前角色没有该模块权限")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

/* ---------------- 中间件顺序说明 ---------------- */
// chi 的 With/Group 组合下，requireAuth 已在 Group 内统一挂载；
// 单条路由上的 requirePerm 依赖 group 先执行，故顺序正确。

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	topic := chi.URLParam(r, "topic")
	switch topic {
	case "alarms", "tasks", "channels":
	default:
		fail(w, http.StatusNotFound, "未知的订阅主题")
		return
	}
	s.hub.Serve(w, r, topic)
}

/* ---------------- 静态资源与控制台 ---------------- */

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		fail(w, http.StatusNotFound, "接口不存在")
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p == "" || p == "index.html" {
		s.console(w, r)
		return
	}
	clean := filepath.Clean(p)
	if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(s.config.WebRoot, clean)
	if fi, err := os.Stat(full); err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, full)
}

// console 把 index.html 模板与实时数据、脚本内联，输出单文件控制台。
// 未登录时先返回登录页，避免通道名/IP/报警等敏感信息泄露。
func (s *Server) console(w http.ResponseWriter, r *http.Request) {
	if s.sessionFrom(r) == nil {
		s.serveLogin(w, r)
		return
	}
	indexPath := filepath.Join(s.config.WebRoot, "index.html")
	raw, err := os.ReadFile(indexPath)
	if err != nil {
		http.Error(w, "控制台文件缺失: index.html", http.StatusInternalServerError)
		return
	}
	appJS, err := os.ReadFile(filepath.Join(s.config.WebRoot, "app.js"))
	if err != nil {
		http.Error(w, "控制台脚本缺失: app.js", http.StatusInternalServerError)
		return
	}
	css, err := os.ReadFile(filepath.Join(s.config.WebRoot, "style.css"))
	if err != nil {
		http.Error(w, "控制台样式缺失: style.css", http.StatusInternalServerError)
		return
	}
	html := string(raw)
	html = strings.Replace(html, "@@CSS@@", string(css), 1)
	html = strings.Replace(html, "@@DATA@@", s.liveDataJS(), 1)
	html = strings.Replace(html, "@@APP@@", string(appJS), 1)
	html = strings.Replace(html, "</body>", liveStatusScript+"\n</body>", 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(html))
}

// sessionFrom 从 Cookie/Bearer/查询参数解析当前登录用户。
func (s *Server) sessionFrom(r *http.Request) *store.User {
	token := bearer(r)
	if token == "" {
		return nil
	}
	u, err := s.store.SessionUser(token)
	if err != nil {
		return nil
	}
	return u
}

func (s *Server) serveLogin(w http.ResponseWriter, r *http.Request) {
	candidates := []string{
		filepath.Join(filepath.Dir(s.config.Path), "web", "login.html"),
		filepath.Join(s.config.WebRoot, "backend", "web", "login.html"),
	}
	for _, p := range candidates {
		if raw, err := os.ReadFile(p); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(raw)
			return
		}
	}
	http.Error(w, "登录页缺失", http.StatusInternalServerError)
}

func (s *Server) serveSnapshot(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/media/snap/")
	clean := filepath.Clean(rel)
	if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(s.config.Storage.SnapshotRoot, clean)
	if _, err := os.Stat(full); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, full)
}

func fmtTime(ts int64) string {
	if ts == 0 {
		return "—"
	}
	return time.Unix(ts, 0).Format("15:04:05")
}

// timeStr 用于导出任务时间范围显示。
func timeStr(ts int64) string {
	return time.Unix(ts, 0).Format("01-02 15:04")
}

func fmtSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
