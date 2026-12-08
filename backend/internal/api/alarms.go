package api

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"nvrserver/internal/store"
)

func (s *Server) listAlarms(w http.ResponseWriter, r *http.Request) {
	unacked := r.URL.Query().Get("unacked") == "1"
	alarms, err := s.store.ListAlarms(200, unacked)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w, map[string]any{"alarms": alarms, "unacked": s.store.UnackedCount()})
}

func (s *Server) ackAlarm(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.store.AckAlarm(id); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.Publish("alarms", map[string]any{"type": "ack", "id": id})
	_ = s.store.AddLog("报警", "—", "报警 "+id+" 已确认", s.current(r).User.Name, "ok")
	ok(w, nil)
}

func (s *Server) ackAllAlarms(w http.ResponseWriter, r *http.Request) {
	n, err := s.store.AckAllAlarms()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.Publish("alarms", map[string]any{"type": "ack_all"})
	_ = s.store.AddLog("报警", "—", fmt.Sprintf("批量确认报警 %d 条", n), s.current(r).User.Name, "ok")
	ok(w, map[string]any{"acked": n})
}

type alarmReq struct {
	Type     string `json:"type"`
	Ch       string `json:"ch"`
	Conf     int    `json:"conf"`
	Snapshot string `json:"snapshot"`
	Meta     string `json:"meta"`
}

// createAlarm 供移动侦测/越界等外部事件源调用，同时推送到 WebSocket 弹窗。
func (s *Server) createAlarm(w http.ResponseWriter, r *http.Request) {
	var req alarmReq
	if err := decodeJSON(r, &req); err != nil || req.Type == "" || req.Ch == "" {
		fail(w, http.StatusBadRequest, "type 与 ch 必填")
		return
	}
	a, err := s.store.CreateAlarm(req.Type, req.Ch, req.Conf, req.Snapshot, req.Meta)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AddLog("报警", req.Ch,
		fmt.Sprintf("%s触发（置信度 %d%%），快照 %s", req.Type, req.Conf, req.Snapshot), "system", "warn")
	s.hub.Publish("alarms", map[string]any{"type": "new", "alarm": a})
	ok(w, a)
}

var _ = store.Alarm{}
