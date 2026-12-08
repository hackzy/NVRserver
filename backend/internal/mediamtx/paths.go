// 按通道动态登记 RTSP 转码路径和读写者生命周期。
package mediamtx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func (m *Manager) EnsurePath(ch int, rtspURL string) (string, error) {
	if rtspURL == "" {
		return "", fmt.Errorf("通道 %d 未配置取流地址", ch)
	}
	name := PathName(ch)
	mode := "copy"
	switch {
	case m.opt.PreviewTranscode && m.opt.FFmpeg != "":
		// 预览直接转码，不再为了判断编码去 ffmpeg 探测 8 秒；首帧更快，
		// 也彻底绕开 B 帧 / 非标准 SPS 导致的 WebRTC 会话中断。
		mode = "transcode"
	case m.opt.TranscodeHEVC && m.opt.FFmpeg != "" && m.Codec(ch, rtspURL) == "h265":
		mode = "transcode"
	}

	var body map[string]any
	if mode == "copy" {
		body = map[string]any{
			"source":                     rtspURL,
			"sourceOnDemand":             true,
			"sourceOnDemandStartTimeout": "12s",
			"sourceOnDemandCloseAfter":   "45s",
			"rtspTransport":              "tcp",
		}
	} else {
		// 转码通道由本进程的 ffmpeg 主动推进来，这里只声明"等着接收"，
		// 不用 runOnDemand（它要等有读者才启动，浏览器等不及会拿到 400）。
		body = map[string]any{
			"source":        "publisher",
			"rtspTransport": "tcp",
			// 从 copy 切过来时旧配置里的 sourceOnDemand 还在，MediaMTX 会拒绝
			// PATCH（"'sourceOnDemand' is useless when source is 'publisher'"），
			// 必须显式关掉。
			"sourceOnDemand": false,
		}
	}
	raw, _ := json.Marshal(body)

	code, respBody, err := m.do(http.MethodGet, "/v3/config/paths/get/"+name, nil)
	if err != nil {
		return mode, err
	}
	if code == http.StatusOK {
		var cur struct {
			Source      string `json:"source"`
			RunOnDemand string `json:"runOnDemand"`
		}
		_ = json.Unmarshal(respBody, &cur)
		if (mode == "copy" && cur.Source == rtspURL && cur.RunOnDemand == "") ||
			(mode == "transcode" && cur.Source == "publisher") {
			if mode == "transcode" {
				return mode, m.startPublisher(ch, rtspURL)
			}
			return mode, nil
		}
		code, respBody, err = m.do(http.MethodPatch, "/v3/config/paths/patch/"+name, raw)
	} else {
		code, respBody, err = m.do(http.MethodPost, "/v3/config/paths/add/"+name, raw)
	}
	if err != nil {
		return mode, err
	}
	if code < 200 || code >= 300 {
		return mode, fmt.Errorf("MediaMTX 登记通道 %s 失败（HTTP %d）: %s", name, code, strings.TrimSpace(string(respBody)))
	}
	if mode == "transcode" {
		if err := m.startPublisher(ch, rtspURL); err != nil {
			return mode, err
		}
	}
	return mode, nil
}

// EnsureReady 在登记通道之后等到 MediaMTX 真正 ready 再返回，
// 否则浏览器紧接着发 WHEP 会收到 400 "source has timed out"。
func (m *Manager) EnsureReady(ch int, rtspURL string) (string, error) {
	mode, err := m.EnsurePath(ch, rtspURL)
	if err != nil {
		return mode, err
	}
	if m.WaitReady(ch, 6*time.Second) {
		return mode, nil
	}
	if mode == "transcode" {
		m.pubMu.Lock()
		cmd, ok := m.pubs[ch]
		m.pubMu.Unlock()
		if !ok || cmd == nil {
			return mode, fmt.Errorf("通道 %d 转码推流未就绪，详见 data/mediamtx/ffmpeg-ch%02d.log", ch, ch)
		}
	}
	return mode, ErrSourceNotReady
}

// WaitReady 轮询 path 状态，最多等 timeout。
func (m *Manager) WaitReady(ch int, timeout time.Duration) bool {
	name := PathName(ch)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		code, body, err := m.do(http.MethodGet, "/v3/paths/get/"+name, nil)
		if err == nil && code == http.StatusOK {
			var st struct {
				Ready bool `json:"ready"`
			}
			if json.Unmarshal(body, &st) == nil && st.Ready {
				return true
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	return false
}

// startPublisher 拉起一路转码 ffmpeg（拉设备 → x264 → 推回本机 MediaMTX）。
// 已在跑则只刷新活跃时间；进程死了会重新拉起。
func (m *Manager) startPublisher(ch int, rtspURL string) error {
	if m.opt.FFmpeg == "" {
		return fmt.Errorf("未找到内置的 ffmpeg")
	}
	m.pubMu.Lock()
	if cmd, ok := m.pubs[ch]; ok && cmd.ProcessState == nil {
		m.pubAt[ch] = time.Now()
		m.pubMu.Unlock()
		return nil
	}
	m.pubMu.Unlock()

	if err := os.MkdirAll(m.opt.DataDir, 0o755); err != nil {
		return err
	}
	logPath := filepath.Join(m.opt.DataDir, fmt.Sprintf("ffmpeg-ch%02d.log", ch))
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	cmd := exec.Command(m.opt.FFmpeg, m.transcodeArgs(ch, rtspURL)...)
	cmd.Dir = m.opt.DataDir
	cmd.Stdout, cmd.Stderr = lf, lf
	setProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		lf.Close()
		return fmt.Errorf("启动转码进程失败: %w", err)
	}
	m.pubMu.Lock()
	m.pubs[ch] = cmd
	m.pubAt[ch] = time.Now()
	m.pubMu.Unlock()
	go func() {
		_ = cmd.Wait()
		lf.Close()
		m.pubMu.Lock()
		if m.pubs[ch] == cmd {
			delete(m.pubs, ch)
		}
		m.pubMu.Unlock()
	}()
	return nil
}

// Touch 记录"还有人看这个通道"，用于空闲回收。
func (m *Manager) Touch(ch int) {
	m.pubMu.Lock()
	if _, ok := m.pubAt[ch]; ok {
		m.pubAt[ch] = time.Now()
	}
	m.pubMu.Unlock()
}

// StartJanitor 定期关掉长时间没人看的转码进程，避免常驻吃 CPU。
