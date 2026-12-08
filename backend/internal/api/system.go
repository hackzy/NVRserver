package api

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"

	"nvrserver/internal/media"
)

type netConfig struct {
	Port    int      `json:"port"`
	HTTPS   bool     `json:"https"`
	Domain  string   `json:"domain"`
	Gateway string   `json:"gateway"`
	CORS    []string `json:"cors"`
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	dbOK := s.store.DB.Ping() == nil
	_, ffErr := exec.LookPath(s.config.Media.FFmpeg)
	var freeGB float64
	if total, used, err := media.DiskUsage(s.config.Storage.RecordRoot); err == nil && total > 0 {
		freeGB = round1(int64(total - used))
	}
	mediaOK := s.mediaMTXAlive()
	status := "ok"
	if !dbOK {
		status = "degraded"
	}
	ok(w, map[string]any{
		"status":  status,
		"version": s.version,
		"uptime":  int64(time.Since(s.startedAt).Seconds()),
		"time":    time.Now().Format(time.RFC3339),
		"components": map[string]any{
			"database":  dbOK,
			"ffmpeg":    ffErr == nil,
			"mediamtx":  mediaOK,
			"free_gb":   freeGB,
			"recording": len(s.recorder.Status()),
		},
		"unacked_alarms": s.store.UnackedCount(),
	})
}

func (s *Server) healthDetail(w http.ResponseWriter, r *http.Request) {
	s.health(w, r)
}

func (s *Server) mediaMTXAlive() bool {
	url := strings.TrimRight(s.config.Media.MediaMTXAPI, "/") + "/v3/config/global/get"
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode < 500
}

func (s *Server) sysInfo(w http.ResponseWriter, r *http.Request) {
	h, _ := host.Info()
	vm, _ := mem.VirtualMemory()
	percent, _ := cpu.Percent(150*time.Millisecond, false)
	cpuPct := 0.0
	if len(percent) > 0 {
		cpuPct = percent[0]
	}
	var dbSize int64
	if fi, err := os.Stat(s.config.DBPath); err == nil {
		dbSize = fi.Size()
	}

	ok(w, map[string]any{
		"hostname":    h.Hostname,
		"platform":    h.Platform + " " + h.PlatformVersion,
		"kernel":      h.KernelVersion,
		"uptime":      h.Uptime,
		"cpu_percent": cpuPct,
		"cpu_cores":   runtime.NumCPU(),
		"mem_total":   vm.Total,
		"mem_used":    vm.Used,
		"mem_percent": vm.UsedPercent,
		"go_version":  runtime.Version(),
		"goroutines":  runtime.NumGoroutine(),
		"db_size":     dbSize,
		"version":     s.version,
	})
}

func (s *Server) getNet(w http.ResponseWriter, r *http.Request) {
	var nc netConfig
	if err := s.store.GetSetting("net", &nc); err != nil {
		nc = netConfig{
			Port:    portOf(s.config.Server.Listen),
			HTTPS:   s.config.Server.TLSCert != "",
			Domain:  s.config.Server.BaseURL,
			Gateway: "",
			CORS:    s.config.Server.CORSOrigins,
		}
	}
	ok(w, nc)
}

type netReq struct {
	Port    *int     `json:"port"`
	HTTPS   *bool    `json:"https"`
	Domain  *string  `json:"domain"`
	Gateway *string  `json:"gateway"`
	CORS    []string `json:"cors"`
}

func (s *Server) putNet(w http.ResponseWriter, r *http.Request) {
	var req netReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	var nc netConfig
	_ = s.store.GetSetting("net", &nc)
	if nc.Port == 0 {
		nc.Port = portOf(s.config.Server.Listen)
	}
	if req.Port != nil {
		if *req.Port < 1 || *req.Port > 65535 {
			fail(w, http.StatusBadRequest, "端口范围 1–65535")
			return
		}
		nc.Port = *req.Port
	}
	if req.HTTPS != nil {
		nc.HTTPS = *req.HTTPS
	}
	if req.Domain != nil {
		nc.Domain = *req.Domain
	}
	if req.Gateway != nil {
		nc.Gateway = *req.Gateway
	}
	if req.CORS != nil {
		nc.CORS = req.CORS
	}
	if err := s.store.SetSetting("net", nc); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.config.Server.CORSOrigins = nc.CORS
	_ = s.config.Save()
	_ = s.store.AddLog("配置", "—", fmt.Sprintf("网络配置更新：端口 %d，HTTPS %v", nc.Port, nc.HTTPS),
		s.current(r).User.Name, "ok")
	ok(w, map[string]any{"net": nc, "restart_required": true})
}

type sysSettings struct {
	Autostart bool   `json:"autostart"`
	NTP       string `json:"ntp"`
	LastSync  int64  `json:"last_sync"`
}

func (s *Server) getSysSettings(w http.ResponseWriter, r *http.Request) {
	var v sysSettings
	if err := s.store.GetSetting("sys", &v); err != nil {
		v = sysSettings{Autostart: true, NTP: "ntp.aliyun.com"}
	}
	ok(w, v)
}

func (s *Server) putSysSettings(w http.ResponseWriter, r *http.Request) {
	var req sysSettings
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if req.NTP != "" && !strings.Contains(req.NTP, ".") {
		fail(w, http.StatusBadRequest, "NTP 服务器地址格式不正确")
		return
	}
	req.LastSync = time.Now().Unix()
	if err := s.store.SetSetting("sys", req); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AddLog("配置", "—", "系统设置更新：NTP "+req.NTP, s.current(r).User.Name, "ok")
	ok(w, req)
}

func (s *Server) sysRestart(w http.ResponseWriter, r *http.Request) {
	_ = s.store.AddLog("配置", "—", "收到重启请求，服务将在 2 秒后退出并由守护进程拉起",
		s.current(r).User.Name, "warn")
	ok(w, map[string]any{"restart": true, "message": "服务即将重启，请 10 秒后刷新页面"})
	if s.Restart != nil {
		go func() {
			time.Sleep(2 * time.Second)
			s.Restart()
		}()
	}
}

func portOf(listen string) int {
	parts := strings.Split(listen, ":")
	if len(parts) < 2 {
		return 8088
	}
	var p int
	_, _ = fmt.Sscanf(parts[len(parts)-1], "%d", &p)
	if p == 0 {
		return 8088
	}
	return p
}
