// 实时预览：把浏览器的 WHEP 请求代理到 MediaMTX。
package api

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"nvrserver/internal/mediamtx"
	"nvrserver/internal/store"
)

func (s *Server) previewWHEP(w http.ResponseWriter, r *http.Request) {
	ch, _ := strconv.Atoi(chi.URLParam(r, "ch"))
	pathName := r.URL.Query().Get("path")
	if pathName == "" {
		pathName = fmt.Sprintf("ch%02d", ch)
	}
	dev, err := s.store.GetDevice(int64(ch))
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
	base, err := url.Parse(strings.TrimRight(s.config.Media.WHEPBase, "/"))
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
			"MediaMTX 不可达（"+s.config.Media.WHEPBase+"），请确认流媒体服务已启动且路径 "+pathName+" 已配置")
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
	base, err := url.Parse(strings.TrimRight(s.config.Media.WHEPBase, "/"))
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
