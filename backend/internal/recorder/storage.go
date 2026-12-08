// 录像目录选择、空间阈值与卷监控。
package recorder

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"nvrserver/internal/media"
)

func (m *Manager) preBufDir(ch int) string {
	m.volMu.Lock()
	p := m.preDirPin[ch]
	m.volMu.Unlock()
	if p != "" {
		return p
	}
	return m.indexer.PreBufDir(ch)
}

func (m *Manager) pinPreDir(ch int, dir string) {
	m.volMu.Lock()
	m.preDirPin[ch] = dir
	m.volMu.Unlock()
}

func (m *Manager) roots() []string {
	if m.volumes != nil {
		return m.volumes.Roots()
	}
	return m.config.Storage.Roots()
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
	if m.volumes != nil {
		return m.volumes.Pick()
	}
	return m.config.Storage.RecordRoot
}

func (m *Manager) minFree() float64 {
	if m.volumes != nil {
		return m.volumes.MinFreeGB()
	}
	v := m.config.Storage.MinFreeGB
	if v <= 0 {
		v = 5
	}
	return float64(v)
}

// needGB 估算"完整录满一个分片"需要多少空间：分片估算 × 1.6 余量，且不低于 min_free_gb。
// 只有剩余 ≥ needGB 的目录才会被选中开录，所以一旦开录至少能整片写完，不会写一半就断。
func (m *Manager) needGB(ch int) float64 {
	segMin := m.config.Storage.SegmentMinutes
	if segMin <= 0 {
		segMin = 10
	}
	kbps := 0
	if m.store != nil {
		if d, err := m.store.GetDevice(int64(ch)); err == nil && d != nil {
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
			if m.volumes != nil {
				free = m.volumes.FreeGB(root)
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
			if m.volumes != nil {
				other = m.volumes.PickFor(need, root)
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
