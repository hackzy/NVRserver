// 回放流代理：把 ffmpeg 输出的分片转给浏览器。
package api

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

func (s *Server) playbackStream(w http.ResponseWriter, r *http.Request) {
	full, err := s.safeRecordPath(r.URL.Query().Get("path"))
	if err != nil {
		fail(w, http.StatusNotFound, err.Error())
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if q == "orig" || q == "source" {
		if ext := strings.ToLower(filepath.Ext(full)); ext == ".mp4" || ext == ".m4s" {
			w.Header().Set("Content-Type", "video/mp4")
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("X-Playback-Mode", "direct")
		http.ServeFile(w, r, full)
		return
	}
	start, _ := strconv.ParseFloat(r.URL.Query().Get("t"), 64)
	if start < 0 {
		start = 0
	}
	s.proxyPlayback(w, r, full, pickProfile(q), start)
}

// proxyPlayback 用 ffmpeg 把原始片段实时转成低码率 H.264 的 fragmented mp4 推给浏览器。
// 只解码一次、只编码一次，播放时才有 CPU 开销；不落盘、不留缓存。
func (s *Server) proxyPlayback(w http.ResponseWriter, r *http.Request, full string, p pbProfile, start float64) {
	ffmpeg, err := exec.LookPath(s.config.Media.FFmpeg)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "未找到 ffmpeg，无法转码回放")
		return
	}
	select {
	case s.pbSem <- struct{}{}:
		defer func() { <-s.pbSem }()
	default:
		fail(w, http.StatusTooManyRequests, "回放转码并发已满，请暂停其它回放窗口后重试")
		return
	}

	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	// -ss 放在 -i 前面：按关键帧快速定位，避免每次拖动都从头解码整段文件
	if start > 0.2 {
		args = append(args, "-ss", strconv.FormatFloat(start, 'f', 3, 64))
	}
	args = append(args,
		"-i", full,
		"-map", "0:v:0", "-map", "0:a:0?",
		"-vf", fmt.Sprintf("scale=-2:%d,fps=%d", p.Height, p.FPS),
		"-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-pix_fmt", "yuv420p",
		"-b:v", p.Bitrate, "-maxrate", p.Maxrate, "-bufsize", p.Bufsize,
		"-g", strconv.Itoa(p.GOP),
		"-c:a", "aac", "-b:a", "48k", "-ac", "1",
		"-movflags", "frag_keyframe+empty_moov+default_base_moof",
		"-f", "mp4", "pipe:1",
	)
	ctx := r.Context()
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &limitedBuffer{buf: &stderr, limit: 2048}
	cmd.Stdout = w
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Playback-Mode", "proxy-"+p.Name)
	w.WriteHeader(http.StatusOK)
	if f, okf := w.(http.Flusher); okf {
		f.Flush()
	}
	if err := cmd.Start(); err != nil {
		log.Printf("回放转码启动失败: %v", err)
		return
	}
	if err := cmd.Wait(); err != nil && ctx.Err() == nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 200 {
			msg = msg[len(msg)-200:]
		}
		log.Printf("回放转码中断 %s: %v %s", filepath.Base(full), err, msg)
	}
}

type limitedBuffer struct {
	buf   *bytes.Buffer
	limit int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len() < l.limit {
		l.buf.Write(p)
	}
	return len(p), nil
}
