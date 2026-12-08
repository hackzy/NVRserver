package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

type Segment struct {
	Path    string `json:"path"`
	Ch      int64  `json:"ch"`
	Day     string `json:"day"`
	StartTs int64  `json:"start_ts"`
	EndTs   int64  `json:"end_ts"`
	Kind    string `json:"type"`
	Size    int64  `json:"size"`
}

type ExportTask struct {
	ID         string `json:"id"`
	Ch         int64  `json:"ch"`
	ChName     string `json:"ch_name,omitempty"`
	StartTs    int64  `json:"start_ts"`
	EndTs      int64  `json:"end_ts"`
	Fmt        string `json:"fmt"`
	Size       int64  `json:"size"`
	Status     string `json:"status"` // queue | running | done | failed
	Progress   int    `json:"progress"`
	Path       string `json:"path"`
	Snap       bool   `json:"snap"`
	Err        string `json:"err,omitempty"`
	CreatedAt  int64  `json:"created_at"`
	FinishedAt int64  `json:"finished_at"`
	User       string `json:"user"`
}

// UpsertSegment 写入索引，已存在时跳过。返回是否新插入。
func (s *Store) UpsertSegment(seg *Segment) (bool, error) {
	if seg.Kind == "" {
		seg.Kind = "cont"
	}
	res, err := s.DB.Exec(`INSERT INTO segments(path,ch,day,start_ts,end_ts,kind,size)
		VALUES(?,?,?,?,?,?,?) ON CONFLICT(path) DO NOTHING`,
		seg.Path, seg.Ch, seg.Day, seg.StartTs, seg.EndTs, seg.Kind, seg.Size)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		// 文件可能仍在写入，刷新结束时间与大小
		_, _ = s.DB.Exec(`UPDATE segments SET end_ts=?, size=? WHERE path=? AND (end_ts<? OR size<>?)`,
			seg.EndTs, seg.Size, seg.Path, seg.EndTs, seg.Size)
	}
	return n > 0, nil
}

func (s *Store) ListSegments(ch int64, day string) ([]Segment, error) {
	rows, err := s.DB.Query(`SELECT path,ch,day,start_ts,end_ts,kind,size FROM segments
		WHERE ch=? AND day=? ORDER BY start_ts`, ch, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Segment, 0, 64)
	for rows.Next() {
		var g Segment
		if err := rows.Scan(&g.Path, &g.Ch, &g.Day, &g.StartTs, &g.EndTs, &g.Kind, &g.Size); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) SegmentsBetween(ch int64, from, to int64) ([]Segment, error) {
	rows, err := s.DB.Query(`SELECT path,ch,day,start_ts,end_ts,kind,size FROM segments
		WHERE ch=? AND end_ts>=? AND start_ts<=? ORDER BY start_ts`, ch, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Segment
	for rows.Next() {
		var g Segment
		if err := rows.Scan(&g.Path, &g.Ch, &g.Day, &g.StartTs, &g.EndTs, &g.Kind, &g.Size); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// RecentDays 返回索引里存在录像的最近日期（倒序）。
func (s *Store) RecentDays(limit int) ([]string, error) {
	rows, err := s.DB.Query(`SELECT DISTINCT day FROM segments ORDER BY day DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) DeleteSegment(path string) error {
	_, err := s.DB.Exec(`DELETE FROM segments WHERE path=?`, path)
	return err
}

// OldestSegments 取出最旧片段，用于容量覆盖。
func (s *Store) OldestSegments(limit int) ([]Segment, error) {
	rows, err := s.DB.Query(`SELECT path,ch,day,start_ts,end_ts,kind,size FROM segments ORDER BY start_ts LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Segment
	for rows.Next() {
		var g Segment
		if err := rows.Scan(&g.Path, &g.Ch, &g.Day, &g.StartTs, &g.EndTs, &g.Kind, &g.Size); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// SegmentStatsInRoot 统计某个录像目录内的片段数量与总大小。
func (s *Store) SegmentStatsInRoot(root string) (count int, bytes int64) {
	prefix := strings.TrimRight(filepath.ToSlash(root), "/") + "/%"
	_ = s.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(size),0) FROM segments WHERE path LIKE ?`, prefix).Scan(&count, &bytes)
	return
}

// OldestSegmentsInRoot 取某卷内最旧片段，用于"这卷写满就删最早"。
func (s *Store) OldestSegmentsInRoot(root string, limit int) ([]Segment, error) {
	prefix := strings.TrimRight(filepath.ToSlash(root), "/") + "/%"
	rows, err := s.DB.Query(`SELECT path,ch,day,start_ts,end_ts,kind,size FROM segments
		WHERE path LIKE ? ORDER BY start_ts LIMIT ?`, prefix, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Segment
	for rows.Next() {
		var g Segment
		if err := rows.Scan(&g.Path, &g.Ch, &g.Day, &g.StartTs, &g.EndTs, &g.Kind, &g.Size); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) SegmentTotals() (count int, bytes int64) {	_ = s.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(size),0) FROM segments`).Scan(&count, &bytes)
	return
}

func (s *Store) nextExportID() string {
	var max sql.NullInt64
	_ = s.DB.QueryRow(`SELECT MAX(CAST(SUBSTR(id,4) AS INTEGER)) FROM export_tasks`).Scan(&max)
	n := int64(2040)
	if max.Valid {
		n = max.Int64
	}
	return fmt.Sprintf("EX-%d", n+1)
}

func (s *Store) CreateExport(ch int64, start, end int64, format string, snap bool, user string) (*ExportTask, error) {
	t := &ExportTask{
		ID: s.nextExportID(), Ch: ch, StartTs: start, EndTs: end, Fmt: format,
		Status: "queue", Snap: snap, CreatedAt: time.Now().Unix(), User: user,
		ChName: s.ChannelOf(ch),
	}
	_, err := s.DB.Exec(`INSERT INTO export_tasks(id,ch,start_ts,end_ts,fmt,status,progress,snap,created_at,user)
		VALUES(?,?,?,?,?,?,0,?,?,?)`,
		t.ID, t.Ch, t.StartTs, t.EndTs, t.Fmt, t.Status, b2i(t.Snap), t.CreatedAt, t.User)
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (s *Store) ListExports(limit int) ([]ExportTask, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.DB.Query(`SELECT id,ch,start_ts,end_ts,fmt,size,status,progress,path,snap,err,created_at,finished_at,user
		FROM export_tasks ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ExportTask, 0, 16)
	for rows.Next() {
		var t ExportTask
		var snap int
		if err := rows.Scan(&t.ID, &t.Ch, &t.StartTs, &t.EndTs, &t.Fmt, &t.Size, &t.Status, &t.Progress,
			&t.Path, &snap, &t.Err, &t.CreatedAt, &t.FinishedAt, &t.User); err != nil {
			return nil, err
		}
		t.Snap = snap == 1
		t.ChName = s.ChannelOf(t.Ch)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) GetExport(id string) (*ExportTask, error) {
	var t ExportTask
	var snap int
	err := s.DB.QueryRow(`SELECT id,ch,start_ts,end_ts,fmt,size,status,progress,path,snap,err,created_at,finished_at,user
		FROM export_tasks WHERE id=?`, id).
		Scan(&t.ID, &t.Ch, &t.StartTs, &t.EndTs, &t.Fmt, &t.Size, &t.Status, &t.Progress,
			&t.Path, &snap, &t.Err, &t.CreatedAt, &t.FinishedAt, &t.User)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.Snap = snap == 1
	t.ChName = s.ChannelOf(t.Ch)
	return &t, nil
}

func (s *Store) UpdateExport(id, status string, progress int, path string, size int64, errMsg string) error {
	finished := int64(0)
	if status == "done" || status == "failed" {
		finished = time.Now().Unix()
	}
	_, err := s.DB.Exec(`UPDATE export_tasks SET status=?,progress=?,path=?,size=?,err=?,finished_at=? WHERE id=?`,
		status, progress, path, size, errMsg, finished, id)
	return err
}

func (s *Store) DeleteExport(id string) error {
	res, err := s.DB.Exec(`DELETE FROM export_tasks WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// NextQueuedExport 取出排队中的下一个导出任务。
func (s *Store) NextQueuedExport() (*ExportTask, error) {
	var id string
	err := s.DB.QueryRow(`SELECT id FROM export_tasks WHERE status='queue' ORDER BY created_at LIMIT 1`).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.GetExport(id)
}

// ResetRunningExports 服务重启时把中断的任务标记失败。
func (s *Store) ResetRunningExports() {
	_, _ = s.DB.Exec(`UPDATE export_tasks SET status='failed', err='服务重启中断' WHERE status='running'`)
}