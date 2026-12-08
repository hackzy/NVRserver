// 手机端回放：iOS Safari/Chrome 对无长度限制的 fragmented MP4 支持不稳定，
// 这里把录像按需转成 HLS（TS 分片 + m3u8 播放列表），交给系统播放器原生播放。
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// playbackHLSSession 是一次按需 HLS 转码。播放列表和分片保存在缓存目录，
// 浏览器可以边转码边播放，不需要等整个片段转完。
type playbackHLSSession struct {
	dir       string
	cancel    context.CancelFunc
	expiresAt time.Time
}

// playbackHLSStart 接收 path/q/t，启动一路 HLS 转码并返回播放列表地址。
func (s *Server) playbackHLSStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string  `json:"path"`
		Q    string  `json:"q"`
		T    float64 `json:"t"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "请求参数格式不正确")
		return
	}
	full, err := s.safeRecordPath(req.Path)
	if err != nil {
		fail(w, http.StatusNotFound, err.Error())
		return
	}
	start := req.T
	if start < 0 {
		start = 0
	}
	if req.Q == "" || strings.EqualFold(req.Q, "orig") {
		fail(w, http.StatusBadRequest, "HLS 只用于转码回放")
		return
	}
	p := pickProfile(req.Q)

	ffmpeg, err := exec.LookPath(s.config.Media.FFmpeg)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "未找到 ffmpeg，无法转码回放")
		return
	}
	select {
	case s.pbSem <- struct{}{}:
	default:
		fail(w, http.StatusTooManyRequests, "回放转码并发已满，请暂停其它回放窗口后重试")
		return
	}

	id, err := randomToken(16)
	if err != nil {
		<-s.pbSem
		fail(w, http.StatusInternalServerError, "创建回放会话失败")
		return
	}
	dir := filepath.Join(filepath.Dir(s.config.DBPath), "cache", "hls", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		<-s.pbSem
		fail(w, http.StatusInternalServerError, "创建回放缓存目录失败")
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	// 与代理回放一致：-ss 放在 -i 前，按关键帧快速定位。
	if start > 0.2 {
		args = append(args, "-ss", strconv.FormatFloat(start, 'f', 3, 64))
	}
	args = append(args,
		"-i", full,
		"-map", "0:v:0", "-map", "0:a:0?",
		"-vf", fmt.Sprintf("scale=-2:%d,fps=%d", p.Height, p.FPS),
		"-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-pix_fmt", "yuv420p",
		"-b:v", p.Bitrate, "-maxrate", p.Maxrate, "-bufsize", p.Bufsize,
		"-g", strconv.Itoa(p.GOP), "-keyint_min", strconv.Itoa(p.GOP), "-sc_threshold", "0",
		"-c:a", "aac", "-b:a", "48k", "-ac", "1",
		"-f", "hls", "-hls_time", "2", "-hls_list_size", "0",
		"-hls_playlist_type", "event", "-hls_flags", "independent_segments",
		"-hls_segment_filename", filepath.Join(dir, "seg_%05d.ts"),
		filepath.Join(dir, "index.m3u8"),
	)
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	var stderr limitedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		cancel()
		<-s.pbSem
		_ = os.RemoveAll(dir)
		fail(w, http.StatusServiceUnavailable, "启动回放转码失败")
		return
	}

	sess := &playbackHLSSession{dir: dir, cancel: cancel, expiresAt: time.Now().Add(30 * time.Minute)}
	s.hlsMu.Lock()
	s.hlsSessions[id] = sess
	s.hlsMu.Unlock()
	go func() {
		err := cmd.Wait()
		<-s.pbSem
		if err != nil && ctx.Err() == nil {
			msg := strings.TrimSpace(stderr.buf.String())
			if len(msg) > 240 {
				msg = msg[len(msg)-240:]
			}
			log.Printf("HLS 转码中断 %s: %v %s", filepath.Base(full), err, msg)
		}
	}()

	ok(w, map[string]any{
		"id":   id,
		"url":  "/api/playback/hls/" + id + "/playlist.m3u8",
		"mode": "hls",
	})
}

// playbackHLSPlaylist 返回 m3u8。首片尚未生成时短暂等待，避免手机直接报 404。
func (s *Server) playbackHLSPlaylist(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	sess := s.lookupHLSSession(id)
	if sess == nil {
		http.NotFound(w, r)
		return
	}
	playlist := filepath.Join(sess.dir, "index.m3u8")
	for i := 0; i < 20; i++ {
		if _, err := os.Stat(playlist); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, playlist)
}

// playbackHLSFile 返回 TS 分片，带 Range 支持，方便手机拖动和重连。
func (s *Server) playbackHLSFile(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	file := chi.URLParam(r, "file")
	if !strings.HasPrefix(file, "seg_") || !strings.HasSuffix(file, ".ts") || strings.Contains(file, "..") {
		http.NotFound(w, r)
		return
	}
	sess := s.lookupHLSSession(id)
	if sess == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.ServeFile(w, r, filepath.Join(sess.dir, filepath.Base(file)))
}

// playbackHLSStop 释放一路 HLS 会话，客户端切换片段或离开回放页时调用。
func (s *Server) playbackHLSStop(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	s.hlsMu.Lock()
	sess := s.hlsSessions[id]
	delete(s.hlsSessions, id)
	s.hlsMu.Unlock()
	if sess != nil {
		sess.cancel()
		_ = os.RemoveAll(sess.dir)
	}
	ok(w, nil)
}

// lookupHLSSession 取会话并顺手清理过期会话，避免缓存目录无限增长。
func (s *Server) lookupHLSSession(id string) *playbackHLSSession {
	s.hlsMu.Lock()
	defer s.hlsMu.Unlock()
	for key, sess := range s.hlsSessions {
		if time.Now().After(sess.expiresAt) {
			sess.cancel()
			_ = os.RemoveAll(sess.dir)
			delete(s.hlsSessions, key)
		}
	}
	return s.hlsSessions[id]
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
