// 移动侦测事件录像：预录拼接与事件片段生成。
package recorder

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"nvrserver/internal/media"
	"nvrserver/internal/store"
)

func (m *Manager) Event(ch int, evKind string) string {
	if !m.config.Media.RecordEnabled {
		return ""
	}
	rule, err := m.store.GetRule(ch)
	if err != nil || rule == nil {
		return ""
	}
	// 移动侦测 / 报警联动都要生成事件片段：用户要的是"事件前后这一分钟"能马上回放，
	// 只靠 10 分钟一片的连续录像，正在写的那片没封口前点事件时间会提示没有录像文件。
	if rule.Mode != "motion" && rule.Mode != "alarm" {
		return ""
	}
	if !rule.EventRecordingAt(time.Now()) {
		return ""
	}
	dur := rule.EventSec
	if dur <= 0 {
		dur = 30
	}
	if dur > 300 {
		dur = 300
	}

	t0 := time.Now()
	m.eventMu.Lock()
	if m.eventRun[ch] {
		// 窗口内又来事件：延长录像结束时间，而不是再拼一段。
		// 但必须给一段事件设上限，持续运动时不能无限延长成一个巨型文件。
		until := t0.Unix() + int64(dur)
		if start := m.eventStart[ch]; start > 0 && until > start+maxEventSpan {
			until = start + maxEventSpan
		}
		if m.eventUntil[ch] < until {
			m.eventUntil[ch] = until
		}
		m.lastEvent[ch] = t0.Unix()
		m.eventMu.Unlock()
		return ""
	}
	m.eventRun[ch] = true
	m.eventStart[ch] = t0.Unix()
	m.eventUntil[ch] = t0.Unix() + int64(dur)
	m.lastEvent[ch] = t0.Unix()
	m.eventMu.Unlock()

	root := m.rootFor(ch)
	go m.eventWorker(ch, t0, evKind, rule, root)
	return ""
}

func (m *Manager) eventWorker(ch int, t0 time.Time, evKind string, rule *store.RecordRule, root string) {
	defer func() {
		m.eventMu.Lock()
		m.eventRun[ch] = false
		m.eventUntil[ch] = 0
		m.eventStart[ch] = 0
		m.eventMu.Unlock()
		m.publish()
	}()

	pre := rule.PreSec
	if pre < 0 {
		pre = 0
	}
	if pre > 30 {
		pre = 30
	}
	state, _, _ := m.preBufState(ch)
	if pre > 0 && state == "running" {
		// 事件一发生就把"事前切片"拷一份出来，否则等事件录完，环形缓冲已经把老切片覆盖掉了
		grab := m.grabPreBuf(ch, t0, pre)
		if grab == "" {
			// 预录进程刚启动/刚重连还没有可用切片：别干等事件窗口结束才回退，直接开始抓流
			m.logCh(ch, fmt.Sprintf("收到%s事件：预录暂无可用切片，改为直接抓流录像 %d 秒", evKind, rule.EventSec), "warn")
		} else {
			defer os.RemoveAll(grab)
			m.logCh(ch, fmt.Sprintf("收到%s事件：预录已就绪，录 %d 秒（含事前 %d 秒）", evKind, rule.EventSec, pre), "warn")
			for {
				m.eventMu.Lock()
				until := m.eventUntil[ch]
				m.eventMu.Unlock()
				if time.Now().Unix() >= until {
					break
				}
				sleepCtx(m.ctxOrBackground(), 500*time.Millisecond)
			}
			if m.assemblePreBuf(ch, t0, pre, grab, root) {
				return
			}
			m.logCh(ch, "预录拼片失败，回退为直接抓流录像", "warn")
		}
	}
	m.recordDirect(ch, evKind, rule.EventSec, root)
}

// chunkReady 判断切片是否已经写完：mp4 的 moov 索引是关片时才落盘的，
// 正在写的切片尾部读不到 moov，直接拼会中断。
func chunkReady(p string, size int64) bool {
	if size < 16384 {
		return false
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	const tail = 256 * 1024
	start := size - tail
	if start < 0 {
		start = 0
	}
	buf := make([]byte, size-start)
	if _, err := f.ReadAt(buf, start); err != nil && err != io.EOF {
		return false
	}
	return bytes.Contains(buf, []byte("moov"))
}

// grabPreBuf 在事件发生的瞬间把"事前 pre 秒"的切片拷到临时目录，等事件录完再一起拼。
func (m *Manager) grabPreBuf(ch int, t0 time.Time, pre int) string {
	dir := m.preBufDir(ch)
	from := t0.Add(-time.Duration(pre+4) * time.Second)
	files, err := collectPreFiles(dir, from, t0.Add(time.Second))
	if err != nil || len(files) == 0 {
		return ""
	}
	// 分段封装器按关键帧切片，实测每片约 2.5 秒：只留最近 ceil(pre/2.5) 片，长度贴近设定值
	want := int((float64(pre)+2.4)/2.5) + 1
	if want < 1 {
		want = 1
	}
	if len(files) > want {
		files = files[len(files)-want:]
	}
	gdir := filepath.Join(dir, fmt.Sprintf("grab_%d", t0.UnixNano()))
	if err := os.MkdirAll(gdir, 0o755); err != nil {
		return ""
	}
	copied := 0
	for i, f := range files {
		dst := filepath.Join(gdir, fmt.Sprintf("p_%03d.mp4", i))
		if err := copyFile(f, dst); err == nil {
			copied++
		}
	}
	if copied == 0 {
		_ = os.RemoveAll(gdir)
		return ""
	}
	return gdir
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// assemblePreBuf 把"事前抓取的切片 + 事件时段新写的切片"拼成一个完整事件片段。
func (m *Manager) assemblePreBuf(ch int, t0 time.Time, pre int, grab string, root string) bool {
	ffmpeg, err := exec.LookPath(m.config.Media.FFmpeg)
	if err != nil {
		return false
	}
	var files []string
	grabN, liveN := 0, 0
	if grab != "" {
		if g, err := collectPreFiles(grab, time.Time{}, time.Now()); err == nil {
			files = append(files, g...)
			grabN = len(g)
		}
	}
	// 事件开始之后新写的切片；跳过还没写完的最后一片
	dir := m.preBufDir(ch)
	until := time.Now().Add(-1500 * time.Millisecond)
	live, lerr := collectPreFiles(dir, t0, until)
	if lerr == nil {
		files = append(files, live...)
		liveN = len(live)
	}
	m.logCh(ch, fmt.Sprintf("预录拼片：事前 %d 片 + 事件 %d 片（窗口 %s ~ %s）",
		grabN, liveN, t0.Format("15:04:05.0"), until.Format("15:04:05.0")), "ok")
	if len(files) == 0 {
		return false
	}

	startT := t0.Add(-time.Duration(pre) * time.Second)
	evDir := filepath.Join(root, startT.Format("2006-01-02"), fmt.Sprintf("CH%02d_EV", ch))
	if err := os.MkdirAll(evDir, 0o755); err != nil {
		return false
	}
	dst := filepath.Join(evDir, startT.Format("150405")+".mp4")
	for i := 0; ; i++ {
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			break
		}
		if i >= 8 {
			return false
		}
		dst = filepath.Join(evDir, startT.Add(time.Duration(i+1)*time.Second).Format("150405")+".mp4")
	}

	list, err := media.WriteConcatList(files)
	if err != nil {
		return false
	}
	defer os.Remove(list)

	ctx, cancel := context.WithTimeout(m.ctxOrBackground(), 120*time.Second)
	defer cancel()
	args := []string{
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-f", "concat", "-safe", "0", "-i", list,
		"-map", "0:v:0", "-map", "0:a:0?",
		"-c", "copy", "-movflags", "+faststart",
		dst,
	}
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	var out strings.Builder
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		_ = os.Remove(dst)
		m.logCh(ch, "预录拼片失败: "+strings.TrimSpace(out.String()), "bad")
		return false
	}
	if seg, okSeg := m.indexer.ParseSegmentPath(dst); okSeg {
		_, _ = m.store.UpsertSegment(seg)
	}
	if m.hub != nil {
		m.hub.Publish("record", map[string]any{"type": "record", "ch": ch, "path": dst, "kind": "motion"})
	}
	size := int64(0)
	if fi, err := os.Stat(dst); err == nil {
		size = fi.Size()
	}
	m.logCh(ch, fmt.Sprintf("事件片段已生成（含预录 %d 秒）：%s（%.1f MB）", pre, filepath.Base(dst), float64(size)/1048576), "ok")
	return true
}

// recordDirect 是预录不可用时的兜底：事件来了才开始拉流录 event_sec 秒。
func (m *Manager) recordDirect(ch int, evKind string, dur int, root string) {
	ffmpeg, err := exec.LookPath(m.config.Media.FFmpeg)
	if err != nil {
		m.logCh(ch, "事件录像失败：未找到 ffmpeg", "bad")
		return
	}
	if dur <= 0 {
		dur = 30
	}
	if dur > 300 {
		dur = 300
	}
	dev, err := m.store.GetDevice(int64(ch))
	if err != nil {
		return
	}
	rtsp := store.BuildRTSP(dev)
	if rtsp == "" {
		return
	}
	nowT := time.Now()
	dir := filepath.Join(root, nowT.Format("2006-01-02"), fmt.Sprintf("CH%02d_EV", ch))
	_ = os.MkdirAll(dir, 0o755)
	dst := filepath.Join(dir, nowT.Format("150405")+".mp4")

	ctx, cancel := context.WithTimeout(m.ctxOrBackground(), time.Duration(dur+40)*time.Second)
	defer cancel()
	args := []string{
		"-hide_banner", "-loglevel", "warning", "-nostdin", "-y",
		"-rtsp_transport", "tcp",
	}
	// 断流防卡死：socket 10 秒无数据即退出（参数名按 ffmpeg 版本自动适配）
	args = append(args, rtspTimeoutArgs(ffmpeg)...)
	args = append(args,
		"-i", rtsp,
		"-t", strconv.Itoa(dur),
		"-map", "0:v:0", "-map", "0:a:0?",
		"-c:v", "copy", "-c:a", "aac", "-b:a", "64k",
		"-movflags", "+faststart",
		dst,
	)
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		m.logCh(ch, "事件录像启动失败: "+err.Error(), "bad")
		return
	}
	m.logCh(ch, fmt.Sprintf("收到%s事件，开始录像 %d 秒（无预录）", evKind, dur), "warn")
	waitErr := cmd.Wait()
	if seg, ok := m.indexer.ParseSegmentPath(dst); ok {
		_, _ = m.store.UpsertSegment(seg)
		m.logCh(ch, fmt.Sprintf("%s事件片段已生成：%s", evKind, filepath.Base(dst)), "ok")
		if m.hub != nil {
			m.hub.Publish("record", map[string]any{"type": "record", "ch": ch, "path": dst, "kind": "motion"})
		}
		return
	}
	msg := strings.TrimSpace(stderr.String())
	if len(msg) > 240 {
		msg = msg[len(msg)-240:]
	}
	m.logCh(ch, fmt.Sprintf("%s事件录像失败：%v %s", evKind, waitErr, msg), "bad")
}

// ---- 预录环形缓冲 ----
