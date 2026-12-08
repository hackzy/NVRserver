// Package mediamtx 负责把 MediaMTX 作为项目内置的流媒体组件托管起来：
// 启动时自动拉起子进程（不需要用户装 Docker 或单独部署），
// 预览时通过它的管理 API 动态登记通道的 RTSP 源，浏览器再走 WHEP 播放。
package mediamtx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Options 是托管参数。
type Options struct {
	Binary   string // mediamtx 可执行文件路径，空表示不托管
	DataDir  string // 配置与日志目录
	APIAddr  string // 127.0.0.1:9997
	RTSPAddr string // :8554
	WHEPAddr string // :8889
	FFmpeg   string // 转码用的 ffmpeg
	// TranscodeHEVC 为 true 时，H.265 通道自动用 ffmpeg 转成 H.264 再给浏览器
	TranscodeHEVC bool
	// PreviewTranscode 为 true 时所有通道都转码成无 B 帧的 H.264。
	// WebRTC 遇到 H.264 B 帧会直接关闭会话（MediaMTX 日志："doesn't support
	// H264 streams with B-frames"），部分 IPC 的 SPS 又不可靠，统一转码最稳。
	PreviewTranscode bool
}

// Manager 托管 MediaMTX 子进程。
type Manager struct {
	opt    Options
	cmd    *exec.Cmd
	logf   *os.File
	mu     sync.Mutex
	owns   bool   // 是否由本进程拉起
	reason string // 未托管时的原因

	codecMu sync.Mutex
	codecs  map[int]codecEntry

	// 转码通道由本进程直接拉起 ffmpeg 推流（不依赖 MediaMTX 的 runOnDemand），
	// 这样 WHEP 请求进来时 path 已经 ready，不会出现 "source has timed out"。
	pubMu  sync.Mutex
	pubs   map[int]*exec.Cmd
	pubAt  map[int]time.Time // 最近一次有人观看的时间
	pubRun bool
	stopCh chan struct{}
}

// ErrSourceNotReady 表示取流路径已经登记、但摄像头/转码进程还没出第一帧。
// API 层把它映射成 425 Too Early，让浏览器短间隔重试，而不是卡住 15 秒。
var ErrSourceNotReady = errors.New("视频源正在启动")

type codecEntry struct {
	url  string
	info StreamInfo
	at   time.Time
}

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
func (m *Manager) StartJanitor() {
	m.pubMu.Lock()
	if m.pubRun {
		m.pubMu.Unlock()
		return
	}
	m.pubRun = true
	m.stopCh = make(chan struct{})
	stop := m.stopCh
	m.pubMu.Unlock()
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				m.sweepPubs(3 * time.Minute)
			}
		}
	}()
}

// hasReaders 查询 MediaMTX 当前是否还有客户端在读这个通道。
// 第二个返回值表示"查询结果可信"：接口临时失败时不能当成没人看，
// 否则巡检会误杀正在播的转码进程。
func (m *Manager) hasReaders(ch int) (bool, bool) {
	code, body, err := m.do(http.MethodGet, "/v3/paths/get/"+PathName(ch), nil)
	if err != nil || code != http.StatusOK {
		return false, false
	}
	var st struct {
		Readers []json.RawMessage `json:"readers"`
	}
	if json.Unmarshal(body, &st) != nil {
		return false, false
	}
	return len(st.Readers) > 0, true
}

func (m *Manager) sweepPubs(idle time.Duration) {
	// 先把快照拿出来，网络查询（hasReaders 最多 4 秒）不能占着 pubMu，
	// 否则正好撞上 WHEP 建连时会阻塞 Touch/启动逻辑，表现为“偶尔点开很慢”。
	type pubState struct {
		ch  int
		cmd *exec.Cmd
	}
	m.pubMu.Lock()
	list := make([]pubState, 0, len(m.pubs))
	for ch, cmd := range m.pubs {
		list = append(list, pubState{ch, cmd})
	}
	m.pubMu.Unlock()

	var kill []*exec.Cmd
	for _, p := range list {
		// 只要还有 WebRTC/RTSP 读者，就说明画面正在被观看，必须续命。
		// 旧逻辑只在 WHEP 建连时 Touch 一次，结果转码通道看满 3 分钟就被
		// 当成“没人看”杀掉，表现正是“播几分钟画面没了”。
		active, known := m.hasReaders(p.ch)
		if !known {
			continue // 查询失败：保守起见先不杀，下一轮再判断
		}
		if active {
			m.pubMu.Lock()
			if m.pubs[p.ch] == p.cmd {
				m.pubAt[p.ch] = time.Now()
			}
			m.pubMu.Unlock()
			continue
		}
		m.pubMu.Lock()
		if m.pubs[p.ch] == p.cmd && time.Since(m.pubAt[p.ch]) > idle {
			kill = append(kill, p.cmd)
			delete(m.pubs, p.ch)
			delete(m.pubAt, p.ch)
		}
		m.pubMu.Unlock()
	}
	for _, c := range kill {
		if c.Process != nil {
			_ = c.Process.Kill()
		}
	}
}

// transcodeArgs 生成"拉设备流 → 转 H.264 低分辨率 → 推回本机 MediaMTX"的参数表。
//
// 预览是要"快"，不是要"清"：默认压到 960 宽 / 1200k，浏览器解码和网络都轻松，
// 首帧和拖拽明显更快。录像走的是另一条链路（recorder 直接 -c copy 主码流），
// 不受这里影响，仍然是摄像头原始分辨率。
func (m *Manager) transcodeArgs(ch int, rtspURL string) []string {
	rtspLocal := fmt.Sprintf("rtsp://127.0.0.1%s/%s", m.opt.RTSPAddr, PathName(ch))
	return []string{
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-rtsp_transport", "tcp",
		"-i", rtspURL,
		"-an",
		"-c:v", "libx264", "-preset", "veryfast", "-tune", "zerolatency",
		"-profile:v", "main", "-bf", "0", "-pix_fmt", "yuv420p",
		"-vf", "scale='min(960,iw)':-2",
		"-g", "40", "-keyint_min", "40", "-sc_threshold", "0",
		"-x264-params", "bframes=0:repeat-headers=1",
		"-b:v", "1200k", "-maxrate", "1500k", "-bufsize", "2400k",
		"-f", "rtsp", "-rtsp_transport", "tcp", rtspLocal,
	}
}

func quote(s string) string {
	if strings.ContainsAny(s, " \t") {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return s
}

// Codec 返回通道的编码（h264/h265/未知），结果缓存 1 小时。
func (m *Manager) Codec(ch int, rtspURL string) string {
	return m.Info(ch, rtspURL).Codec
}

// StreamInfo 是从设备流里探到的真实参数，添加通道时直接写进数据库。
type StreamInfo struct {
	Codec  string `json:"codec"`  // h264 / h265 / 空
	Width  int    `json:"width"`  // 0 表示没探到
	Height int    `json:"height"` // 0 表示没探到
	FPS    int    `json:"fps"`
	Kbps   int    `json:"kbps"` // 估算值
}

// Info 探测通道的编码、分辨率、帧率，结果缓存 1 小时（按通道 + 地址）。
func (m *Manager) Info(ch int, rtspURL string) StreamInfo {
	m.codecMu.Lock()
	e, ok := m.codecs[ch]
	m.codecMu.Unlock()
	if ok && e.url == rtspURL && time.Since(e.at) < time.Hour {
		return e.info
	}
	info := m.probeStream(rtspURL)
	m.codecMu.Lock()
	m.codecs[ch] = codecEntry{url: rtspURL, info: info, at: time.Now()}
	m.codecMu.Unlock()
	return info
}

func (m *Manager) probeStream(rtspURL string) StreamInfo {
	var info StreamInfo
	if m.opt.FFmpeg == "" {
		return info
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.opt.FFmpeg, "-hide_banner", "-rtsp_transport", "tcp",
		"-i", rtspURL, "-t", "0.3", "-f", "null", "-")
	setProcAttr(cmd)
	out, _ := cmd.CombinedOutput()
	info = parseStreamInfo(string(out))
	return info
}

var (
	reVideoSize = regexp.MustCompile(`(\d{2,5})x(\d{2,5})`)
	reFPS       = regexp.MustCompile(`([\d.]+)\s+(?:fps|tbr)`)
	reBitrate   = regexp.MustCompile(`bitrate:\s*(\d+)\s*kb/s`)
)

// parseStreamInfo 从 ffmpeg 的 stderr 里抠出编码、分辨率、帧率、码率。
// 例：Stream #0:0: Video: hevc (Main), yuvj420p, 2304x1296, 10 fps, 10 tbr
func parseStreamInfo(raw string) StreamInfo {
	var info StreamInfo
	low := strings.ToLower(raw)
	switch {
	case strings.Contains(low, "video: hevc"), strings.Contains(low, "video: h265"):
		info.Codec = "h265"
	case strings.Contains(low, "video: h264"):
		info.Codec = "h264"
	}
	// 只看视频行，避免命中 SDP 里别的数字
	for _, line := range strings.Split(raw, "\n") {
		if !strings.Contains(line, "Video:") {
			continue
		}
		if m := reVideoSize.FindStringSubmatch(line); len(m) == 3 {
			info.Width, _ = strconv.Atoi(m[1])
			info.Height, _ = strconv.Atoi(m[2])
		}
		if m := reFPS.FindStringSubmatch(line); len(m) == 2 {
			f, _ := strconv.ParseFloat(m[1], 64)
			if f >= 1 && f <= 120 {
				info.FPS = int(f + 0.5)
			}
		}
		break
	}
	if m := reBitrate.FindStringSubmatch(raw); len(m) == 2 {
		info.Kbps, _ = strconv.Atoi(m[1])
	}
	if info.Kbps == 0 && info.Width > 0 {
		// 兜底估算：像素率越高码率越大，经验系数对 H.264/H.265 都够用
		fps := info.FPS
		if fps == 0 {
			fps = 25
		}
		info.Kbps = info.Width * info.Height * fps / 12000
		if info.Kbps < 256 {
			info.Kbps = 256
		}
	}
	return info
}

// RemovePath 删除通道对应的路径（删除通道时调用）。
func (m *Manager) RemovePath(ch int) {
	_, _, _ = m.do(http.MethodDelete, "/v3/config/paths/delete/"+PathName(ch), nil)
}

// WebRTCPathURL 返回浏览器可用的 WHEP 地址。
func (m *Manager) WebRTCPathURL(ch int) string {
	return fmt.Sprintf("http://%s/%s/whep", hostOnly(m.opt.WHEPAddr, 8889), PathName(ch))
}

func (m *Manager) do(method, path string, body []byte) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, "http://"+m.opt.APIAddr+path, rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c := &http.Client{Timeout: 4 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("MediaMTX 管理接口不可达: %w", err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode, out, nil
}

func hostOnly(addr string, defPort int) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Sprintf("127.0.0.1:%d", defPort)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

func portInUse(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// ProxyWHEP 把浏览器的 WHEP 请求转发到 MediaMTX（同源，避免前端跨端口）。
func ProxyTarget(base, pathName string) (*url.URL, error) {
	b, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil {
		return nil, err
	}
	return b.JoinPath(pathName, "whep"), nil
}
