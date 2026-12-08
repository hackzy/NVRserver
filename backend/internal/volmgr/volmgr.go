// Package volmgr 管理"录像目录 = 一块硬盘"的多卷存储：
// 按配置顺序写入、前一卷剩余空间不足时自动切到下一卷、按卷统计占用。
package volmgr

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/shirou/gopsutil/v4/disk"

	"nvrserver/internal/config"
	"nvrserver/internal/store"
)

// Info 是单个录像目录的实时状态。
type Info struct {
	Path     string  `json:"path"`
	TotalGB  float64 `json:"total_gb"`
	UsedGB   float64 `json:"used_gb"`
	FreeGB   float64 `json:"free_gb"`
	Percent  float64 `json:"percent"`
	Segments int     `json:"segments"`
	Size     int64   `json:"size"`
	Online   bool    `json:"online"`
	Err      string  `json:"err,omitempty"`
	Writable bool    `json:"writable"`
}

type Manager struct {
	cfg *config.Config
	st  *store.Store

	mu    sync.RWMutex
	roots []string
}

func New(cfg *config.Config, st *store.Store) *Manager {
	m := &Manager{cfg: cfg, st: st}
	m.roots = clean(cfg.Storage.Roots())
	if len(m.roots) == 0 {
		m.roots = clean([]string{cfg.Storage.RecordRoot})
	}
	// 回写配置，保证老配置（只有 record_root）也能迁移到多目录模型
	cfg.Storage.RecordRoots = append([]string(nil), m.roots...)
	if len(m.roots) > 0 {
		cfg.Storage.RecordRoot = m.roots[0]
	}
	return m
}

func clean(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, p := range in {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		key := strings.ToLower(filepath.Clean(p))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	return out
}

// Roots 返回当前录像目录（顺序即写入优先级）。
func (m *Manager) Roots() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]string(nil), m.roots...)
}

// Primary 是第一个（主）录像目录。
func (m *Manager) Primary() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.roots) == 0 {
		return m.cfg.Storage.RecordRoot
	}
	return m.roots[0]
}

func (m *Manager) MinFreeGB() float64 {
	v := m.cfg.Storage.MinFreeGB
	if v <= 0 {
		v = 5
	}
	if v > 200 {
		v = 200
	}
	return float64(v)
}

func volumeUsage(path string) (total, used uint64, err error) {
	u, err := disk.Usage(path)
	if err != nil {
		return 0, 0, err
	}
	return u.Total, u.Used, nil
}

func freeGB(root string) (float64, error) {
	total, used, err := volumeUsage(root)
	if err != nil {
		return 0, err
	}
	free := 0.0
	if total > used {
		free = float64(total-used) / (1 << 30)
	}
	return free, nil
}

// Pick 选择本次写入的目标目录：按配置顺序，第一个剩余空间达标的目录赢；
// 全都低于阈值时选剩余最多的一卷，至少不会写不进去。
func (m *Manager) Pick() string {
	roots := m.Roots()
	if len(roots) == 0 {
		return m.cfg.Storage.RecordRoot
	}
	minFree := m.MinFreeGB()
	best, bestFree := "", -1.0
	for _, r := range roots {
		f, err := freeGB(r)
		if err != nil {
			continue
		}
		if f >= minFree {
			return r
		}
		if f > bestFree {
			best, bestFree = r, f
		}
	}
	if best != "" {
		return best
	}
	return roots[0]
}

// SetRoots 保存并热更新录像目录：校验目录、建目录、试写，然后落到 config.yaml。
func (m *Manager) SetRoots(paths []string) ([]string, error) {
	list := clean(paths)
	if len(list) == 0 {
		return nil, fmt.Errorf("至少要保留一个录像目录")
	}
	if len(list) > 8 {
		return nil, fmt.Errorf("最多支持 8 个录像目录")
	}
	for _, p := range list {
		if err := os.MkdirAll(p, 0o755); err != nil {
			return nil, fmt.Errorf("目录不可用 %s: %w", p, err)
		}
		fi, err := os.Stat(p)
		if err != nil || fi.IsDir() == false {
			return nil, fmt.Errorf("不是有效目录: %s", p)
		}
		f, err := os.CreateTemp(p, ".nvr-write-*")
		if err != nil {
			return nil, fmt.Errorf("目录不可写 %s: %w", p, err)
		}
		name := f.Name()
		f.Close()
		_ = os.Remove(name)
	}
	m.mu.Lock()
	old := m.roots
	m.roots = list
	m.cfg.Storage.RecordRoots = append([]string(nil), list...)
	m.cfg.Storage.RecordRoot = list[0]
	m.mu.Unlock()
	if err := m.cfg.Save(); err != nil {
		m.mu.Lock()
		m.roots = old
		m.cfg.Storage.RecordRoots = append([]string(nil), old...)
		if len(old) > 0 {
			m.cfg.Storage.RecordRoot = old[0]
		}
		m.mu.Unlock()
		return nil, fmt.Errorf("保存配置失败: %w", err)
	}
	return list, nil
}

// Usage 返回各目录的容量与占用（目录不可达时 Online=false）。
func (m *Manager) Usage() []Info {
	roots := m.Roots()
	out := make([]Info, 0, len(roots))
	for _, r := range roots {
		info := Info{Path: r}
	if _, err := os.Stat(r); err != nil {
			info.Err = "目录不可访问"
		} else {
			info.Online = true
			info.Writable = probeWritable(r)
		}
		if total, used, err := volumeUsage(r); err == nil && total > 0 {
			info.TotalGB = round1(float64(total) / (1 << 30))
			info.UsedGB = round1(float64(used) / (1 << 30))
			info.FreeGB = round1(float64(total-used) / (1 << 30))
			info.Percent = math.Round(float64(used)/float64(total)*1000) / 10
		} else if err != nil {
			info.Online = false
			if info.Err == "" {
				info.Err = err.Error()
			}
		}
		if m.st != nil {
			info.Segments, info.Size = m.st.SegmentStatsInRoot(r)
		}
		out = append(out, info)
	}
	return out
}

// probeWritable 试写一个临时文件，判断目录是否可写。
func probeWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".nvr-wtest-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

// Contains 判断某个绝对路径是否落在任一录像目录内。
func (m *Manager) Contains(p string) bool {
	full, err := filepath.Abs(filepath.FromSlash(p))
	if err != nil {
		return false
	}
	for _, r := range m.Roots() {
		root, err := filepath.Abs(r)
		if err != nil {
			continue
		}
		if full == root || strings.HasPrefix(full, root+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
// FreeGB 返回某个录像目录的剩余空间（GB）；读不到返回 -1。
func (m *Manager) FreeGB(root string) float64 {
	f, err := freeGB(root)
	if err != nil {
		return -1
	}
	return f
}

// PickFor 按配置顺序选第一个"剩余空间 ≥ needGB"的目录，skip 里的目录不参与。
// 没有合格目录时返回空串，由调用方决定是继续用当前盘还是等下一轮。
func (m *Manager) PickFor(needGB float64, skip ...string) string {
	for _, r := range m.Roots() {
		skipIt := false
		for _, s := range skip {
			if s == r {
				skipIt = true
				break
			}
		}
		if skipIt {
			continue
		}
		if f := m.FreeGB(r); f >= needGB {
			return r
		}
	}
	return ""
}
