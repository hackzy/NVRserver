// 设备发现与探测：ONVIF 扫描、取流地址解析、连通性测试、抓图。
package api

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"nvrserver/internal/netscan"
	"nvrserver/internal/onvif"
)

func (s *Server) scanDevices(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 9*time.Second)
	defer cancel()
	res, err := netscan.Discover(ctx, 4*time.Second)
	if err != nil {
		fail(w, http.StatusInternalServerError, "局域网发现失败: "+err.Error())
		return
	}
	// 过滤已在册的 IP
	devs, _ := s.store.ListDevices()
	known := map[string]bool{}
	for _, d := range devs {
		known[d.IP] = true
	}
	out := make([]netscan.Found, 0, len(res.Devices))
	dup := 0
	for _, f := range res.Devices {
		if known[f.IP] {
			dup++
			continue
		}
		out = append(out, f)
	}
	_ = s.store.AddLog("设备", "—", fmt.Sprintf("局域网发现扫描完成：应答 %d 台，新增 %d 台，已在册 %d 台",
		len(res.Devices), len(out), dup), s.current(r).User.Name, "ok")
	ok(w, map[string]any{
		"found":      out,
		"answered":   len(res.Devices),
		"known":      dup,
		"interfaces": res.Interfaces,
		"probes":     res.Probes,
		"timeout_ms": res.TimeoutMS,
		"scanned_at": time.Now().Unix(),
	})
}

// resolveDeviceStream 重新向设备索取 RTSP 取流地址并写回通道配置。
// 走 ONVIF GetStreamUri，失败再探测常见 RTSP 路径。
func (s *Server) resolveDeviceStream(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	d, err := s.store.GetDevice(id)
	if err != nil {
		fail(w, http.StatusNotFound, "通道不存在")
		return
	}
	xaddr := ""
	if d.Proto == "ONVIF" {
		xaddr = fmt.Sprintf("http://%s/onvif/device_service", d.IP)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	res, rerr := onvif.ResolveOrProbe(ctx, xaddr, d.IP, d.Port, d.Username, d.Password)
	if rerr != nil {
		_ = s.store.AddLog("设备", d.Name, "获取取流地址失败: "+rerr.Error(), s.current(r).User.Name, "warn")
		ok(w, map[string]any{"success": false, "error": rerr.Error()})
		return
	}
	d.RTSPURL = res.URI
	if d.Port == 0 {
		d.Port = 554
	}
	// 顺手把真实分辨率/帧率刷新一遍，避免页面显示的还是添加时手填的值
	if s.MediaMTX != nil {
		inf := s.MediaMTX.Info(int(id), res.URI)
		if inf.Width > 0 && inf.Height > 0 {
			d.Res = fmt.Sprintf("%d×%d", inf.Width, inf.Height)
		}
		if inf.FPS > 0 {
			d.FPS = inf.FPS
		}
		if inf.Kbps > 0 {
			d.Kbps = inf.Kbps
		}
	}
	if err := s.store.UpdateDevice(d); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AddLog("设备", d.Name, fmt.Sprintf("取流地址已更新为 %s（%s）", res.URI, res.Method),
		s.current(r).User.Name, "ok")
	s.recorder.Sync()
	ok(w, map[string]any{
		"success": true, "uri": res.URI, "profile": res.Profile,
		"media_xaddr": res.MediaXAddr, "method": res.Method, "note": res.Note, "device": d,
	})
}

func (s *Server) testDevice(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	d, err := s.store.GetDevice(id)
	if err != nil {
		fail(w, http.StatusNotFound, "通道不存在")
		return
	}
	addr := net.JoinHostPort(d.IP, strconv.Itoa(d.Port))
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		_ = s.store.SetDeviceStatus(id, "offline")
		ok(w, map[string]any{"reachable": false, "addr": addr, "error": err.Error()})
		return
	}
	conn.Close()
	_ = s.store.SetDeviceStatus(id, "online")
	ok(w, map[string]any{"reachable": true, "addr": addr})
}

func (s *Server) snapshotDevice(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	d, err := s.store.GetDevice(id)
	if err != nil {
		fail(w, http.StatusNotFound, "通道不存在")
		return
	}
	path, err := s.recorder.Snapshot(int(id), d)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	rel, _ := filepath.Rel(s.config.Storage.SnapshotRoot, path)
	ok(w, map[string]any{"path": path, "url": "/media/snap/" + filepath.ToSlash(rel)})
}

// previewWHEP 把浏览器的 WHEP 请求转发到 MediaMTX，避免前端跨端口。
