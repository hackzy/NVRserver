package api

import (
	"net/http"
)

func (s *Server) listLogs(w http.ResponseWriter, r *http.Request) {
	typ := r.URL.Query().Get("type")
	q := r.URL.Query().Get("q")
	logs, err := s.store.ListLogs(typ, q, 500)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w, map[string]any{"logs": logs, "total": len(logs)})
}

func (s *Server) clearLogs(w http.ResponseWriter, r *http.Request) {
	n, err := s.store.DB.Exec(`DELETE FROM logs`)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	affected, _ := n.RowsAffected()
	_ = s.store.AddLog("配置", "—", "日志中心已清空", s.current(r).User.Name, "warn")
	ok(w, map[string]any{"deleted": affected})
}
