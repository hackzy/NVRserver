// Package media 负责录像文件索引、容量治理与导出任务。
package media

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"nvrserver/internal/config"
	"nvrserver/internal/store"
	"nvrserver/internal/volmgr"
)

var segPathRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})/(CH\d{2})(?:_EV)?/(\d{6})\.(mp4|m4s|mkv|ts)$`)

// Indexer 把磁盘上的录像文件登记进 SQLite 索引，索引可从文件重建。
type Indexer struct {
	st  *store.Store
	cfg *config.Config
	vol *volmgr.Manager
}

func NewIndexer(st *store.Store, cfg *config.Config, vol *volmgr.Manager) *Indexer {
	return &Indexer{st: st, cfg: cfg, vol: vol}
}

// Roots 返回当前所有录像目录（= 多块硬盘）。
func (ix *Indexer) Roots() []string {
	if ix.vol != nil {
		return ix.vol.Roots()
	}
	return ix.cfg.Storage.Roots()
}

// ParseSegmentPath 解析 <root>/YYYY-MM-DD/CHxx/HHMMSS.mp4，自动匹配任一录像目录。
func (ix *Indexer) ParseSegmentPath(full string) (*store.Segment, bool) {
	abs, err := filepath.Abs(full)
	if err != nil {
		return nil, false
	}
	for _, root := range ix.Roots() {
		if seg, ok := ix.parseUnder(root, abs); ok {
			return seg, true
		}
	}
	return nil, false
}

func (ix *Indexer) parseUnder(root, full string) (*store.Segment, bool) {
	rel, err := filepath.Rel(root, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		return nil, false
	}
	rel = filepath.ToSlash(rel)
	m := segPathRe.FindStringSubmatch(rel)
	if m == nil {
		return nil, false
	}
	day, chStr, hms := m[1], m[2], m[3]
	ch, err := strconv.ParseInt(strings.TrimPrefix(chStr, "CH"), 10, 64)
	if err != nil {
		return nil, false
	}
	hh, _ := strconv.Atoi(hms[0:2])
	mm, _ := strconv.Atoi(hms[2:4])
	ss, _ := strconv.Atoi(hms[4:6])
	d, err := time.ParseInLocation("2006-01-02", day, time.Local)
	if err != nil {
		return nil, false
	}
	start := d.Add(time.Duration(hh)*time.Hour + time.Duration(mm)*time.Minute + time.Duration(ss)*time.Second)

	fi, err := os.Stat(full)
	if err != nil {
		return nil, false
	}
	end := fi.ModTime()
	if end.Before(start.Add(time.Second)) {
		end = start.Add(time.Duration(ix.cfg.Storage.SegmentMinutes) * time.Minute)
	}
	kind := "cont"
	if strings.Contains(rel, "_EV") {
		kind = "motion"
	}
	return &store.Segment{
		Path:    filepath.ToSlash(full),
		Ch:      ch,
		Day:     day,
		StartTs: start.Unix(),
		EndTs:   end.Unix(),
		Kind:    kind,
		Size:    fi.Size(),
	}, true
}

// ScanAll 全量扫描所有录像目录，返回新增条数。
func (ix *Indexer) ScanAll() (int, error) {
	added := 0
	var lastErr error
	for _, root := range ix.Roots() {
		if _, err := os.Stat(root); err != nil {
			continue
		}
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			seg, ok := ix.parseUnder(root, path)
			if !ok {
				return nil
			}
			// 跳过正在写入的最新文件（刚改动 5 秒内）
			if time.Since(time.Unix(seg.EndTs, 0)) < 5*time.Second {
				return nil
			}
			isNew, err := ix.st.UpsertSegment(seg)
			if err != nil {
				return nil
			}
			if isNew {
				added++
			}
			return nil
		})
		if err != nil {
			lastErr = err
		}
	}
	return added, lastErr
}

// Run 启动时全量扫描，之后每分钟增量扫描。
func (ix *Indexer) Run(ctx context.Context) {
	if n, err := ix.ScanAll(); err != nil {
		log.Printf("录像索引扫描失败: %v", err)
	} else if n > 0 {
		log.Printf("录像索引已重建，新增 %d 个片段", n)
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := ix.ScanAll(); err != nil {
				log.Printf("录像索引增量扫描失败: %v", err)
			}
			ix.enforceRetention()
		}
	}
}

// enforceRetention 先按天数清，再按"每块盘"的占用阈值清该盘最早录像。
func (ix *Indexer) enforceRetention() {
	st := ix.cfg.Storage
	roots := ix.Roots()
	if st.KeepDays > 0 {
		cutoff := time.Now().AddDate(0, 0, -st.KeepDays).Unix()
		rows, err := ix.st.OldestSegments(2000)
		if err == nil {
			for _, seg := range rows {
				if seg.EndTs >= cutoff {
					break
				}
				ix.removeSegment(seg)
			}
		}
	}
	if !st.OverwriteEnabled {
		return
	}
	limit := st.OverwritePercent
	if limit <= 0 || limit > 98 {
		limit = 90
	}
	for _, root := range roots {
		total, used, err := DiskUsage(root)
		if err != nil || total == 0 {
			continue
		}
		percent := float64(used) / float64(total) * 100
		if percent < float64(limit) {
			continue
		}
		log.Printf("%s 占用 %.1f%% 超过阈值 %d%%，开始按最旧优先清理该盘", root, percent, limit)
		for percent >= float64(limit-5) {
			rows, err := ix.st.OldestSegmentsInRoot(root, 64)
			if err != nil || len(rows) == 0 {
				break
			}
			for _, seg := range rows {
				ix.removeSegment(seg)
			}
			total, used, err = DiskUsage(root)
			if err != nil || total == 0 {
				break
			}
			percent = float64(used) / float64(total) * 100
		}
	}
}

func (ix *Indexer) removeSegment(seg store.Segment) {
	// 只删录像目录内的文件，绝不越界
	full, err := filepath.Abs(filepath.FromSlash(seg.Path))
	if err != nil || !ix.containsRoot(full) {
		return
	}
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		log.Printf("删除过期录像失败 %s: %v", full, err)
		return
	}
	_ = ix.st.DeleteSegment(seg.Path)
}

func (ix *Indexer) containsRoot(full string) bool {
	for _, root := range ix.Roots() {
		abs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		if full == abs || strings.HasPrefix(full, abs+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

// SegmentPattern 返回当前写入卷与 ffmpeg 切片模板：<root>/%Y-%m-%d/CHxx/%H%M%S.mp4。
func (ix *Indexer) SegmentPattern(ch int, needGB float64) (string, string) {
	root := ix.pickFor(needGB)
	nowT := time.Now()
	ix.ensureDay(root, ch, nowT)
	ix.ensureDay(root, ch, nowT.AddDate(0, 0, 1))
	pattern := filepath.Join(root, "%Y-%m-%d", fmt.Sprintf("CH%02d", ch), "%H%M%S.mp4")
	return root, pattern
}

// EventDir 返回事件片段目录：<root>/YYYY-MM-DD/CHxx_EV。
func (ix *Indexer) EventDir(ch int, t time.Time) string {
	dir := filepath.Join(ix.pick(), t.Format("2006-01-02"), fmt.Sprintf("CH%02d_EV", ch))
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// PreBufDir 返回预录环形缓冲目录。
func (ix *Indexer) PreBufDir(ch int) string {
	dir := filepath.Join(ix.pick(), "_prebuf", fmt.Sprintf("CH%02d", ch))
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// pickFor 选一块能整片录完的盘；都不够时退回普通的 pick（剩余最多的那块）。
func (ix *Indexer) pickFor(needGB float64) string {
	if ix.vol != nil {
		if r := ix.vol.PickFor(needGB); r != "" {
			return r
		}
		return ix.vol.Pick()
	}
	return ix.pick()
}

func (ix *Indexer) pick() string {
	if ix.vol != nil {
		return ix.vol.Pick()
	}
	roots := ix.Roots()
	if len(roots) > 0 {
		return roots[0]
	}
	return ix.cfg.Storage.RecordRoot
}

func (ix *Indexer) ensureDay(root string, ch int, t time.Time) {
	_ = os.MkdirAll(filepath.Join(root, t.Format("2006-01-02"), fmt.Sprintf("CH%02d", ch)), 0o755)
}

// EnsureTodayDirs 给所有录像目录预建今天和明天的通道目录，切换卷时不会因目录缺失中断。
func (ix *Indexer) EnsureTodayDirs(channels []int) {
	nowT := time.Now()
	for _, root := range ix.Roots() {
		for _, ch := range channels {
			for d := 0; d < 2; d++ {
				ix.ensureDay(root, ch, nowT.AddDate(0, 0, d))
			}
		}
	}
}

// ListSegmentFiles 返回片段路径列表（过滤不存在的文件）。
func ListSegmentFiles(segments []store.Segment) []string {
	out := make([]string, 0, len(segments))
	for _, s := range segments {
		p := filepath.FromSlash(s.Path)
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// WriteConcatList 生成 ffmpeg concat 清单。
func WriteConcatList(files []string) (string, error) {
	f, err := os.CreateTemp("", "nvr-concat-*.txt")
	if err != nil {
		return "", err
	}
	w := bufio.NewWriter(f)
	for _, p := range files {
		escaped := strings.ReplaceAll(filepath.ToSlash(p), "'", `'\''`)
		fmt.Fprintf(w, "file '%s'\n", escaped)
	}
	w.Flush()
	f.Close()
	return f.Name(), nil
}
