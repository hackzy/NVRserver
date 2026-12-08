package api

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
)

// eventsStatus 返回每路通道的 ONVIF 事件订阅状态与设备支持的主题。
func (s *Server) eventsStatus(w http.ResponseWriter, r *http.Request) {
	if s.Events == nil {
		ok(w, map[string]any{"enabled": false, "channels": []any{}})
		return
	}
	ok(w, map[string]any{"enabled": true, "channels": s.Events.Status()})
}

// eventsTest 手动触发一次移动侦测事件，走与真实事件完全相同的报警 + 录像链路。
func (s *Server) eventsTest(w http.ResponseWriter, r *http.Request) {
	if s.Events == nil {
		fail(w, http.StatusServiceUnavailable, "事件中心未启用")
		return
	}
	ch, _ := strconv.ParseInt(chi.URLParam(r, "ch"), 10, 64)
	res, err := s.Events.Test(ch)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.AddLog("报警", s.store.ChannelOf(ch), "手动测试事件触发", s.current(r).User.Name, "warn")
	ok(w, res)
}
