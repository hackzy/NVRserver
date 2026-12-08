// Package events 负责订阅摄像头 ONVIF 事件（移动侦测、报警输入等），
// 把事件落库成"报警中心"的记录，并按录像计划触发报警录像。
package events

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"nvrserver/internal/onvif"
	"nvrserver/internal/store"
)

// Recorder 是事件联动需要的录像能力。
type Recorder interface {
	Event(ch int, evKind string) string
	Snapshot(ch int, dev *store.Device) (string, error)
	LastEvent(ch int) int64
}

// Hub 用于向页面推送事件。
type Hub interface {
	Publish(string, any)
}

// ChannelStatus 是某通道的事件订阅状态。
type ChannelStatus struct {
	Ch        int64    `json:"ch"`
	Name      string   `json:"name"`
	IP        string   `json:"ip"`
	Enabled   bool     `json:"enabled"`
	State     string   `json:"state"` // subscribed | connecting | unsupported | error | disabled
	Message   string   `json:"message"`
	Topics    []string `json:"topics,omitempty"`
	LastTs    int64    `json:"last_ts"`
	LastTopic string   `json:"last_topic"`
	LastKind  string   `json:"-"`
	Events    int      `json:"events"`
}

type chanRun struct {
	cancel context.CancelFunc
	status ChannelStatus
	mu     sync.Mutex
}

// Manager 管理每路通道的事件订阅协程。
type Manager struct {
	st       *store.Store
	rec      Recorder
	hub      Hub
	snapRoot string

	mu   sync.Mutex
	runs map[int64]*chanRun
	ctx  context.Context
}

func NewManager(st *store.Store, rec Recorder, hub Hub, snapRoot string) *Manager {
	return &Manager{st: st, rec: rec, hub: hub, snapRoot: snapRoot, runs: make(map[int64]*chanRun)}
}

// Start 启动并随设备/规则变化同步订阅。
func (m *Manager) Start(ctx context.Context) {
	m.ctx = ctx
	m.Sync()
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
			}
		}
	}()
}

func (m *Manager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, r := range m.runs {
		r.cancel()
		delete(m.runs, id)
	}
}

// Sync 让订阅协程与"规则里勾选了事件报警"的通道保持一致。
func (m *Manager) Sync() {
	if m.ctx == nil {
		return
	}
	devices, err := m.st.ListDevices()
	if err != nil {
		log.Printf("事件中心读取设备失败: %v", err)
		return
	}
	want := map[int64]*store.Device{}
	for i := range devices {
		d := &devices[i]
		if !d.Enabled {
			continue
		}
		rule, err := m.st.GetRule(int(d.ID))
		if err != nil || rule == nil || !rule.Events || rule.Mode == "off" || !rule.Enabled {
			continue
		}
		want[d.ID] = d
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	for id, d := range want {
		if _, ok := m.runs[id]; ok {
			continue
		}
		ctx, cancel := context.WithCancel(m.ctx)
		r := &chanRun{cancel: cancel, status: ChannelStatus{
			Ch: id, Name: d.Name, IP: d.IP, Enabled: true, State: "connecting", Message: "正在连接事件服务",
		}}
		m.runs[id] = r
		go m.loop(ctx, r, *d)
	}
	for id, r := range m.runs {
		if _, ok := want[id]; !ok {
			r.cancel()
			delete(m.runs, id)
		}
	}
}

func (m *Manager) loop(ctx context.Context, r *chanRun, d store.Device) {
	xaddr := fmt.Sprintf("http://%s/onvif/device_service", d.IP)
	// 先探一遍设备支持的主题，界面能直接看到"支持/不支持哪些事件"
	probeCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	topics, terr := onvif.EventTopics(probeCtx, xaddr, d.IP, d.Username, d.Password, 8*time.Second)
	cancel()
	if terr != nil {
		r.set(func(s *ChannelStatus) {
			s.State = "unsupported"
			s.Message = "设备不支持 ONVIF 事件: " + terr.Error()
		})
		m.log(d, "摄像头不支持 ONVIF 事件订阅: "+terr.Error(), "warn")
		<-ctx.Done()
		return
	}
	r.set(func(s *ChannelStatus) {
		s.Topics = topics
		s.Message = fmt.Sprintf("设备支持 %d 类事件主题", len(topics))
	})
	log.Printf("事件订阅：%s 支持 %d 个事件主题", d.Name, len(topics))

	err := onvif.SubscribeEvents(ctx, xaddr, d.IP, d.Username, d.Password, func(e onvif.Event) {
		m.handle(r, d, e)
	}, func() {
		r.set(func(s *ChannelStatus) {
			s.State = "subscribed"
			s.Message = "订阅已建立，等待事件上报"
		})
	})
	if err != nil && ctx.Err() == nil {
		r.set(func(s *ChannelStatus) {
			s.State = "error"
			s.Message = err.Error()
		})
		m.log(d, "事件订阅中断: "+err.Error(), "warn")
	}
}

// handle 处理一条事件：过滤"事件结束"，落库报警并触发录像。

// normTopic 归一化 ONVIF 主题：DM36X 会在同一路移动侦测上交替上报
// ".../Motion"、".../Motion//." 等写法，按原文去重会漏掉一半。
func normTopic(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	t = strings.TrimSuffix(t, "//.")
	t = strings.TrimRight(t, "/.")
	return t
}

func (m *Manager) handle(r *chanRun, d store.Device, e onvif.Event) {
	if e.Kind == "other" || !e.Active {
		r.set(func(s *ChannelStatus) {
			s.State = "subscribed"
			s.LastTopic = e.Topic
		})
		return
	}
	// 同一通道 60 秒内同主题事件去重。部分 IPC（DM36X）会把"运动中"的状态
	// 每 0.3 秒用 Initialized 反复上报；去重窗口必须大于事件录像的 30 秒，
	// 否则上一个事件片还没收尾，下一个报警又把结束时间往后推，片段永远拼不完。
	r.mu.Lock()
	// 按事件大类去重（同一路 60 秒内只留一条移动侦测 / 一条报警输入）。
	// DM36X 同一路运动会上报多种主题写法，按主题字符串比对仍会漏。
	dup := r.status.LastTs > 0 && e.At.Unix()-r.status.LastTs < 60 && r.status.LastKind == e.Kind
	r.mu.Unlock()
	if dup {
		return
	}

	typ := "移动侦测"
	if e.Kind == "alarm" {
		typ = "报警输入"
	}
	meta := fmt.Sprintf(`{"topic":%q,"source":%q,"value":%q,"ip":%q,"name":%q}`, e.Topic, e.Channel, e.Value, d.IP, d.Name)

	var snap string
	if p, err := m.rec.Snapshot(int(d.ID), &d); err == nil {
		if rel, err := filepath.Rel(m.snapRoot, p); err == nil {
			snap = "/media/snap/" + filepath.ToSlash(rel)
		}
	}
	alarm, err := m.st.CreateAlarm(typ, fmt.Sprintf("CH%02d", d.ID), 90, snap, meta)
	if err != nil {
		log.Printf("写入事件报警失败: %v", err)
	}
	m.log(d, fmt.Sprintf("%s事件：%s", typ, e.Topic), "warn")

	// 触发报警录像（在计划时段内才录）
	path := m.rec.Event(int(d.ID), typ)

	r.set(func(s *ChannelStatus) {
		s.State = "subscribed"
		s.LastTs = e.At.Unix()
		s.LastTopic = e.Topic
		s.LastKind = e.Kind
		s.Events++
		s.Message = "最近事件：" + e.Topic
	})
	if m.hub != nil {
		payload := map[string]any{
			"type": "event", "ch": d.ID, "ch_name": d.Name, "kind": e.Kind,
			"topic": e.Topic, "ts": e.At.Unix(), "recording": path != "", "path": path,
		}
		if alarm != nil {
			payload["alarm"] = alarm
		}
		m.hub.Publish("alarms", payload)
	}
}

func (m *Manager) log(d store.Device, msg, lvl string) {
	_ = m.st.AddLog("报警", d.Name, msg, "system", lvl)
}

// Status 返回所有通道的订阅状态，供 /api/events/status 使用。
func (m *Manager) Status() []ChannelStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ChannelStatus, 0, len(m.runs))
	for _, r := range m.runs {
		r.mu.Lock()
		s := r.status
		r.mu.Unlock()
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ch < out[j].Ch })
	return out
}

// Test 手动模拟一次事件，方便设备本身没开移动侦测时验证整条链路。
func (m *Manager) Test(ch int64) (map[string]any, error) {
	d, err := m.st.GetDevice(ch)
	if err != nil {
		return nil, fmt.Errorf("通道不存在")
	}
	rule, err := m.st.GetRule(int(ch))
	if err != nil {
		return nil, err
	}
	if rule == nil || rule.Mode == "off" {
		return nil, fmt.Errorf("该通道录像计划为关闭状态，先切换为移动侦测或报警联动")
	}
	r := &chanRun{}
	r.status.Ch = ch
	m.handle(r, *d, onvif.Event{
		Topic: "tns1:RuleEngine/CellMotionDetector/Motion", Kind: "motion",
		Active: true, Value: "true", At: time.Now(), Channel: "1",
	})
	return map[string]any{
		"ok": true, "in_plan": rule.EventRecordingAt(time.Now()),
		"mode": rule.Mode, "event_sec": rule.EventSec,
		"recording": m.rec.LastEvent(int(ch)) > 0,
	}, nil
}

func (r *chanRun) set(f func(*ChannelStatus)) {
	r.mu.Lock()
	f(&r.status)
	r.mu.Unlock()
}
