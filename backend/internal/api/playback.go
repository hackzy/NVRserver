package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"nvrserver/internal/media"
	"nvrserver/internal/store"
)

func (s *Server) playbackSegments(w http.ResponseWriter, r *http.Request) {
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
	segs, err := s.st.ListSegments(ch, day)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	days, _ := s.st.RecentDays(14)

	type item struct {
		Start   int64  `json:"start"` // 当天 00:00 起的秒偏移
		End     int64  `json:"end"`
		StartTs int64  `json:"start_ts"`
		EndTs   int64  `json:"end_ts"`
		Type    string `json:"type"`
		ID      string `json:"id,omitempty"`
		Conf    int    `json:"conf,omitempty"`
		Ack     bool   `json:"ack,omitempty"`
		Alarm   string `json:"alarm_type,omitempty"`
		Level   string `json:"level,omitempty"`
		Path    string `json:"path"`
		Size    int64  `json:"size"`
		URL     string `json:"url"`
		OrigURL string `json:"orig_url"`
	}
	base := dayStart(day)
	out := make([]item, 0, len(segs))
	for _, g := range segs {
		href := "/api/playback/stream?path=" + g.Path
		out = append(out, item{
			Start: g.StartTs - base, End: g.EndTs - base,
			StartTs: g.StartTs, EndTs: g.EndTs, Type: g.Kind,
			Path: g.Path, Size: g.Size,
			URL:     href + "&q=540",
			OrigURL: href + "&q=orig",
		})
	}
	// 事件报警点：不管通道是全天连续还是移动侦测，报警都要落到事件时间轴上；
	// 这类点没有独立视频文件，点它时前端会落到下面覆盖该时刻的连续片段。
	if alarms, err := s.st.ListAlarmsBetween(base, base+86400); err == nil {
		dev, _ := s.st.GetDevice(ch)
		for _, a := range alarms {
			if !alarmOfChannel(a, ch, dev) {
				continue
			}
			out = append(out, item{
				Start: a.Ts - base, End: a.Ts - base + 20,
				StartTs: a.Ts, EndTs: a.Ts + 20,
				Type: "alarm", ID: a.ID, Conf: a.Conf, Ack: a.Ack,
				Alarm: a.Type, Level: a.Level,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	ok(w, map[string]any{
		"ch":       ch,
		"channel":  s.st.ChannelOf(ch),
		"date":     day,
		"segments": out,
		"days":     days,
		"total":    len(out),
	})
}

func dayStart(day string) int64 {
	t, err := time.ParseInLocation("2006-01-02", day, time.Local)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// safeRecordPath 确保请求的录像文件位于录像根目录内。
func (s *Server) safeRecordPath(p string) (string, error) {
	if p == "" {
		return "", fmt.Errorf("缺少 path 参数")
	}
	full, err := filepath.Abs(filepath.FromSlash(p))
	if err != nil {
		return "", err
	}
	inside := false
	for _, root := range s.recordRoots() {
		abs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		if full == abs || strings.HasPrefix(full, abs+string(os.PathSeparator)) {
			inside = true
			break
		}
	}
	if !inside {
		return "", fmt.Errorf("非法路径")
	}
	if _, err := os.Stat(full); err != nil {
		return "", fmt.Errorf("录像文件不存在")
	}
	return full, nil
}

// pbProfile 是回放转码档位。摄像头普遍是 H.265，浏览器多数不支持硬解，
// 直连原文件会黑屏，所以回放统一走"低码率 H.264 代理"，导出仍用原文件。
type pbProfile struct {
	Name    string
	Height  int
	FPS     int
	Bitrate string
	Maxrate string
	Bufsize string
	GOP     int
}

var pbProfiles = map[string]pbProfile{
	"360": {Name: "360", Height: 360, FPS: 10, Bitrate: "320k", Maxrate: "420k", Bufsize: "800k", GOP: 20},
	"540": {Name: "540", Height: 540, FPS: 12, Bitrate: "700k", Maxrate: "900k", Bufsize: "1400k", GOP: 24},
	"720": {Name: "720", Height: 720, FPS: 15, Bitrate: "1400k", Maxrate: "1800k", Bufsize: "2800k", GOP: 30},
}

func pickProfile(q string) pbProfile {
	q = strings.ToLower(strings.TrimSpace(q))
	q = strings.TrimSuffix(q, "p")
	switch q {
	case "360":
		return pbProfiles["360"]
	case "720", "hd":
		return pbProfiles["720"]
	default:
		return pbProfiles["540"]
	}
}

// playbackStream 输出回放视频流。
//   - q=orig：直接下发原始 mp4（Range 支持，秒开、可拖动），给"原画"档与导出预览用；
//   - 其他档位：服务端按需转码成低码率 H.264 分片 mp4（fragmented mp4）实时推流，
//     t 为片段内起始秒，浏览器不带 Range 也能播，拖动=重新发起一次带 t 的请求。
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
	ffmpeg, err := exec.LookPath(s.cfg.Media.FFmpeg)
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

type pbSnapReq struct {
	Ch    int64   `json:"ch"`
	Ts    int64   `json:"ts"`
	Path  string  `json:"path"`  // 直接指定片段文件（单帧步进用，避免按秒反查）
	Off   float64 `json:"off"`   // 片段内相对秒数（支持小数，精确到帧）
	Still bool    `json:"still"` // 单帧步进用，不写操作日志
}

// playbackSnapshot 从回放时间点抽帧，用于"截图/证据留存"和单帧步进。
func (s *Server) playbackSnapshot(w http.ResponseWriter, r *http.Request) {
	var req pbSnapReq
	if err := decodeJSON(r, &req); err != nil || req.Ch <= 0 {
		fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	var (
		full   string
		segTs  int64
		offset float64
	)
	if req.Path != "" {
		var err error
		full, err = s.safeRecordPath(req.Path)
		if err != nil {
			fail(w, http.StatusNotFound, err.Error())
			return
		}
		offset = req.Off
		if offset < 0 {
			offset = 0
		}
		if seg, okSeg := s.idx.ParseSegmentPath(full); okSeg {
			segTs = seg.StartTs + int64(offset)
		}
	} else {
		if req.Ts <= 0 {
			fail(w, http.StatusBadRequest, "缺少 ts 或 path")
			return
		}
		segs, err := s.st.SegmentsBetween(req.Ch, req.Ts-2, req.Ts+2)
		if err != nil || len(segs) == 0 {
			fail(w, http.StatusNotFound, "该时间点没有录像")
			return
		}
		var err2 error
		full, err2 = s.safeRecordPath(segs[0].Path)
		if err2 != nil {
			fail(w, http.StatusNotFound, err2.Error())
			return
		}
		segTs = req.Ts
		offset = float64(req.Ts - segs[0].StartTs)
		if offset < 0 {
			offset = 0
		}
	}
	ffmpeg, err := exec.LookPath(s.cfg.Media.FFmpeg)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "未找到 ffmpeg")
		return
	}
	dir := filepath.Join(s.cfg.Storage.SnapshotRoot, time.Now().Format("2006-01-02"))
	if req.Still {
		dir = filepath.Join(s.cfg.Storage.SnapshotRoot, "_still")
	}
	_ = os.MkdirAll(dir, 0o755)
	name := fmt.Sprintf("CH%02d_%s.jpg", req.Ch, time.Now().Format("150405.000"))
	if req.Still {
		name = fmt.Sprintf("CH%02d_%d_%03d.jpg", req.Ch, segTs, int(offset*1000)%1000)
	}
	dst := filepath.Join(dir, name)
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-ss", strconv.FormatFloat(offset, 'f', 3, 64), "-i", full, "-frames:v", "1", "-q:v", "2", dst)
	if out, err := cmd.CombinedOutput(); err != nil {
		fail(w, http.StatusInternalServerError, "抽帧失败: "+strings.TrimSpace(string(out)))
		return
	}
	if !req.Still {
		_ = s.st.AddLog("录像", s.st.ChannelOf(req.Ch),
			fmt.Sprintf("回放截图 CH%02d @ %s", req.Ch, time.Unix(segTs, 0).Format("2006-01-02 15:04:05")),
			s.current(r).User.Name, "ok")
	}
	rel, _ := filepath.Rel(s.cfg.Storage.SnapshotRoot, dst)
	ok(w, map[string]any{"path": dst, "url": "/media/snap/" + filepath.ToSlash(rel)})
}
// recordRoots 返回所有录像目录（多目录 = 多块硬盘）。
func (s *Server) recordRoots() []string {
	if s.Vol != nil {
		return s.Vol.Roots()
	}
	return s.cfg.Storage.Roots()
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
	segs, err := s.st.SegmentsBetween(ch, base+int64(from), base+int64(to))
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

	ffmpeg := s.cfg.Media.FFmpeg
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
	_ = s.st.AddLog("导出", s.st.ChannelOf(ch),
		fmt.Sprintf("回放直接下载 CH%02d %s %s–%s（%s）", ch, day, hms(from), hms(to), fmtSize(fi.Size())),
		s.current(r).User.Name, "ok")
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	w.Header().Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
	http.ServeFile(w, r, out)
}

func hms(sec int) string {
	return fmt.Sprintf("%02d:%02d:%02d", sec/3600, (sec/60)%60, sec%60)
}

// alarmOfChannel 判断一条报警是否属于某个通道。
// 新报警的 Ch 写的是 CHxx；老数据写的是设备名，只能靠 meta 里的 IP 或名称兜底匹配。
func alarmOfChannel(a store.Alarm, ch int64, d *store.Device) bool {
	if n, ok := channelNo(a.Ch); ok {
		return n == ch
	}
	if d == nil || d.ID == 0 {
		return false
	}
	var meta struct {
		IP string `json:"ip"`
	}
	if json.Unmarshal([]byte(a.Meta), &meta) == nil && meta.IP != "" {
		return meta.IP == d.IP
	}
	return a.Ch == d.Name
}

func channelNo(s string) (int64, bool) {
	if len(s) >= 3 && strings.EqualFold(s[:2], "CH") {
		if n, err := strconv.ParseInt(s[2:], 10, 64); err == nil {
			return n, true
		}
	}
	return 0, false
}
