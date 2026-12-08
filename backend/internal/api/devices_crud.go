// 设备增删改查：列表、详情、新建、更新、删除。
package api

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"nvrserver/internal/onvif"
	"nvrserver/internal/store"
)

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	devs, err := s.store.ListDevices()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	rules, _ := s.store.ListRules()
	ruleMap := map[int]store.RecordRule{}
	for _, rr := range rules {
		ruleMap[rr.Ch] = rr
	}
	status := map[int]string{}
	for _, st := range s.recorder.Status() {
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
	d, err := s.store.GetDevice(id)
	if err != nil {
		fail(w, http.StatusNotFound, "通道不存在")
		return
	}
	rule, _ := s.store.GetRule(int(id))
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
			_ = s.store.AddLog("设备", req.Name, fmt.Sprintf("已通过 ONVIF 获取取流地址 %s（profile %s）", res.URI, res.Profile),
				s.current(r).User.Name, "ok")
		} else if rerr != nil {
			_ = s.store.AddLog("设备", req.Name, "未能自动获取 RTSP 取流地址: "+rerr.Error(),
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
	if err := s.store.CreateDevice(d); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AddLog("设备", d.Name, fmt.Sprintf("新增通道 %s（%s，%s）", d.Name, d.IP, d.Proto),
		s.current(r).User.Name, "ok")
	s.recorder.Sync()
	ok(w, d)
}

func (s *Server) updateDevice(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	d, err := s.store.GetDevice(id)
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
	if err := s.store.UpdateDevice(d); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AddLog("设备", d.Name, "通道配置已更新", s.current(r).User.Name, "ok")
	s.recorder.Sync()
	ok(w, d)
}

func (s *Server) deleteDevice(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	name := s.store.ChannelOf(id)
	if err := s.store.DeleteDevice(id); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AddLog("设备", name, "通道已删除（历史录像文件保留）", s.current(r).User.Name, "warn")
	if s.MediaMTX != nil {
		s.MediaMTX.RemovePath(int(id))
	}
	s.recorder.Sync()
	ok(w, nil)
}
