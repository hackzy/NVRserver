// Package recorder 通过 ffmpeg 以 -c copy 方式把 RTSP 拉流切成 10 分钟片段。
// 每路通道一个受监管协程，断线按 1s→30s 指数退避重连。
package recorder

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"nvrserver/internal/config"
	"nvrserver/internal/media"
	"nvrserver/internal/store"
	"nvrserver/internal/volmgr"
)

// Manager 统一管理所有通道的录像进程、预录缓冲、事件拼接和磁盘卷切换。
// 每路通道由独立 worker 监管，Manager 只负责生命周期与共享状态。
type Manager struct {
	store   *store.Store
	config  *config.Config
	hub     interface{ Publish(string, any) } // 向网页推送状态和报警
	indexer *media.Indexer
	volumes *volmgr.Manager

	volMu      sync.Mutex
	activeRoot map[int]string // 通道当前实际写入的录像根目录
	preDirPin  map[int]string // 该通道预录目录所在的卷，避免切换时丢失缓冲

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
	return &Manager{store: st, config: cfg, indexer: idx, hub: hub, volumes: vol, workers: make(map[int]*worker),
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
	if !m.config.Media.RecordEnabled {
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
	root := m.config.Storage.SnapshotRoot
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
	devices, err := m.store.ListDevices()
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
			if seg, ok := m.indexer.ParseSegmentPath(full); ok {
				_, _ = m.store.UpsertSegment(seg)
			}
		}
	}
}

// Sync 让工作协程与设备/录像计划保持一致。
func (m *Manager) Sync() {
	devices, err := m.store.ListDevices()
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
		rule, err := m.store.GetRule(int(d.ID))
		if err != nil || rule == nil || !rule.Enabled || rule.Mode == "off" {
			continue
		}
		want[int(d.ID)] = true
	}
	m.indexer.EnsureTodayDirs(channels)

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
			_ = m.store.SetDeviceStatus(int64(ch), "online")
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
