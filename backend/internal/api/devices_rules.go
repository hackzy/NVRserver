// 录像规则：查询与保存每路通道的录像计划。
package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"nvrserver/internal/store"
)

func (s *Server) listRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.store.ListRules()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w, rules)
}

type ruleReq struct {
	Mode     string            `json:"mode"`
	StartMin int               `json:"start_min"`
	EndMin   int               `json:"end_min"`
	PreSec   int               `json:"pre_sec"`
	PostSec  int               `json:"post_sec"`
	Stream   string            `json:"stream"`
	Enabled  *bool             `json:"enabled"`
	Ranges   []store.TimeRange `json:"ranges"`
	Events   *bool             `json:"events"`
	EventSec int               `json:"event_sec"`
}

func (s *Server) getRule(w http.ResponseWriter, r *http.Request) {
	ch, _ := strconv.Atoi(chi.URLParam(r, "ch"))
	if _, err := s.store.GetDevice(int64(ch)); err != nil {
		fail(w, http.StatusNotFound, "通道不存在")
		return
	}
	rule, err := s.store.GetRule(ch)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w, rule)
}

// putRules 批量下发计划：body 为 [{ch, mode, ranges, ...}, ...]
func (s *Server) putRules(w http.ResponseWriter, r *http.Request) {
	var reqs []struct {
		Ch int `json:"ch"`
		ruleReq
	}
	if err := decodeJSON(r, &reqs); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	updated := 0
	for _, item := range reqs {
		if err := s.applyRule(item.Ch, item.ruleReq); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		updated++
	}
	if s.Events != nil {
		s.Events.Sync()
	}
	s.recorder.Sync()
	_ = s.store.AddLog("录像", "—", fmt.Sprintf("批量更新录像计划 %d 路", updated), s.current(r).User.Name, "ok")
	ok(w, map[string]any{"updated": updated})
}

func (s *Server) putRule(w http.ResponseWriter, r *http.Request) {
	ch, _ := strconv.Atoi(chi.URLParam(r, "ch"))
	if _, err := s.store.GetDevice(int64(ch)); err != nil {
		fail(w, http.StatusNotFound, "通道不存在")
		return
	}
	var req ruleReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.applyRule(ch, req); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	rule, _ := s.store.GetRule(ch)
	if s.Events != nil {
		s.Events.Sync()
	}
	s.recorder.Sync()
	_ = s.store.AddLog("录像", s.store.ChannelOf(int64(ch)),
		fmt.Sprintf("CH%02d 录像计划更新：%s，%s", ch, modeLabel(rule.Mode), planLabel(rule)),
		s.current(r).User.Name, "ok")
	ok(w, rule)
}

func (s *Server) applyRule(ch int, req ruleReq) error {
	rule := &store.RecordRule{
		Ch: ch, Mode: req.Mode, StartMin: req.StartMin, EndMin: req.EndMin,
		PreSec: req.PreSec, PostSec: req.PostSec, Stream: req.Stream, Enabled: true,
		Ranges: req.Ranges, EventSec: req.EventSec,
	}
	if rule.Mode == "" {
		rule.Mode = "schedule"
	}
	switch rule.Mode {
	case "cont", "schedule", "motion", "alarm", "off":
	default:
		return fmt.Errorf("录像模式只能是 cont / schedule / motion / alarm / off")
	}
	if rule.StartMin < 0 || rule.StartMin > 1439 || rule.EndMin < 0 || rule.EndMin > 1439 {
		return fmt.Errorf("时间范围应为 0–1439 分钟")
	}
	if rule.EventSec <= 0 {
		rule.EventSec = 30
	}
	if rule.EventSec > 300 {
		rule.EventSec = 300
	}
	// 预录秒数允许 0（=不预录），上限 30（事件片段要带出事前 30 秒）
	if rule.PreSec < 0 {
		rule.PreSec = 0
	}
	if rule.PreSec > 30 {
		rule.PreSec = 30
	}
	if rule.PostSec <= 0 {
		rule.PostSec = 10
	}
	for _, rg := range rule.Ranges {
		if rg.Start < 0 || rg.Start > 1439 || rg.End < 0 || rg.End > 1439 {
			return fmt.Errorf("计划时段应为 0–1439 分钟")
		}
		for _, d := range rg.Days {
			if d < 0 || d > 6 {
				return fmt.Errorf("星期取值应为 0–6")
			}
		}
	}
	if req.Enabled != nil {
		rule.Enabled = *req.Enabled
	}
	if req.Events != nil {
		rule.Events = *req.Events
	} else if rule.Mode == "off" {
		rule.Events = false
	}
	return s.store.UpsertRule(rule)
}

func modeLabel(m string) string {
	switch m {
	case "cont":
		return "全天连续录像"
	case "schedule":
		return "定时录像"
	case "motion":
		return "移动侦测录像"
	case "alarm":
		return "报警联动录像"
	case "off":
		return "关闭"
	}
	return m
}

func planLabel(r *store.RecordRule) string {
	if r.Mode == "cont" {
		return "7×24 小时"
	}
	if r.Mode == "off" {
		return "不录像"
	}
	ranges := r.ParseRanges()
	if len(ranges) == 0 {
		return "未设置时段"
	}
	week := []string{"日", "一", "二", "三", "四", "五", "六"}
	parts := make([]string, 0, len(ranges))
	for _, rg := range ranges {
		days := ""
		if len(rg.Days) == 7 {
			days = "每天"
		} else {
			for _, d := range rg.Days {
				days += week[d]
			}
		}
		parts = append(parts, fmt.Sprintf("%s %02d:%02d-%02d:%02d", days, rg.Start/60, rg.Start%60, rg.End/60, rg.End%60))
	}
	return strings.Join(parts, "，")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
