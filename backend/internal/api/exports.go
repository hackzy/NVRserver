package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
)

type exportReq struct {
	Ch      int64  `json:"ch"`
	StartTs int64  `json:"start_ts"`
	EndTs   int64  `json:"end_ts"`
	Fmt     string `json:"fmt"`
	Snap    bool   `json:"snap"`
}

func (s *Server) listExports(w http.ResponseWriter, r *http.Request) {
	tasks, err := s.store.ListExports(200)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, map[string]any{
			"task":       t,
			"size_text":  fmtSize(t.Size),
			"range_text": fmt.Sprintf("%s → %s", fmtShort(t.StartTs), fmtShort(t.EndTs)),
			"snapshot":   "/media/snap/export/" + t.ID + ".jpg",
		})
	}
	ok(w, out)
}

func (s *Server) createExport(w http.ResponseWriter, r *http.Request) {
	var req exportReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if req.Ch <= 0 || req.StartTs <= 0 || req.EndTs <= 0 || req.EndTs <= req.StartTs {
		fail(w, http.StatusBadRequest, "请选择通道与有效的起止时间")
		return
	}
	if req.Fmt == "" {
		req.Fmt = "mp4"
	}
	task, err := s.store.CreateExport(req.Ch, req.StartTs, req.EndTs, req.Fmt, req.Snap, s.current(r).User.Name)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AddLog("导出", task.ChName,
		fmt.Sprintf("创建导出任务 %s（%s → %s，%s）", task.ID,
			fmtShort(task.StartTs), fmtShort(task.EndTs), task.Fmt), s.current(r).User.Name, "ok")
	s.hub.Publish("tasks", map[string]any{"type": "export", "task": task})
	ok(w, task)
}

func (s *Server) deleteExport(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	task, err := s.store.GetExport(id)
	if err != nil {
		fail(w, http.StatusNotFound, "任务不存在")
		return
	}
	if task.Path != "" {
		root, err1 := filepath.Abs(s.config.Storage.ExportRoot)
		full, err2 := filepath.Abs(task.Path)
		if err1 == nil && err2 == nil && strings.HasPrefix(full, root+string(os.PathSeparator)) {
			_ = os.Remove(full)
		}
	}
	if err := s.store.DeleteExport(id); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AddLog("导出", task.ChName, "删除导出任务 "+id, s.current(r).User.Name, "warn")
	ok(w, nil)
}

func (s *Server) downloadExport(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	task, err := s.store.GetExport(id)
	if err != nil {
		fail(w, http.StatusNotFound, "任务不存在")
		return
	}
	if task.Status != "done" || task.Path == "" {
		fail(w, http.StatusConflict, "任务尚未完成")
		return
	}
	if _, err := os.Stat(task.Path); err != nil {
		fail(w, http.StatusNotFound, "导出文件已被清理")
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.mp4"`, id))
	http.ServeFile(w, r, task.Path)
}

func fmtShort(ts int64) string {
	if ts == 0 {
		return "—"
	}
	return timeStr(ts)
}
