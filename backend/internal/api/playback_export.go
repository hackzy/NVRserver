// 录像导出任务与后台执行。
package api

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"nvrserver/internal/media"
	"nvrserver/internal/store"
)

// recordRoots 返回所有录像目录（多目录 = 多块硬盘）。
func (s *Server) recordRoots() []string {
	if s.Vol != nil {
		return s.Vol.Roots()
	}
	return s.config.Storage.Roots()
}

// playbackExport 把选定时间段直接拼成一个 mp4 交给浏览器下载：
// 不写导出目录、不进任务队列，导出用的始终是原始录像文件。
func (s *Server) playbackExport(w http.ResponseWriter, r *http.Request) {
	ch, err := strconv.ParseInt(r.URL.Query().Get("ch"), 10, 64)
	if err != nil || ch <= 0 {
		fail(w, http.StatusBadRequest, "缺少有效的通道号 ch")
		return
	}
	day, err := store.ParseDay(r.URL.Query().Get("date"))
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	from, err1 := strconv.Atoi(r.URL.Query().Get("from"))
	to, err2 := strconv.Atoi(r.URL.Query().Get("to"))
	if err1 != nil || err2 != nil || from < 0 || to > 86400 || to <= from {
		fail(w, http.StatusBadRequest, "请选择有效的起止时间（精确到秒）")
		return
	}
	base := dayStart(day)
	segs, err := s.store.SegmentsBetween(ch, base+int64(from), base+int64(to))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	var files []string
	var firstTs int64
	for _, g := range segs {
		p := filepath.FromSlash(g.Path)
		if _, err := os.Stat(p); err != nil {
			continue
		}
		files = append(files, p)
		if firstTs == 0 || g.StartTs < firstTs {
			firstTs = g.StartTs
		}
	}
	if len(files) == 0 {
		fail(w, http.StatusNotFound, "该时间段没有可导出的录像（最新分片可能还在录制，稍后再试）")
		return
	}
	offset := base + int64(from) - firstTs
	if offset < 0 {
		offset = 0
	}
	dur := to - from

	root := s.recordRoots()[0]
	bestFree := -1.0
	for _, r := range s.recordRoots() {
		total, used, err := media.DiskUsage(r)
		if err != nil || total == 0 {
			continue
		}
		free := float64(total-used) / (1 << 30)
		if free > bestFree {
			bestFree, root = free, r
		}
	}
	tmpDir := filepath.Join(root, "_export_tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		fail(w, http.StatusInternalServerError, "无法创建临时目录: "+err.Error())
		return
	}
	name := fmt.Sprintf("CH%02d_%s_%s-%s.mp4", ch, strings.ReplaceAll(day, "-", ""), strings.ReplaceAll(hms(from), ":", ""), strings.ReplaceAll(hms(to), ":", ""))
	out := filepath.Join(tmpDir, fmt.Sprintf("%d_%s.mp4", time.Now().UnixNano(), strings.ReplaceAll(strings.TrimSuffix(name, ".mp4"), ":", "")))
	list, err := media.WriteConcatList(files)
	if err != nil {
		fail(w, http.StatusInternalServerError, "生成拼片清单失败")
		return
	}
	defer os.Remove(list)
	defer os.Remove(out)

	ffmpeg := s.config.Media.FFmpeg
	timeout := time.Duration(dur+120) * time.Second
	if timeout > 30*time.Minute {
		timeout = 30 * time.Minute
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	args := []string{
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-f", "concat", "-safe", "0", "-i", list,
		"-ss", strconv.FormatInt(offset, 10), "-t", strconv.Itoa(dur),
		"-c", "copy", "-movflags", "+faststart",
		out,
	}
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &limitedBuffer{buf: &stderr, limit: 4096}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		log.Printf("回放导出失败: %v %s", err, msg)
		_ = os.WriteFile(filepath.Join(tmpDir, "last_error.txt"), []byte(err.Error()+"\n"+msg), 0o644)
		fail(w, http.StatusInternalServerError, "导出失败，请稍后重试或改用导出页")
		return
	}
	fi, err := os.Stat(out)
	if err != nil || fi.Size() == 0 {
		fail(w, http.StatusInternalServerError, "导出文件为空")
		return
	}
	_ = s.store.AddLog("导出", s.store.ChannelOf(ch),
		fmt.Sprintf("回放直接下载 CH%02d %s %s–%s（%s）", ch, day, hms(from), hms(to), fmtSize(fi.Size())),
		s.current(r).User.Name, "ok")
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	w.Header().Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
	http.ServeFile(w, r, out)
}
