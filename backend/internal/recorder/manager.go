// Package recorder 通过 ffmpeg 以 -c copy 方式把 RTSP 拉流切成 10 分钟片段。
// 每路通道一个受监管协程，断线按 1s→30s 指数退避重连。
package recorder

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"nvrserver/internal/config"
	"nvrserver/internal/media"
	"nvrserver/internal/store"
	"nvrserver/internal/volmgr"
)

type ChannelStatus struct {
	Ch        int    `json:"ch"`
	State     string `json:"state"` // recording | waiting | retrying | stopped
	Since     int64  `json:"since"`
	Restarts  int    `json:"restarts"`
	LastError string `json:"last_error"`
}

type worker struct {
	ch      int
	cancel  context.CancelFunc
	mu      sync.Mutex
	state   string
	since   int64
	restart int
	lastErr string
}

func (w *worker) set(state, errMsg string) {
	w.mu.Lock()
	if state != w.state {
		w.since = time.Now().Unix()
	}
	w.state = state
	if errMsg != "" {
		w.lastErr = errMsg
	}
	w.mu.Unlock()
}

func (w *worker) snapshot() ChannelStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	return ChannelStatus{Ch: w.ch, State: w.state, Since: w.since, Restarts: w.restart, LastError: w.lastErr}
}

// maxEventSpan 一段事件录像最长秒数，防止持续运动把同一片段无限延长。
const maxEventSpan = 300

type Manager struct {
	st  *store.Store
	cfg *config.Config
	hub interface {
		Publish(string, any)
	}
	idx *media.Indexer
	vol *volmgr.Manager

	volMu      sync.Mutex
	activeRoot map[int]string
	preDirPin  map[int]string

	mu      sync.Mutex
	workers map[int]*worker
	ctx     context.Context

	eventMu    sync.Mutex
	eventRun   map[int]bool // ch 是否正在因事件录像
	eventUntil map[int]int64
	eventStart map[int]int64
	lastEvent  map[int]int64
	preMu      sync.Mutex
	pre        map[int]*preBuf
}

// preBuf 是"布防预热缓冲"。移动侦测 / 报警联动模式下常开一路 -c copy 切片，
// 写进环形目录（只保留最近几十秒）。收到事件时直接把事前 N 秒的切片与事件时段
// 的切片拼成报警片段，实现真正的"预录"（不用等事件来了才开始拉流）。
type preBuf struct {
	ch      int
	dir     string
	segSec  int
	ringSec int
	preSec  int
	cancel  context.CancelFunc
	pctx    context.Context
	mu      sync.Mutex
	state   string
	lastErr string
	since   int64
}

func (p *preBuf) set(state, errMsg string) {
	p.mu.Lock()
	if state != p.state {
		p.since = time.Now().Unix()
	}
	p.state = state
	if errMsg != "" {
		p.lastErr = errMsg
	}
	p.mu.Unlock()
}

func (p *preBuf) snap() (string, int, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state, p.preSec, p.lastErr
}

func NewManager(st *store.Store, cfg *config.Config, idx *media.Indexer, hub interface{ Publish(string, any) }, vol *volmgr.Manager) *Manager {
	return &Manager{st: st, cfg: cfg, idx: idx, hub: hub, vol: vol, workers: make(map[int]*worker),
		eventRun: make(map[int]bool), eventUntil: make(map[int]int64), eventStart: make(map[int]int64), lastEvent: make(map[int]int64),
		pre: make(map[int]*preBuf), activeRoot: make(map[int]string), preDirPin: make(map[int]string)}
}

func (m *Manager) Start(ctx context.Context) {
	m.ctx = ctx
	for _, root := range m.roots() {
		reapStaleRecordFFmpeg(root)
	}
	// 报警快照只留 7 天：即使录像调度没开也要清，跟录像开关无关。
	m.cleanupSnapshots()
	if !m.cfg.Media.RecordEnabled {
		log.Printf("录像调度未启用（media.record_enabled=false），仅提供回放与设备管理")
		return
	}
	m.Sync()
	// 连续录像的分片是 ffmpeg 自己切的，不会再走事件入库那条路；
	// 以前只靠 6 小时一次的全盘扫描，导致刚录的文件在回放里几小时都看不到
	// （用户看到的就是"只有事件片段、没有录像"）。这里每分钟补一次最近分片索引。
	m.indexRecent()
	// 之后每小时再清一次，避免 snap 目录无限增长。
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				m.cleanupSnapshots()
			}
		}
	}()
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				m.StopAll()
				return
			case <-t.C:
				m.Sync()
				m.publish()
			}
		}
	}()
	go func() {
		t := time.NewTicker(60 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				m.indexRecent()
			}
		}
	}()
}

const snapshotKeepDays = 7

// cleanupSnapshots 删除超过保留期的报警快照；按文件修改时间判断，顺手清掉空日期目录。
func (m *Manager) cleanupSnapshots() {
	root := m.cfg.Storage.SnapshotRoot
	if root == "" {
		return
	}
	cutoff := time.Now().AddDate(0, 0, -snapshotKeepDays)
	removed := 0
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		if info.ModTime().Before(cutoff) && os.Remove(path) == nil {
			removed++
		}
		return nil
	})
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if left, err := os.ReadDir(dir); err == nil && len(left) == 0 {
			_ = os.Remove(dir)
		}
	}
	if removed > 0 {
		log.Printf("清理过期报警快照 %d 张（保留 %d 天）", removed, snapshotKeepDays)
	}
}

// indexRecent 把刚封口的连续录像分片补进索引：只检查每个启用通道最近 3 个文件，
// 正在写（没有 moov）的跳过，避免把没写完的文件塞进回放导致播放失败。
func (m *Manager) indexRecent() {
	devices, err := m.st.ListDevices()
	if err != nil {
		return
	}
	day := time.Now().Format("2006-01-02")
	for _, d := range devices {
		if !d.Enabled {
			continue
		}
		dir := filepath.Join(m.rootFor(int(d.ID)), day, fmt.Sprintf("CH%02d", d.ID))
		ents, err := os.ReadDir(dir)
		if err != nil || len(ents) == 0 {
			continue
		}
		names := make([]string, 0, len(ents))
		for _, e := range ents {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".mp4") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		if len(names) > 3 {
			names = names[len(names)-3:]
		}
		for _, name := range names {
			full := filepath.Join(dir, name)
			fi, err := os.Stat(full)
			if err != nil || time.Since(fi.ModTime()) < 30*time.Second {
				continue
			}
			if !media.MP4Complete(full) {
				continue
			}
			if seg, ok := m.idx.ParseSegmentPath(full); ok {
				_, _ = m.st.UpsertSegment(seg)
			}
		}
	}
}

// Sync 让工作协程与设备/录像计划保持一致。
func (m *Manager) Sync() {
	devices, err := m.st.ListDevices()
	if err != nil {
		log.Printf("读取设备失败: %v", err)
		return
	}
	want := map[int]bool{}
	channels := make([]int, 0, len(devices))
	for _, d := range devices {
		channels = append(channels, int(d.ID))
		if !d.Enabled {
			continue
		}
		rule, err := m.st.GetRule(int(d.ID))
		if err != nil || rule == nil || !rule.Enabled || rule.Mode == "off" {
			continue
		}
		want[int(d.ID)] = true
	}
	m.idx.EnsureTodayDirs(channels)

	m.mu.Lock()
	defer m.mu.Unlock()
	for ch := range want {
		if _, ok := m.workers[ch]; !ok {
			ctx, cancel := context.WithCancel(m.ctx)
			w := &worker{ch: ch, cancel: cancel, state: "waiting", since: time.Now().Unix()}
			m.workers[ch] = w
			go m.run(ctx, w)
		}
	}
	for ch, w := range m.workers {
		if !want[ch] {
			w.cancel()
			delete(m.workers, ch)
			m.stopPreBuf(ch)
			_ = m.st.SetDeviceStatus(int64(ch), "online")
		}
	}
}

func (m *Manager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for ch, w := range m.workers {
		w.cancel()
		delete(m.workers, ch)
		m.stopPreBuf(ch)
	}
}

func (m *Manager) Status() []ChannelStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ChannelStatus, 0, len(m.workers))
	for _, w := range m.workers {
		out = append(out, w.snapshot())
	}
	return out
}

func (m *Manager) publish() {
	if m.hub == nil {
		return
	}
	m.hub.Publish("channels", map[string]any{"type": "channels", "channels": m.Status()})
}

func (m *Manager) run(ctx context.Context, w *worker) {
	backoff := time.Second
	ffmpeg, err := exec.LookPath(m.cfg.Media.FFmpeg)
	if err != nil {
		w.set("stopped", "未找到 ffmpeg，可执行文件不在 PATH 中")
		return
	}

	for ctx.Err() == nil {
		dev, err := m.st.GetDevice(int64(w.ch))
		if err != nil {
			w.set("stopped", "通道配置不存在")
			return
		}
		rule, err := m.st.GetRule(w.ch)
		if err != nil || rule == nil || !rule.Enabled || rule.Mode == "off" {
			w.set("stopped", "")
			return
		}
		// 报警联动：平时不录，只开"预录环形缓冲"等报警。
		if rule.Mode == "alarm" {
			rtsp := store.BuildRTSP(dev)
			pre := rule.PreSec
			if pre < 0 {
				pre = 0
			}
			if pre > 30 {
				pre = 30
			}
			if rtsp != "" && pre > 0 {
				m.ensurePreBuf(ctx, w.ch, rtsp, pre)
				state, _, msg := m.preBufState(w.ch)
				if state == "running" {
					w.set("armed", fmt.Sprintf("已布防：预录缓冲运行中（事前 %d 秒），等待摄像头事件", pre))
				} else if state != "" {
					w.set("armed", "已布防：预录缓冲启动中，等待摄像头事件")
					_ = msg
				} else {
					w.set("armed", "已布防，等待摄像头事件")
				}
			} else {
				m.stopPreBuf(w.ch)
				w.set("armed", "已布防，等待摄像头事件（未启用预录）")
			}
			sleepCtx(ctx, 15*time.Second)
			continue
		}
		// 移动侦测：计划时段内连续录像，同时保留预录缓冲给事件片段用（事前 30 秒就靠它）。
		// 连续/定时模式没有事件片段，收掉缓冲别一直占一路流。
		if rule.Mode == "motion" {
			rtspPre := store.BuildRTSP(dev)
			pre := rule.PreSec
			if pre < 0 {
				pre = 0
			}
			if pre > 30 {
				pre = 30
			}
			if rtspPre != "" && pre > 0 {
				m.ensurePreBuf(ctx, w.ch, rtspPre, pre)
			} else {
				m.stopPreBuf(w.ch)
			}
		} else {
			m.stopPreBuf(w.ch)
		}
		if !activeNow(rule) {
			w.set("waiting", "不在录像计划时段内")
			_ = m.st.SetDeviceStatus(int64(w.ch), "online")
			sleepCtx(ctx, 30*time.Second)
			continue
		}
		rtsp := store.BuildRTSP(dev)
		if rtsp == "" {
			w.set("stopped", "未配置 RTSP 地址")
			return
		}

		root, pattern := m.idx.SegmentPattern(w.ch, m.needGB(w.ch))
		m.setRoot(w.ch, root)
		args := []string{
			"-hide_banner", "-loglevel", "warning", "-nostdin",
			"-rtsp_transport", "tcp",
			"-i", rtsp,
			"-map", "0:v:0", "-map", "0:a:0?",
			// 视频原样拷贝（不降分辨率），音频转 AAC：不少 IPC 的 G.711(pcm_mulaw) 无法直接封装进 mp4
			"-c:v", "copy", "-c:a", "aac", "-b:a", "64k",
			"-f", "segment", "-segment_time", strconv.Itoa(m.cfg.Storage.SegmentMinutes * 60),
			"-reset_timestamps", "1", "-strftime", "1", "-segment_format", "mp4",
			pattern,
		}
		runCtx, runCancel := context.WithCancel(ctx)
		cmd := exec.CommandContext(runCtx, ffmpeg, args...)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		start := time.Now()
		if err := cmd.Start(); err != nil {
			runCancel()
			w.set("retrying", err.Error())
			m.logCh(w.ch, "启动 ffmpeg 失败: "+err.Error(), "bad")
			backoff = nextBackoff(ctx, backoff)
			continue
		}
		go m.watchVolume(runCtx, w, root, runCancel)

		w.set("recording", "")
		_ = m.st.SetDeviceStatus(int64(w.ch), "rec")
		m.publish()

		waitErr := cmd.Wait()
		runCancel()
		elapsed := time.Since(start)
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 300 {
			msg = msg[len(msg)-300:]
		}

		if ctx.Err() != nil {
			return
		}
		w.mu.Lock()
		w.restart++
		w.mu.Unlock()

		if waitErr != nil {
			if elapsed < 5*time.Second {
				_ = m.st.SetDeviceStatus(int64(w.ch), "offline")
			}
			w.set("retrying", msg)
			m.logCh(w.ch, fmt.Sprintf("拉流中断（本次持续 %s），%s 后重连", elapsed.Round(time.Second), backoff), "bad")
			backoff = nextBackoff(ctx, backoff)
		} else {
			// 正常退出（例如跨零点或计划结束），立即重试
			backoff = time.Second
		}
		_ = m.st.SetDeviceStatus(int64(w.ch), "online")
		m.publish()
	}
}

func (m *Manager) logCh(ch int, msg, lvl string) {
	_ = m.st.AddLog("设备", m.st.ChannelOf(int64(ch)),
		fmt.Sprintf("CH%02d %s", ch, msg), "system", lvl)
}

func nextBackoff(ctx context.Context, cur time.Duration) time.Duration {
	next := cur * 2
	if next > 30*time.Second {
		next = 30 * time.Second
	}
	sleepCtx(ctx, cur)
	return next
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// activeNow 判断当前是否落在录像计划时段内。cont 模式全天录，其余按周计划。
func activeNow(r *store.RecordRule) bool {
	if r.Mode == "cont" {
		return true
	}
	return r.ActiveAt(time.Now())
}

// Event 由事件联动调用：收到一次移动侦测/报警事件后触发报警录像。
// 预录缓冲可用时，把"事前 pre_sec 秒 + 事后 event_sec 秒"拼成一个报警片段（真预录）；
// 缓冲没起来时回退为直接抓流录 event_sec 秒，保证事件不丢。
// 返回录像文件路径（异步生成，正常返回空串），由 WebSocket 推送到前端。
func (m *Manager) Event(ch int, evKind string) string {
	if !m.cfg.Media.RecordEnabled {
		return ""
	}
	rule, err := m.st.GetRule(ch)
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
		if grab != "" {
			defer os.RemoveAll(grab)
		}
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
	ffmpeg, err := exec.LookPath(m.cfg.Media.FFmpeg)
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
	if seg, okSeg := m.idx.ParseSegmentPath(dst); okSeg {
		_, _ = m.st.UpsertSegment(seg)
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
	ffmpeg, err := exec.LookPath(m.cfg.Media.FFmpeg)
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
	dev, err := m.st.GetDevice(int64(ch))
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
		"-i", rtsp,
		"-t", strconv.Itoa(dur),
		"-map", "0:v:0", "-map", "0:a:0?",
		"-c:v", "copy", "-c:a", "aac", "-b:a", "64k",
		"-movflags", "+faststart",
		dst,
	}
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		m.logCh(ch, "事件录像启动失败: "+err.Error(), "bad")
		return
	}
	m.logCh(ch, fmt.Sprintf("收到%s事件，开始录像 %d 秒（无预录）", evKind, dur), "warn")
	_ = cmd.Wait()
	if seg, ok := m.idx.ParseSegmentPath(dst); ok {
		_, _ = m.st.UpsertSegment(seg)
	}
	if m.hub != nil {
		m.hub.Publish("record", map[string]any{"type": "record", "ch": ch, "path": dst, "kind": "motion"})
	}
}

// ---- 预录环形缓冲 ----

func (m *Manager) preBufDir(ch int) string {
	m.volMu.Lock()
	p := m.preDirPin[ch]
	m.volMu.Unlock()
	if p != "" {
		return p
	}
	return m.idx.PreBufDir(ch)
}

func (m *Manager) pinPreDir(ch int, dir string) {
	m.volMu.Lock()
	m.preDirPin[ch] = dir
	m.volMu.Unlock()
}

func (m *Manager) roots() []string {
	if m.vol != nil {
		return m.vol.Roots()
	}
	return m.cfg.Storage.Roots()
}

func (m *Manager) setRoot(ch int, root string) {
	m.volMu.Lock()
	m.activeRoot[ch] = root
	m.volMu.Unlock()
}

func (m *Manager) rootFor(ch int) string {
	m.volMu.Lock()
	r := m.activeRoot[ch]
	m.volMu.Unlock()
	if r != "" {
		return r
	}
	if m.vol != nil {
		return m.vol.Pick()
	}
	return m.cfg.Storage.RecordRoot
}

func (m *Manager) minFree() float64 {
	if m.vol != nil {
		return m.vol.MinFreeGB()
	}
	v := m.cfg.Storage.MinFreeGB
	if v <= 0 {
		v = 5
	}
	return float64(v)
}

// needGB 估算"完整录满一个分片"需要多少空间：分片估算 × 1.6 余量，且不低于 min_free_gb。
// 只有剩余 ≥ needGB 的目录才会被选中开录，所以一旦开录至少能整片写完，不会写一半就断。
func (m *Manager) needGB(ch int) float64 {
	segMin := m.cfg.Storage.SegmentMinutes
	if segMin <= 0 {
		segMin = 10
	}
	kbps := 0
	if m.st != nil {
		if d, err := m.st.GetDevice(int64(ch)); err == nil && d != nil {
			kbps = d.Kbps
		}
	}
	if kbps <= 0 {
		kbps = 2048
	}
	seg := float64(kbps) * 1000 / 8 * float64(segMin*60) / (1 << 30)
	seg *= 1.6
	if seg < m.minFree() {
		seg = m.minFree()
	}
	return seg
}

// watchVolume 盯住当前写入卷：空间不够时不砍当前录像，而是等这一片写完、
// ffmpeg 自己切到下一片的那一刻再换盘。没有能整片录完的盘就继续录，
// 只在真的写不下去（剩几十 MB）时兜底停一下，由重连循环换盘。
func (m *Manager) watchVolume(ctx context.Context, w *worker, root string, cancel context.CancelFunc) {

	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			free := -1.0
			if m.vol != nil {
				free = m.vol.FreeGB(root)
			} else if total, used, err := media.DiskUsage(root); err == nil && total > 0 {
				free = float64(total-used) / (1 << 30)
			}
			if free < 0 {
				continue
			}
			if free >= m.minFree() {
				continue
			}
			need := m.needGB(w.ch)
			other := ""
			if m.vol != nil {
				other = m.vol.PickFor(need, root)
			}
			if other == "" {
				// 别的盘也装不下一整片，宁可继续写当前盘，也不为了换盘糟蹋画面
				continue
			}
			// 已经只剩一点点空间，来不及等下一片了，先停下来换盘
			if free < 0.25 {
				m.logCh(w.ch, fmt.Sprintf("%s 仅剩 %.2fGB，切到 %s", root, free, other), "warn")
				cancel()
				return
			}
			// 等分片边界：目录里出现新文件说明上一片已封口，此时切换最多损失新片的几秒
			if !m.waitSegmentBoundary(ctx, root, w.ch) {
				return
			}
			m.logCh(w.ch, fmt.Sprintf("%s 剩余 %.1fGB 不足一整片（需 %.1fGB），已切到 %s", root, free, need, other), "warn")
			cancel()
			return
		}
	}
}

// waitSegmentBoundary 等到目录里出现新的分片文件（说明上一片已经写完并封口）。
func (m *Manager) waitSegmentBoundary(ctx context.Context, root string, ch int) bool {
	segDir := func() string {
		return filepath.Join(root, time.Now().Format("2006-01-02"), fmt.Sprintf("CH%02d", ch))
	}
	base := newestSegmentName(segDir())
	if base == "" {
		return true
	}
	t := time.NewTicker(4 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			if n := newestSegmentName(segDir()); n != "" && n != base {
				return true
			}
		}
	}
}

// newestSegmentName 返回目录里最新写入的分片文件名。
func newestSegmentName(dir string) string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	name := ""
	var latest time.Time
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".mp4") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().After(latest) {
			name, latest = e.Name(), info.ModTime()
		}
	}
	return name
}

// ensurePreBuf 确保该通道的预录缓冲在跑；已经在跑就只更新预录秒数。
func (m *Manager) ensurePreBuf(ctx context.Context, ch int, rtsp string, pre int) {
	m.preMu.Lock()
	defer m.preMu.Unlock()
	if p, ok := m.pre[ch]; ok {
		if p.pctx.Err() == nil {
			p.mu.Lock()
			same := p.preSec == pre
			p.mu.Unlock()
			if same {
				return
			}
			// 预录秒数改了：环形缓冲长度按旧值算的，必须重建才能真的覆盖新窗口
			p.cancel()
		}
		delete(m.pre, ch)
		m.volMu.Lock()
		delete(m.preDirPin, ch)
		m.volMu.Unlock()
	}
	dir := m.idx.PreBufDir(ch)
	_ = os.MkdirAll(dir, 0o755)
	m.pinPreDir(ch, dir)
	cleanPreDir(dir, 0)
	pctx, cancel := context.WithCancel(ctx)
	p := &preBuf{ch: ch, dir: dir, segSec: 2, preSec: pre, cancel: cancel, pctx: pctx,
		state: "starting", since: time.Now().Unix()}
	m.pre[ch] = p
	go m.loopPreBuf(pctx, p, rtsp)
}

func (m *Manager) loopPreBuf(ctx context.Context, p *preBuf, rtsp string) {
	defer func() {
		p.set("stopped", "")
		m.preMu.Lock()
		if cur, ok := m.pre[p.ch]; ok && cur == p {
			delete(m.pre, p.ch)
		}
		m.preMu.Unlock()
	}()
	ffmpeg, err := exec.LookPath(m.cfg.Media.FFmpeg)
	if err != nil {
		p.set("failed", "未找到 ffmpeg")
		m.logCh(p.ch, "预录缓冲启动失败：未找到 ffmpeg", "bad")
		return
	}
	backoff := time.Second
	for ctx.Err() == nil {
		p.mu.Lock()
		pre, seg := p.preSec, p.segSec
		p.mu.Unlock()
		if seg <= 0 {
			seg = 2
		}
		// 环形长度 = 预录秒数 × 4 + 余量，用 -segment_wrap 循环覆盖旧切片，不用清理进程
		ring := pre*4 + 10
		if ring < 24 {
			ring = 24
		}
		wrap := ring / seg
		if wrap < 6 {
			wrap = 6
		}
		pattern := filepath.Join(p.dir, "seg_%05d.mp4")
		args := []string{
			"-hide_banner", "-loglevel", "warning", "-nostdin",
			"-rtsp_transport", "tcp",
			"-i", rtsp,
			"-map", "0:v:0", "-map", "0:a:0?",
			"-c:v", "copy", "-c:a", "aac", "-b:a", "64k",
			"-f", "segment",
			"-segment_time", strconv.Itoa(seg),
			"-segment_wrap", strconv.Itoa(wrap),
			"-reset_timestamps", "1",
			"-segment_format", "mp4",
			pattern,
		}
		cmd := exec.CommandContext(ctx, ffmpeg, args...)
		var sb strings.Builder
		cmd.Stderr = &sb
		if err := cmd.Start(); err != nil {
			p.set("failed", err.Error())
			m.logCh(p.ch, "预录缓冲启动失败: "+err.Error(), "bad")
			backoff = nextBackoff(ctx, backoff)
			continue
		}
		p.set("running", "")
		m.publish()
		begin := time.Now()
		_ = cmd.Wait()
		if ctx.Err() != nil {
			return
		}
		elapsed := time.Since(begin)
		msg := strings.TrimSpace(sb.String())
		if len(msg) > 240 {
			msg = msg[len(msg)-240:]
		}
		p.set("retrying", msg)
		if elapsed > 20*time.Second {
			backoff = time.Second
		}
		m.logCh(p.ch, fmt.Sprintf("预录缓冲中断（持续 %s），%s 后重连", elapsed.Round(time.Second), backoff), "warn")
		backoff = nextBackoff(ctx, backoff)
	}
}

func (m *Manager) stopPreBuf(ch int) {
	m.preMu.Lock()
	p, ok := m.pre[ch]
	if ok {
		if p.cancel != nil {
			p.cancel()
		}
		delete(m.pre, ch)
		m.volMu.Lock()
		delete(m.preDirPin, ch)
		m.volMu.Unlock()
	}
	m.preMu.Unlock()
	if ok {
		_ = os.RemoveAll(p.dir)
	}
}

// preBufState 返回 (状态 running/starting/retrying/failed, 预录秒数, 错误信息)。
func (m *Manager) preBufState(ch int) (string, int, string) {
	m.preMu.Lock()
	defer m.preMu.Unlock()
	if p, ok := m.pre[ch]; ok {
		return p.snap()
	}
	return "", 0, ""
}

// PreRecord 供接口层展示：该通道预录缓冲状态与秒数。
func (m *Manager) PreRecord(ch int) (string, int) {
	s, pre, _ := m.preBufState(ch)
	return s, pre
}

func cleanPreDir(dir string, keep time.Duration) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cut := time.Now().Add(-keep)
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		if keep > 0 {
			if info, err := e.Info(); err == nil && info.ModTime().After(cut) {
				continue
			}
		}
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
}

// collectPreFiles 取目录内修改时间落在 [from, until] 的切片，按时间升序。
// 只返回"已经写完"的切片：分段封装器一开新片就创建文件，moov 要等关片才写，
// 读到正在写的半截 mp4 会让 concat 提前结束。
func collectPreFiles(dir string, from, until time.Time) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	type chunk struct {
		p string
		t time.Time
	}
	var list []chunk
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".mp4") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		mt := info.ModTime()
		if mt.Before(from) || mt.After(until) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if !chunkReady(p, info.Size()) {
			continue
		}
		list = append(list, chunk{t: mt, p: p})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].t.Before(list[j].t) })
	out := make([]string, 0, len(list))
	for _, c := range list {
		out = append(out, c.p)
	}
	return out, nil
}

func (m *Manager) ctxOrBackground() context.Context {
	if m.ctx != nil {
		return m.ctx
	}
	return context.Background()
}

// LastEvent 返回通道最近一次事件的 Unix 秒。
func (m *Manager) LastEvent(ch int) int64 {
	m.eventMu.Lock()
	defer m.eventMu.Unlock()
	return m.lastEvent[ch]
}

// EventRecording 通道当前是否正因事件在录像。
func (m *Manager) EventRecording(ch int) bool {
	m.eventMu.Lock()
	defer m.eventMu.Unlock()
	return m.eventRun[ch]
}

// Snapshot 从 RTSP 抓一张 JPEG 到快照目录。
func (m *Manager) Snapshot(ch int, dev *store.Device) (string, error) {
	ffmpeg, err := exec.LookPath(m.cfg.Media.FFmpeg)
	if err != nil {
		return "", fmt.Errorf("未找到 ffmpeg")
	}
	dir := filepath.Join(m.cfg.Storage.SnapshotRoot, time.Now().Format("2006-01-02"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("CH%02d_%s.jpg", ch, time.Now().Format("150405"))
	dst := filepath.Join(dir, name)
	rtsp := store.BuildRTSP(dev)
	if rtsp == "" {
		return "", fmt.Errorf("未配置 RTSP 地址")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-rtsp_transport", "tcp", "-i", rtsp, "-frames:v", "1", "-q:v", "2", dst)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("抓图失败: %s", strings.TrimSpace(string(out)))
	}
	return dst, nil
}
