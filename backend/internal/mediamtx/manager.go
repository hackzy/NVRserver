// Package mediamtx 负责把 MediaMTX 作为项目内置的流媒体组件托管起来：
// 启动时自动拉起子进程（不需要用户装 Docker 或单独部署），
// 预览时通过它的管理 API 动态登记通道的 RTSP 源，浏览器再走 WHEP 播放。
// MediaMTX 子进程的启动、停止与运行状态。
package mediamtx

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func New(opt Options) *Manager {
	if opt.APIAddr == "" {
		opt.APIAddr = "127.0.0.1:9997"
	}
	if opt.RTSPAddr == "" {
		opt.RTSPAddr = ":8554"
	}
	if opt.WHEPAddr == "" {
		opt.WHEPAddr = ":8889"
	}
	return &Manager{opt: opt, codecs: map[int]codecEntry{},
		pubs: map[int]*exec.Cmd{}, pubAt: map[int]time.Time{}}
}

// Running 报告当前是否由本进程托管且存活。
func (m *Manager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.owns && m.cmd != nil && m.cmd.Process != nil
}

// Reason 返回未托管的原因，便于在健康检查里显示。
func (m *Manager) Reason() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reason
}

// Available 报告管理 API 是否可用（无论是本进程拉起的还是外部已运行的）。
func (m *Manager) Available() bool {
	c := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := c.Get("http://" + m.opt.APIAddr + "/v3/config/global/get")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode == 200
}

// Start 拉起内置的 MediaMTX；若端口上已有实例在跑则直接复用，不重复启动。
func (m *Manager) Start(ctx context.Context) error {
	if m.opt.Binary == "" {
		m.setReason("未找到内置的 mediamtx")
		return nil
	}
	if m.Available() {
		m.setReason("复用已在运行的 MediaMTX")
		return nil
	}
	if portInUse(m.opt.APIAddr) {
		m.setReason("端口被其他程序占用: " + m.opt.APIAddr)
		return nil
	}
	if err := os.MkdirAll(m.opt.DataDir, 0o755); err != nil {
		return err
	}
	logPath := filepath.Join(m.opt.DataDir, "mediamtx.log")
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}

	cmd := exec.Command(m.opt.Binary)
	// Linux 上手工拷贝进来的二进制常常没有执行位，这里兜底补一次（Windows 无副作用）。
	_ = os.Chmod(m.opt.Binary, 0o755)
	cmd.Dir = m.opt.DataDir
	cmd.Stdout = lf
	cmd.Stderr = lf
	// 用环境变量覆盖默认配置，避免额外维护一份 yml
	cmd.Env = append(os.Environ(),
		"MTX_LOGLEVEL=info",
		"MTX_LOGDESTINATIONS=file",
		"MTX_LOGFILE="+filepath.Join(m.opt.DataDir, "server.log"),
		"MTX_RTSP=yes",
		"MTX_RTSPADDRESS="+m.opt.RTSPAddr,
		"MTX_RTMP=no",
		"MTX_HLS=no",
		"MTX_SRT=no",
		"MTX_WEBRTC=yes",
		"MTX_WEBRTCADDRESS="+m.opt.WHEPAddr,
		"MTX_API=yes",
		"MTX_APIADDRESS="+m.opt.APIAddr,
	)
	setProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		lf.Close()
		return fmt.Errorf("启动 MediaMTX 失败: %w", err)
	}
	m.mu.Lock()
	m.cmd = cmd
	m.logf = lf
	m.owns = true
	m.reason = ""
	m.mu.Unlock()

	// 等待管理 API 就绪，最多 12 秒
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if m.Available() {
			return nil
		}
		if cmd.ProcessState != nil && cmd.ProcessState.Exited() {
			break
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(300 * time.Millisecond):
		}
	}
	return fmt.Errorf("MediaMTX 已启动但管理 API 未就绪，详见 %s", logPath)
}

func (m *Manager) setReason(s string) {
	m.mu.Lock()
	m.reason = s
	m.mu.Unlock()
}

// Stop 关闭本进程拉起的 MediaMTX 与转码进程。
func (m *Manager) Stop() {
	m.pubMu.Lock()
	if m.stopCh != nil {
		close(m.stopCh)
		m.stopCh = nil
	}
	pubs := m.pubs
	m.pubs = map[int]*exec.Cmd{}
	m.pubAt = map[int]time.Time{}
	m.pubMu.Unlock()
	for _, c := range pubs {
		if c.Process != nil {
			_ = c.Process.Kill()
		}
	}

	m.mu.Lock()
	cmd, lf := m.cmd, m.logf
	m.cmd, m.logf, m.owns = nil, nil, false
	m.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
	if lf != nil {
		lf.Close()
	}
}

// PathName 是通道在 MediaMTX 里的路径名。
func PathName(ch int) string { return fmt.Sprintf("ch%02d", ch) }

// EnsurePath 保证某个通道的路径存在并指向正确的源。
//
// 返回采用的模式：copy（原样转发）或 transcode（H.265 等转成 H.264）。
// 浏览器 WebRTC 只认 H.264/VP8/VP9，HEVC 通道不转码就是黑屏，
// 所以这里先用 ffmpeg 探一次编码，必要时把 runOnDemand 设成转码命令。
