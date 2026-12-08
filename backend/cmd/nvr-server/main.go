// nvr-server 是 NAS NVR 的后端主程序：
// ONVIF/RTSP 接入 + 切片录制 + 索引回放 + 导出 + 报警/日志/权限 + 静态控制台托管。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"nvrserver/internal/api"
	"nvrserver/internal/config"
	"nvrserver/internal/deps"
	"nvrserver/internal/events"
	"nvrserver/internal/media"
	"nvrserver/internal/mediamtx"
	"nvrserver/internal/recorder"
	"nvrserver/internal/store"
	"nvrserver/internal/volmgr"
	"nvrserver/internal/ws"
)

const version = "2.5.1"

func main() {
	configPath := flag.String("config", "config.yaml", "配置文件路径")
	listen := flag.String("listen", "", "覆盖监听地址，例如 :8088")
	showVer := flag.Bool("version", false, "打印版本号")
	fetchDeps := flag.Bool("fetch-deps", false, "下载内置依赖（ffmpeg / mediamtx）到 third_party/")
	flag.Parse()

	if *showVer {
		fmt.Println("nvr-server", version)
		return
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}
	if *listen != "" {
		cfg.Server.Listen = *listen
	}

	// 内置依赖：优先项目内 third_party/，其次程序同级 bin/，最后才找 PATH。
	if *fetchDeps {
		if err := fetchAll(cfg.ThirdParty); err != nil {
			log.Fatalf("下载依赖失败: %v", err)
		}
		return
	}
	ensureDeps(cfg)
	if err := cfg.EnsureDirs(); err != nil {
		log.Fatalf("准备目录失败: %v", err)
	}

	firstRun := false
	if _, err := os.Stat(cfg.DBPath); os.IsNotExist(err) {
		firstRun = true
	}

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("初始化数据库失败: %v", err)
	}
	defer st.Close()

	if err := st.Seed(cfg.Auth.AdminPassword, cfg.Media.Demo); err != nil {
		log.Fatalf("写入初始化数据失败: %v", err)
	}
	st.CleanupSessions()
	st.ResetRunningExports()
	ensureDisks(st, cfg)

	hub := ws.NewHub(originAllowed(cfg))
	vol := volmgr.New(cfg, st)
	idx := media.NewIndexer(st, cfg, vol)
	rec := recorder.NewManager(st, cfg, idx, hub, vol)
	exp := media.NewExporter(st, cfg, hub)
	evt := events.NewManager(st, rec, hub, cfg.Storage.SnapshotRoot)
	srvAPI := api.New(cfg, st, hub, idx, rec, exp, version)
	srvAPI.Vol = vol
	srvAPI.Events = evt

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// 内置流媒体：自动拉起 mediamtx，预览不再依赖用户自己部署。
	mtx := mediamtx.New(mediamtx.Options{
		Binary:           cfg.Media.MediaMTXBin,
		DataDir:          filepath.Join(filepath.Dir(cfg.DBPath), "mediamtx"),
		APIAddr:          apiHost(cfg.Media.MediaMTXAPI, 9997),
		RTSPAddr:         cfg.Media.RTSPPort,
		WHEPAddr:         apiHost(cfg.Media.WHEPBase, 8889),
		FFmpeg:           cfg.Media.FFmpeg,
		TranscodeHEVC:    cfg.Media.TranscodeHEVC,
		PreviewTranscode: cfg.Media.PreviewTranscode,
	})
	srvAPI.MediaMTX = mtx

	autostart := cfg.Media.MediaMTXAutostart == nil || *cfg.Media.MediaMTXAutostart
	if autostart {
		if cfg.Media.MediaMTXBin == "" {
			log.Printf("未找到内置 mediamtx，预览不可用；可执行 `nvr-server -fetch-deps` 自动下载")
		} else if err := mtx.Start(ctx); err != nil {
			log.Printf("启动内置 MediaMTX 失败: %v", err)
		} else {
			log.Printf("内置 MediaMTX 已就绪（%s，RTSP %s / WebRTC %s）",
				cfg.Media.MediaMTXBin, cfg.Media.RTSPPort, cfg.Media.WHEPBase)
		}
	}
	mtx.StartJanitor()
	defer mtx.Stop()

	srvAPI.Restart = func() {
		log.Printf("收到重启指令，正在退出进程，等待 systemd/容器拉起")
		cancel()
	}

	go idx.Run(ctx)
	go exp.Start(ctx)
	rec.Start(ctx)
	evt.Start(ctx)

	// 后台维护：清理过期会话与日志
	go func() {
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				st.CleanupSessions()
				st.PruneLogs(cfg.Storage.KeepDays)
			}
		}
	}()

	httpSrv := &http.Server{
		Addr:              cfg.Server.Listen,
		Handler:           srvAPI.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("NAS NVR %s 已启动，监听 %s", version, cfg.Server.Listen)
		log.Printf("控制台: http://127.0.0.1%s/  数据目录: %s", displayPort(cfg.Server.Listen), filepath.Dir(cfg.DBPath))
		if firstRun {
			log.Printf("首次启动已创建管理员账号 admin，初始密码见配置文件 auth.admin_password（请尽快修改）")
		}
		if cfg.Server.TLSCert != "" && cfg.Server.TLSKey != "" {
			errCh <- httpSrv.ListenAndServeTLS(cfg.Server.TLSCert, cfg.Server.TLSKey)
			return
		}
		errCh <- httpSrv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP 服务异常退出: %v", err)
		}
	case <-ctx.Done():
		shutdownCtx, cancel2 := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel2()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			log.Printf("优雅退出超时: %v", err)
		}
		rec.StopAll()
		log.Printf("服务已停止")
	}
}

// ensureDeps 把配置里的 ffmpeg / mediamtx 指向项目内置的副本。
// 缺失时按 auto_fetch_deps 决定是否自动下载，全程不需要用户手工安装。
func ensureDeps(cfg *config.Config) {
	ff, ok := deps.Found(cfg.ThirdParty, cfg.Media.FFmpeg, "ffmpeg")
	if !ok {
		log.Printf("未找到 ffmpeg（内置目录 %s），录制/导出/截图不可用；可执行 `nvr-server -fetch-deps`", deps.Dir(cfg.ThirdParty))
		if cfg.Media.AutoFetch {
			if p, err := deps.Fetch(context.Background(), cfg.ThirdParty, "ffmpeg"); err != nil {
				log.Printf("自动下载 ffmpeg 失败: %v", err)
			} else {
				ff = p
				ok = true
				log.Printf("已自动下载 ffmpeg 到 %s", p)
			}
		}
	}
	if ok {
		cfg.Media.FFmpeg = ff
		log.Printf("ffmpeg: %s", ff)
	}
	if p, ok := deps.Found(cfg.ThirdParty, cfg.Media.MediaMTXBin, "mediamtx"); ok {
		cfg.Media.MediaMTXBin = p
	} else if cfg.Media.AutoFetch {
		if p, err := deps.Fetch(context.Background(), cfg.ThirdParty, "mediamtx"); err != nil {
			log.Printf("自动下载 mediamtx 失败: %v", err)
		} else {
			cfg.Media.MediaMTXBin = p
			log.Printf("已自动下载 mediamtx 到 %s", p)
		}
	}
}

// fetchAll 供 -fetch-deps 使用：把依赖下载到内置目录。
func fetchAll(root string) error {
	for _, name := range []string{"ffmpeg", "mediamtx"} {
		log.Printf("正在下载 %s ...", name)
		p, err := deps.Fetch(context.Background(), root, name)
		if err != nil {
			return err
		}
		log.Printf("%s -> %s", name, p)
	}
	return nil
}

// apiHost 从 http://host:port 里取出 host:port，供托管进程绑定使用。
func apiHost(raw string, defPort int) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Sprintf("127.0.0.1:%d", defPort)
	}
	host := u.Host
	if u.Port() == "" {
		host = fmt.Sprintf("%s:%d", u.Hostname(), defPort)
	}
	if strings.HasPrefix(host, "0.0.0.0") || strings.HasPrefix(host, "[::]") {
		host = "127.0.0.1" + host[strings.LastIndex(host, ":"):]
	}
	return host
}

func ensureDisks(st *store.Store, cfg *config.Config) {
	disks, err := st.ListDisks()
	if err != nil {
		return
	}
	if len(disks) == 0 {
		_ = st.AddDisk(cfg.Storage.RecordRoot, "存储池 1 · 主录像", "NAS 磁盘卷", "主录")
		_ = st.AddDisk(cfg.Storage.ExportRoot, "共享文件夹 · 导出", "共享文件夹", "导出区")
	}
	// 启动时测一次容量，避免控制台顶栏显示 0
	for _, vol := range []string{cfg.Storage.RecordRoot, cfg.Storage.ExportRoot} {
		total, used, err := media.DiskUsage(vol)
		if err != nil {
			continue
		}
		var id int64
		if err := st.DB.QueryRow(`SELECT id FROM disks WHERE vol=?`, vol).Scan(&id); err == nil {
			_ = st.UpdateDiskUsage(id, int64(total), int64(used), "正常")
		}
	}
}

// originAllowed 限制 WebSocket 只接受同源或白名单来源，防止跨站劫持。
func originAllowed(cfg *config.Config) func(*http.Request) bool {
	allowed := map[string]bool{}
	for _, o := range cfg.Server.CORSOrigins {
		allowed[o] = true
	}
	return func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		if allowed[origin] {
			return true
		}
		return origin == "http://"+r.Host || origin == "https://"+r.Host
	}
}

func displayPort(listen string) string {
	for i := len(listen) - 1; i >= 0; i-- {
		if listen[i] == ':' {
			return listen[i:]
		}
	}
	return listen
}
