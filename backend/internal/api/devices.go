package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"nvrserver/internal/mediamtx"
	"nvrserver/internal/netscan"
	"nvrserver/internal/onvif"
	"nvrserver/internal/store"
)

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	devs, err := s.st.ListDevices()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	rules, _ := s.st.ListRules()
	ruleMap := map[int]store.RecordRule{}
	for _, rr := range rules {
		ruleMap[rr.Ch] = rr
	}
	status := map[int]string{}
	for _, st := range s.rec.Status() {
		status[st.Ch] = st.State
	}
	out := make([]map[string]any, 0, len(devs))
	for _, d := range devs {
		out = append(out, map[string]any{
			"device": d,
			"rule":   ruleMap[int(d.ID)],
			"state":  status[int(d.ID)],
		})
	}
	ok(w, out)
}

func (s *Server) getDevice(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	d, err := s.st.GetDevice(id)
	if err != nil {
		fail(w, http.StatusNotFound, "通道不存在")
		return
	}
	rule, _ := s.st.GetRule(int(id))
	ok(w, map[string]any{"device": d, "rule": rule})
}

type deviceReq struct {
	Name     string `json:"name"`
	Brand    string `json:"brand"`
	Model    string `json:"model"`
	IP       string `json:"ip"`
	Port     int    `json:"port"`
	Proto    string `json:"proto"`
	RTSPURL  string `json:"rtsp_url"`
	Username string `json:"username"`
	Password string `json:"password"`
	Res      string `json:"res"`
	FPS      int    `json:"fps"`
	Kbps     int    `json:"kbps"`
	PTZ      bool   `json:"ptz"`
	Audio    bool   `json:"audio"`
	Enabled  *bool  `json:"enabled"`
}

func (s *Server) createDevice(w http.ResponseWriter, r *http.Request) {
	var req deviceReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || req.IP == "" {
		fail(w, http.StatusBadRequest, "通道名称与 IP 必填")
		return
	}
	if net.ParseIP(req.IP) == nil {
		fail(w, http.StatusBadRequest, "IP 地址格式不正确")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if req.Port == 0 {
		req.Port = 554
	}
	if req.Proto == "" {
		req.Proto = "ONVIF"
	}
	// 绝大多数 IPC 出厂就是 admin，默认密码统一给 123456，
	// 用户在添加弹窗里可以直接改，不填就用这套。
	if strings.TrimSpace(req.Username) == "" {
		req.Username = "admin"
	}
	if req.Password == "" {
		req.Password = "123456"
	}
	// 未知品牌且没有手填 RTSP 地址时，按录像机的通用做法向设备要：
	// 先走 ONVIF GetStreamUri，失败再对常见路径做 RTSP 探测。
	// 拿不到就保持为空，页面会提示"未配置取流地址"，而不是塞一个错误的品牌路径。
	if strings.TrimSpace(req.RTSPURL) == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		res, rerr := onvif.ResolveOrProbe(ctx, "", req.IP, req.Port, req.Username, req.Password)
		cancel()
		if rerr == nil && res.URI != "" {
			req.RTSPURL = res.URI
			_ = s.st.AddLog("设备", req.Name, fmt.Sprintf("已通过 ONVIF 获取取流地址 %s（profile %s）", res.URI, res.Profile),
				s.current(r).User.Name, "ok")
		} else if rerr != nil {
			_ = s.st.AddLog("设备", req.Name, "未能自动获取 RTSP 取流地址: "+rerr.Error(),
				s.current(r).User.Name, "warn")
		}
	}
	d := &store.Device{
		Name: req.Name, Brand: req.Brand, Model: req.Model, IP: req.IP,
		Port: req.Port, Proto: req.Proto, RTSPURL: req.RTSPURL,
		Username: req.Username, Password: req.Password, Res: req.Res,
		FPS: req.FPS, Kbps: req.Kbps, PTZ: req.PTZ, Audio: req.Audio, Enabled: enabled,
	}
	// 分辨率/帧率不让用户猜：拿到真实取流地址后直接问设备一次，
	// 探到什么就写什么，探不到才保留手填值。
	if s.MediaMTX != nil && strings.TrimSpace(d.RTSPURL) != "" {
		inf := s.MediaMTX.Info(0, d.RTSPURL)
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
	if err := s.st.CreateDevice(d); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.st.AddLog("设备", d.Name, fmt.Sprintf("新增通道 %s（%s，%s）", d.Name, d.IP, d.Proto),
		s.current(r).User.Name, "ok")
	s.rec.Sync()
	ok(w, d)
}

func (s *Server) updateDevice(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	d, err := s.st.GetDevice(id)
	if err != nil {
		fail(w, http.StatusNotFound, "通道不存在")
		return
	}
	var req deviceReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	if req.Name != "" {
		d.Name = strings.TrimSpace(req.Name)
	}
	if req.IP != "" {
		if net.ParseIP(req.IP) == nil {
			fail(w, http.StatusBadRequest, "IP 地址格式不正确")
			return
		}
		d.IP = req.IP
	}
	if req.Port > 0 {
		d.Port = req.Port
	}
	if req.Proto != "" {
		d.Proto = req.Proto
	}
	d.Brand, d.Model = firstNonEmpty(req.Brand, d.Brand), firstNonEmpty(req.Model, d.Model)
	d.RTSPURL = firstNonEmpty(req.RTSPURL, d.RTSPURL)
	d.Username = firstNonEmpty(req.Username, d.Username)
	if req.Password != "" {
		d.Password = req.Password
	}
	if req.Res != "" {
		d.Res = req.Res
	}
	if req.FPS >= 0 {
		d.FPS = req.FPS
	}
	if req.Kbps >= 0 {
		d.Kbps = req.Kbps
	}
	d.PTZ, d.Audio = req.PTZ, req.Audio
	if req.Enabled != nil {
		d.Enabled = *req.Enabled
	}
	if err := s.st.UpdateDevice(d); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.st.AddLog("设备", d.Name, "通道配置已更新", s.current(r).User.Name, "ok")
	s.rec.Sync()
	ok(w, d)
}

func (s *Server) deleteDevice(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	name := s.st.ChannelOf(id)
	if err := s.st.DeleteDevice(id); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.st.AddLog("设备", name, "通道已删除（历史录像文件保留）", s.current(r).User.Name, "warn")
	if s.MediaMTX != nil {
		s.MediaMTX.RemovePath(int(id))
	}
	s.rec.Sync()
	ok(w, nil)
}

func (s *Server) scanDevices(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 9*time.Second)
	defer cancel()
	res, err := netscan.Discover(ctx, 4*time.Second)
	if err != nil {
		fail(w, http.StatusInternalServerError, "局域网发现失败: "+err.Error())
		return
	}
	// 过滤已在册的 IP
	devs, _ := s.st.ListDevices()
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
	_ = s.st.AddLog("设备", "—", fmt.Sprintf("局域网发现扫描完成：应答 %d 台，新增 %d 台，已在册 %d 台",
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
	d, err := s.st.GetDevice(id)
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
		_ = s.st.AddLog("设备", d.Name, "获取取流地址失败: "+rerr.Error(), s.current(r).User.Name, "warn")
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
	if err := s.st.UpdateDevice(d); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.st.AddLog("设备", d.Name, fmt.Sprintf("取流地址已更新为 %s（%s）", res.URI, res.Method),
		s.current(r).User.Name, "ok")
	s.rec.Sync()
	ok(w, map[string]any{
		"success": true, "uri": res.URI, "profile": res.Profile,
		"media_xaddr": res.MediaXAddr, "method": res.Method, "note": res.Note, "device": d,
	})
}

func (s *Server) testDevice(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	d, err := s.st.GetDevice(id)
	if err != nil {
		fail(w, http.StatusNotFound, "通道不存在")
		return
	}
	addr := net.JoinHostPort(d.IP, strconv.Itoa(d.Port))
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		_ = s.st.SetDeviceStatus(id, "offline")
		ok(w, map[string]any{"reachable": false, "addr": addr, "error": err.Error()})
		return
	}
	conn.Close()
	_ = s.st.SetDeviceStatus(id, "online")
	ok(w, map[string]any{"reachable": true, "addr": addr})
}

func (s *Server) snapshotDevice(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	d, err := s.st.GetDevice(id)
	if err != nil {
		fail(w, http.StatusNotFound, "通道不存在")
		return
	}
	path, err := s.rec.Snapshot(int(id), d)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	rel, _ := filepath.Rel(s.cfg.Storage.SnapshotRoot, path)
	ok(w, map[string]any{"path": path, "url": "/media/snap/" + filepath.ToSlash(rel)})
}

// previewWHEP 把浏览器的 WHEP 请求转发到 MediaMTX，避免前端跨端口。
func (s *Server) previewWHEP(w http.ResponseWriter, r *http.Request) {
	ch, _ := strconv.Atoi(chi.URLParam(r, "ch"))
	pathName := r.URL.Query().Get("path")
	if pathName == "" {
		pathName = fmt.Sprintf("ch%02d", ch)
	}
	dev, err := s.st.GetDevice(int64(ch))
	if err != nil {
		fail(w, http.StatusNotFound, "通道不存在")
		return
	}
	// 转发前先按需登记取流路径（H.265 自动转码），用户点开预览即可出画面。
	mode := "copy"
	if s.MediaMTX != nil {
		rtsp := store.BuildRTSP(dev)
		if rtsp == "" {
			fail(w, http.StatusBadRequest, "该通道还没有取流地址，请先在设备配置里“从设备读取”或手填 RTSP")
			return
		}
		m, err := s.MediaMTX.EnsureReady(ch, rtsp)
		if err != nil {
			if errors.Is(err, mediamtx.ErrSourceNotReady) {
				// 摄像头还在建流 / 转码进程还没出帧。不要卡住 HTTP 请求，
				// 返回 425 让浏览器 1 秒后重试，其它通道不受影响。
				w.Header().Set("Retry-After", "1")
				fail(w, 425, "视频源正在启动，请稍候")
				return
			}
			fail(w, http.StatusBadGateway, "内置流媒体服务不可用: "+err.Error())
			return
		}
		s.MediaMTX.Touch(ch)
		mode = m
	}
	base, err := url.Parse(strings.TrimRight(s.cfg.Media.WHEPBase, "/"))
	if err != nil {
		fail(w, http.StatusInternalServerError, "WHEP 地址配置无效")
		return
	}
	target := base.JoinPath(pathName, "whep")

	// 这里不用 httputil.ReverseProxy：MediaMTX 的 WHEP 响应会一直保持连接等待 ICE，
	// 走流式代理时浏览器常常收不到完整 answer（表现为 ERR_INCOMPLETE_CHUNKED_ENCODING
	// 和 "source has timed out"）。改为自己完成一次应答交换，把 SDP 原样取回来再写回，
	// MediaMTX 是 ICE-lite，浏览器拿到 answer 就能自行打通媒体链路。
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		fail(w, http.StatusInternalServerError, "构造 WHEP 请求失败")
		return
	}
	ct := r.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/sdp"
	}
	req.Header.Set("Content-Type", ct)
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		fail(w, http.StatusBadGateway,
			"MediaMTX 不可达（"+s.cfg.Media.WHEPBase+"），请确认流媒体服务已启动且路径 "+pathName+" 已配置")
		return
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(answer))
		if msg == "" {
			msg = resp.Status
		}
		fail(w, http.StatusBadGateway, "取流失败: "+msg)
		return
	}
	w.Header().Set("Content-Type", "application/sdp")
	w.Header().Set("X-Stream-Mode", mode)
	// WHEP 会话的 Location 要带回前端，关闭预览时可 DELETE 释放，
	// 避免 MediaMTX 里残留一堆没人管的会话。
	if loc := resp.Header.Get("Location"); loc != "" {
		w.Header().Set("X-Whep-Location", loc)
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(answer)
}

// previewWHEPClose 关闭一路 WHEP 会话（前端切页/关窗口时调用）。
// loc 是 MediaMTX 在 WHEP 应答里给的会话地址，只允许本机 WHEP 服务，
// 防止被拿来做任意 URL 的 DELETE 代理。
func (s *Server) previewWHEPClose(w http.ResponseWriter, r *http.Request) {
	loc := r.URL.Query().Get("loc")
	if loc == "" {
		ok(w, map[string]any{"closed": true})
		return
	}
	base, err := url.Parse(strings.TrimRight(s.cfg.Media.WHEPBase, "/"))
	if err != nil {
		fail(w, http.StatusInternalServerError, "WHEP 地址配置无效")
		return
	}
	ref, err := url.Parse(loc)
	if err != nil {
		fail(w, http.StatusBadRequest, "会话地址无效")
		return
	}
	if ref.IsAbs() {
		if ref.Host != base.Host {
			fail(w, http.StatusBadRequest, "会话地址不在本机流媒体服务")
			return
		}
	} else {
		ref = base.ResolveReference(ref)
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodDelete, ref.String(), nil)
	if err != nil {
		fail(w, http.StatusBadRequest, "构造关闭请求失败")
		return
	}
	c := &http.Client{Timeout: 4 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		fail(w, http.StatusBadGateway, "流媒体服务不可达")
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	ok(w, map[string]any{"closed": true})
}

func (s *Server) listRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.st.ListRules()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w, rules)
}

type ruleReq struct {
	Mode     string            `json:"mode"`
	StartMin int               `json:"start_min"`
	EndMin   int               `json:"end_min"`
	PreSec   int               `json:"pre_sec"`
	PostSec  int               `json:"post_sec"`
	Stream   string            `json:"stream"`
	Enabled  *bool             `json:"enabled"`
	Ranges   []store.TimeRange `json:"ranges"`
	Events   *bool             `json:"events"`
	EventSec int               `json:"event_sec"`
}

func (s *Server) getRule(w http.ResponseWriter, r *http.Request) {
	ch, _ := strconv.Atoi(chi.URLParam(r, "ch"))
	if _, err := s.st.GetDevice(int64(ch)); err != nil {
		fail(w, http.StatusNotFound, "通道不存在")
		return
	}
	rule, err := s.st.GetRule(ch)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w, rule)
}

// putRules 批量下发计划：body 为 [{ch, mode, ranges, ...}, ...]
func (s *Server) putRules(w http.ResponseWriter, r *http.Request) {
	var reqs []struct {
		Ch int `json:"ch"`
		ruleReq
	}
	if err := decodeJSON(r, &reqs); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	updated := 0
	for _, item := range reqs {
		if err := s.applyRule(item.Ch, item.ruleReq); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		updated++
	}
	if s.Events != nil {
		s.Events.Sync()
	}
	s.rec.Sync()
	_ = s.st.AddLog("录像", "—", fmt.Sprintf("批量更新录像计划 %d 路", updated), s.current(r).User.Name, "ok")
	ok(w, map[string]any{"updated": updated})
}

func (s *Server) putRule(w http.ResponseWriter, r *http.Request) {
	ch, _ := strconv.Atoi(chi.URLParam(r, "ch"))
	if _, err := s.st.GetDevice(int64(ch)); err != nil {
		fail(w, http.StatusNotFound, "通道不存在")
		return
	}
	var req ruleReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.applyRule(ch, req); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	rule, _ := s.st.GetRule(ch)
	if s.Events != nil {
		s.Events.Sync()
	}
	s.rec.Sync()
	_ = s.st.AddLog("录像", s.st.ChannelOf(int64(ch)),
		fmt.Sprintf("CH%02d 录像计划更新：%s，%s", ch, modeLabel(rule.Mode), planLabel(rule)),
		s.current(r).User.Name, "ok")
	ok(w, rule)
}

func (s *Server) applyRule(ch int, req ruleReq) error {
	rule := &store.RecordRule{
		Ch: ch, Mode: req.Mode, StartMin: req.StartMin, EndMin: req.EndMin,
		PreSec: req.PreSec, PostSec: req.PostSec, Stream: req.Stream, Enabled: true,
		Ranges: req.Ranges, EventSec: req.EventSec,
	}
	if rule.Mode == "" {
		rule.Mode = "schedule"
	}
	switch rule.Mode {
	case "cont", "schedule", "motion", "alarm", "off":
	default:
		return fmt.Errorf("录像模式只能是 cont / schedule / motion / alarm / off")
	}
	if rule.StartMin < 0 || rule.StartMin > 1439 || rule.EndMin < 0 || rule.EndMin > 1439 {
		return fmt.Errorf("时间范围应为 0–1439 分钟")
	}
	if rule.EventSec <= 0 {
		rule.EventSec = 30
	}
	if rule.EventSec > 300 {
		rule.EventSec = 300
	}
	// 预录秒数允许 0（=不预录），上限 30（事件片段要带出事前 30 秒）
	if rule.PreSec < 0 {
		rule.PreSec = 0
	}
	if rule.PreSec > 30 {
		rule.PreSec = 30
	}
	if rule.PostSec <= 0 {
		rule.PostSec = 10
	}
	for _, rg := range rule.Ranges {
		if rg.Start < 0 || rg.Start > 1439 || rg.End < 0 || rg.End > 1439 {
			return fmt.Errorf("计划时段应为 0–1439 分钟")
		}
		for _, d := range rg.Days {
			if d < 0 || d > 6 {
				return fmt.Errorf("星期取值应为 0–6")
			}
		}
	}
	if req.Enabled != nil {
		rule.Enabled = *req.Enabled
	}
	if req.Events != nil {
		rule.Events = *req.Events
	} else if rule.Mode == "off" {
		rule.Events = false
	}
	return s.st.UpsertRule(rule)
}

func modeLabel(m string) string {
	switch m {
	case "cont":
		return "全天连续录像"
	case "schedule":
		return "定时录像"
	case "motion":
		return "移动侦测录像"
	case "alarm":
		return "报警联动录像"
	case "off":
		return "关闭"
	}
	return m
}

func planLabel(r *store.RecordRule) string {
	if r.Mode == "cont" {
		return "7×24 小时"
	}
	if r.Mode == "off" {
		return "不录像"
	}
	ranges := r.ParseRanges()
	if len(ranges) == 0 {
		return "未设置时段"
	}
	week := []string{"日", "一", "二", "三", "四", "五", "六"}
	parts := make([]string, 0, len(ranges))
	for _, rg := range ranges {
		days := ""
		if len(rg.Days) == 7 {
			days = "每天"
		} else {
			for _, d := range rg.Days {
				days += week[d]
			}
		}
		parts = append(parts, fmt.Sprintf("%s %02d:%02d-%02d:%02d", days, rg.Start/60, rg.Start%60, rg.End/60, rg.End%60))
	}
	return strings.Join(parts, "，")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
