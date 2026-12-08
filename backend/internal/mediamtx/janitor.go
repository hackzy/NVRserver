// 无读者路径的回收、转码参数与编码探测。
package mediamtx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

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
