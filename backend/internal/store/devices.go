package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func jsonUnmarshal(s string, v any) error {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return json.Unmarshal([]byte(s), v)
}

// Device 是一路摄像机通道。
type Device struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Brand     string `json:"brand"`
	Model     string `json:"model"`
	IP        string `json:"ip"`
	Port      int    `json:"port"`
	Proto     string `json:"proto"`
	RTSPURL   string `json:"rtsp_url"`
	Username  string `json:"username"`
	Password  string `json:"-"`
	Res       string `json:"res"`
	FPS       int    `json:"fps"`
	Kbps      int    `json:"kbps"`
	PTZ       bool   `json:"ptz"`
	Audio     bool   `json:"audio"`
	Enabled   bool   `json:"enabled"`
	Status    string `json:"status"`
	LastSeen  int64  `json:"last_seen"`
	CreatedAt int64  `json:"created_at"`
}

// TimeRange 是周计划里的一段时间，Days 用 0=周日 … 6=周六（与 time.Weekday 一致）。
// Start/End 为当天 0 点起的分钟数；End<=Start 表示跨零点。
type TimeRange struct {
	Days  []int `json:"days"`
	Start int   `json:"start"`
	End   int   `json:"end"`
}

// RecordRule 描述一路通道的录像计划。
type RecordRule struct {
	Ch        int    `json:"ch"`
	Mode      string `json:"mode"`      // cont|schedule|motion|alarm|off
	StartMin  int    `json:"start_min"` // 0-1439（plan 为空时作为每日单时段的兜底）
	EndMin    int    `json:"end_min"`
	PreSec    int    `json:"pre_sec"`
	PostSec   int    `json:"post_sec"`
	Stream    string `json:"stream"` // main | sub
	Enabled   bool   `json:"enabled"`
	UpdatedAt int64  `json:"updated_at"`
	// Plan 周计划时段（JSON 数组），为空时用 StartMin/EndMin 每天生效。
	Plan     string      `json:"plan,omitempty"`
	Ranges   []TimeRange `json:"ranges"`
	Events   bool        `json:"events"`    // 是否订阅摄像头 ONVIF 事件（移动侦测等）
	EventSec int         `json:"event_sec"` // 每收到一次事件追加录像的秒数
}

// ParseRanges 解析周计划。Plan 为空时回退到 start_min/end_min 每天生效。
func (r *RecordRule) ParseRanges() []TimeRange {
	if len(r.Ranges) > 0 {
		return r.Ranges
	}
	if strings.TrimSpace(r.Plan) != "" {
		var out []TimeRange
		if err := jsonUnmarshal(r.Plan, &out); err == nil {
			return out
		}
	}
	if r.StartMin == r.EndMin {
		return []TimeRange{{Days: []int{0, 1, 2, 3, 4, 5, 6}, Start: 0, End: 1439}}
	}
	return []TimeRange{{Days: []int{0, 1, 2, 3, 4, 5, 6}, Start: r.StartMin, End: r.EndMin}}
}

// ActiveAt 判断 t 是否落在计划时段内。
func (r *RecordRule) ActiveAt(t time.Time) bool {
	ranges := r.ParseRanges()
	cur := t.Hour()*60 + t.Minute()
	wd := int(t.Weekday())
	for _, rg := range ranges {
		dayMatch := len(rg.Days) == 0
		for _, d := range rg.Days {
			if d == wd {
				dayMatch = true
				break
			}
		}
		if !dayMatch {
			continue
		}
		if rg.Start == rg.End {
			return true
		}
		if rg.Start < rg.End {
			if cur >= rg.Start && cur < rg.End {
				return true
			}
		} else {
			// 跨零点：当天 Start 之后，或次日 End 之前
			if cur >= rg.Start {
				return true
			}
			prev := (wd + 6) % 7
			prevOK := len(rg.Days) == 0
			for _, d := range rg.Days {
				if d == prev {
					prevOK = true
					break
				}
			}
			if prevOK && cur < rg.End {
				return true
			}
		}
	}
	return false
}

// EventRecordingAt 判断该时刻收到事件时是否应当启动录像。
func (r *RecordRule) EventRecordingAt(t time.Time) bool {
	if !r.Enabled || r.Mode == "off" {
		return false
	}
	if r.Mode == "alarm" {
		return true
	}
	return r.ActiveAt(t)
}

const deviceCols = `id,name,brand,model,ip,port,proto,rtsp_url,username,password,res,fps,kbps,ptz,audio,enabled,status,last_seen,created_at`

func scanDevice(sc interface{ Scan(...any) error }) (*Device, error) {
	var d Device
	var ptz, audio, enabled int
	err := sc.Scan(&d.ID, &d.Name, &d.Brand, &d.Model, &d.IP, &d.Port, &d.Proto,
		&d.RTSPURL, &d.Username, &d.Password, &d.Res, &d.FPS, &d.Kbps,
		&ptz, &audio, &enabled, &d.Status, &d.LastSeen, &d.CreatedAt)
	if err != nil {
		return nil, err
	}
	d.PTZ, d.Audio, d.Enabled = ptz == 1, audio == 1, enabled == 1
	return &d, nil
}

func (s *Store) ListDevices() ([]Device, error) {
	rows, err := s.DB.Query(`SELECT ` + deviceCols + ` FROM devices ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Device, 0, 8)
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

func (s *Store) GetDevice(id int64) (*Device, error) {
	row := s.DB.QueryRow(`SELECT `+deviceCols+` FROM devices WHERE id=?`, id)
	d, err := scanDevice(row)
	if err == sql.ErrNoRows {
		return nil, sql.ErrNoRows
	}
	return d, err
}

func (s *Store) CreateDevice(d *Device) error {
	if d.Port == 0 {
		d.Port = 554
	}
	if d.Proto == "" {
		d.Proto = "ONVIF"
	}
	if d.RTSPURL == "" && d.IP != "" {
		// 只在品牌明确时套用该品牌的固定路径；未知品牌留空，
		// 由上层的 ONVIF GetStreamUri / RTSP 路径探测去拿真实地址，
		// 避免把海康路径硬套到别的设备上，导致"加进来但播不出"。
		d.RTSPURL = DefaultRTSPFor(d.Brand, d.IP, d.Port)
	}
	res, err := s.DB.Exec(`INSERT INTO devices(name,brand,model,ip,port,proto,rtsp_url,username,password,res,fps,kbps,ptz,audio,enabled,status,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		d.Name, d.Brand, d.Model, d.IP, d.Port, d.Proto, d.RTSPURL, d.Username, d.Password,
		d.Res, d.FPS, d.Kbps, b2i(d.PTZ), b2i(d.Audio), b2i(d.Enabled), "offline", now())
	if err != nil {
		return err
	}
	d.ID, _ = res.LastInsertId()
	d.Status = "offline"
	d.CreatedAt = now()
	// 默认录像计划
	_, err = s.DB.Exec(`INSERT INTO record_rules(ch,mode,start_min,end_min,enabled,updated_at)
		VALUES(?,?,480,1200,1,?) ON CONFLICT(ch) DO NOTHING`, d.ID, "schedule", now())
	return err
}

func (s *Store) UpdateDevice(d *Device) error {
	_, err := s.DB.Exec(`UPDATE devices SET name=?,brand=?,model=?,ip=?,port=?,proto=?,rtsp_url=?,
		username=?,password=?,res=?,fps=?,kbps=?,ptz=?,audio=?,enabled=? WHERE id=?`,
		d.Name, d.Brand, d.Model, d.IP, d.Port, d.Proto, d.RTSPURL, d.Username, d.Password,
		d.Res, d.FPS, d.Kbps, b2i(d.PTZ), b2i(d.Audio), b2i(d.Enabled), d.ID)
	return err
}

func (s *Store) DeleteDevice(id int64) error {
	_, err := s.DB.Exec(`DELETE FROM devices WHERE id=?`, id)
	if err == nil {
		_, _ = s.DB.Exec(`DELETE FROM record_rules WHERE ch=?`, id)
	}
	return err
}

func (s *Store) SetDeviceStatus(id int64, status string) error {
	_, err := s.DB.Exec(`UPDATE devices SET status=?, last_seen=? WHERE id=?`, status, now(), id)
	return err
}

// UpdateDeviceStats 拉流成功后回写分辨率/帧率/码率。
func (s *Store) UpdateDeviceStats(id int64, res string, fps, kbps int) error {
	_, err := s.DB.Exec(`UPDATE devices SET res=?, fps=?, kbps=?, status='rec', last_seen=? WHERE id=?`,
		res, fps, kbps, now(), id)
	return err
}

func (s *Store) ListRules() ([]RecordRule, error) {
	rows, err := s.DB.Query(`SELECT ch,mode,start_min,end_min,pre_sec,post_sec,stream,enabled,updated_at,plan,events,event_sec
		FROM record_rules ORDER BY ch`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]RecordRule, 0, 8)
	for rows.Next() {
		var r RecordRule
		var en, ev int
		if err := rows.Scan(&r.Ch, &r.Mode, &r.StartMin, &r.EndMin, &r.PreSec, &r.PostSec, &r.Stream, &en, &r.UpdatedAt,
			&r.Plan, &ev, &r.EventSec); err != nil {
			return nil, err
		}
		r.Enabled = en == 1
		r.Events = ev == 1
		r.Ranges = r.ParseRanges()
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetRule(ch int) (*RecordRule, error) {
	var r RecordRule
	var en, ev int
	err := s.DB.QueryRow(`SELECT ch,mode,start_min,end_min,pre_sec,post_sec,stream,enabled,updated_at,plan,events,event_sec
		FROM record_rules WHERE ch=?`, ch).
		Scan(&r.Ch, &r.Mode, &r.StartMin, &r.EndMin, &r.PreSec, &r.PostSec, &r.Stream, &en, &r.UpdatedAt,
			&r.Plan, &ev, &r.EventSec)
	if err != nil {
		if err == sql.ErrNoRows {
			return &RecordRule{Ch: ch, Mode: "off", Enabled: false, Stream: "main"}, nil
		}
		return nil, err
	}
	r.Enabled = en == 1
	r.Events = ev == 1
	r.Ranges = r.ParseRanges()
	return &r, nil
}

func (s *Store) UpsertRule(r *RecordRule) error {
	if r.Mode == "" {
		r.Mode = "schedule"
	}
	if r.Stream == "" {
		r.Stream = "main"
	}
	if len(r.Ranges) > 0 {
		if b, err := json.Marshal(r.Ranges); err == nil {
			r.Plan = string(b)
		}
	} else if strings.TrimSpace(r.Plan) == "" {
		r.Plan = ""
	}
	_, err := s.DB.Exec(`INSERT INTO record_rules(ch,mode,start_min,end_min,pre_sec,post_sec,stream,enabled,updated_at,plan,events,event_sec)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(ch) DO UPDATE SET mode=excluded.mode,start_min=excluded.start_min,end_min=excluded.end_min,
		pre_sec=excluded.pre_sec,post_sec=excluded.post_sec,stream=excluded.stream,enabled=excluded.enabled,
		updated_at=excluded.updated_at,plan=excluded.plan,events=excluded.events,event_sec=excluded.event_sec`,
		r.Ch, r.Mode, r.StartMin, r.EndMin, r.PreSec, r.PostSec, r.Stream, b2i(r.Enabled), now(),
		r.Plan, b2i(r.Events), r.EventSec)
	return err
}

// ChannelOf 返回通道号对应的设备名，找不到时返回 CHxx。
func (s *Store) ChannelOf(ch int64) string {
	var name string
	if err := s.DB.QueryRow(`SELECT name FROM devices WHERE id=?`, ch).Scan(&name); err == nil {
		return name
	}
	return fmt.Sprintf("CH%02d", ch)
}

// BuildRTSP 组合最终的拉流地址。
// DefaultRTSPFor 返回品牌已知时的固定 RTSP 路径；未知品牌返回空字符串，
// 让调用方去走 ONVIF GetStreamUri 或 RTSP 路径探测。
func DefaultRTSPFor(brand, ip string, port int) string {
	if ip == "" {
		return ""
	}
	if port == 0 {
		port = 554
	}
	b := strings.ToLower(brand)
	path := ""
	switch {
	case strings.Contains(b, "海康") || strings.Contains(b, "hikvision"):
		path = "/Streaming/Channels/101"
	case strings.Contains(b, "大华") || strings.Contains(b, "dahua"):
		path = "/cam/realmonitor?channel=1&subtype=0"
	case strings.Contains(b, "宇视") || strings.Contains(b, "uniview"):
		path = "/media/video1"
	case strings.Contains(b, "tp-link") || strings.Contains(b, "tplink"):
		path = "/stream1"
	case strings.Contains(b, "axis"):
		path = "/axis-media/media.amp"
	}
	if path == "" {
		return ""
	}
	return fmt.Sprintf("rtsp://%s:%d%s", ip, port, path)
}

func BuildRTSP(d *Device) string {
	if d.RTSPURL != "" {
		u := d.RTSPURL
		if d.Username != "" && !strings.Contains(u, "@") && !strings.Contains(u, "username=") {
			u = strings.Replace(u, "rtsp://", "rtsp://"+d.Username+":"+d.Password+"@", 1)
		}
		return u
	}
	if d.IP == "" {
		return ""
	}
	dflt := DefaultRTSPFor(d.Brand, d.IP, d.Port)
	if dflt == "" {
		return ""
	}
	auth := ""
	if d.Username != "" {
		auth = d.Username + ":" + d.Password + "@"
	}
	return strings.Replace(dflt, fmt.Sprintf("rtsp://%s:", d.IP), fmt.Sprintf("rtsp://%s%s:", auth, d.IP), 1)
}