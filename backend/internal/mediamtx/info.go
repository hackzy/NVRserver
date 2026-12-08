// 码流信息探测与解析。
package mediamtx

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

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
