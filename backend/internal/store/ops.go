package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Alarm struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Level    string `json:"level"` // warning=移动侦测预警，alarm=需要人工处理的报警
	Ch       string `json:"ch"`
	Ts       int64  `json:"ts"`
	Conf     int    `json:"conf"`
	Ack      bool   `json:"ack"`
	Snapshot string `json:"snapshot"`
	Meta     string `json:"meta,omitempty"`
}

// AlarmLevel 移动侦测属于"警告预警"，越界/遮挡/报警输入/硬盘异常才算"报警"。
func AlarmLevel(typ string) string {
	if strings.Contains(typ, "移动") {
		return "warning"
	}
	return "alarm"
}

type Log struct {
	ID   int64  `json:"id"`
	Ts   int64  `json:"ts"`
	Type string `json:"type"`
	Ch   string `json:"ch"`
	Msg  string `json:"msg"`
	User string `json:"user"`
	Lvl  string `json:"lvl"`
}

type Disk struct {
	ID    int64  `json:"id"`
	Vol   string `json:"vol"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Role  string `json:"role"`
	Total int64  `json:"total"`
	Used  int64  `json:"used"`
	Health string `json:"health"`
	Smart string `json:"smart"`
}

func (s *Store) ListAlarms(limit int, unackedOnly bool) ([]Alarm, error) {
	if limit <= 0 {
		limit = 200
	}
	q := `SELECT id,type,ch,ts,conf,ack,snapshot,meta FROM alarms`
	if unackedOnly {
		q += ` WHERE ack=0`
	}
	q += ` ORDER BY ts DESC LIMIT ?`
	rows, err := s.DB.Query(q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Alarm, 0, 16)
	for rows.Next() {
		var a Alarm
		var ack int
		if err := rows.Scan(&a.ID, &a.Type, &a.Ch, &a.Ts, &a.Conf, &ack, &a.Snapshot, &a.Meta); err != nil {
			return nil, err
		}
		a.Ack = ack == 1
		a.Level = AlarmLevel(a.Type)
		out = append(out, a)
	}
	return out, rows.Err()
}

// ListAlarmsBetween 取某段时间内的报警，回放时间轴用来标事件点。
func (s *Store) ListAlarmsBetween(from, to int64) ([]Alarm, error) {
	rows, err := s.DB.Query(`SELECT id,type,ch,ts,conf,ack,snapshot,meta FROM alarms WHERE ts>=? AND ts<? ORDER BY ts`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Alarm, 0, 16)
	for rows.Next() {
		var a Alarm
		var ack int
		if err := rows.Scan(&a.ID, &a.Type, &a.Ch, &a.Ts, &a.Conf, &ack, &a.Snapshot, &a.Meta); err != nil {
			return nil, err
		}
		a.Ack = ack == 1
		a.Level = AlarmLevel(a.Type)
		out = append(out, a)
	}
	return out, rows.Err()
}
func (s *Store) nextAlarmID() string {
	var max sql.NullInt64
	_ = s.DB.QueryRow(`SELECT MAX(CAST(SUBSTR(id,4) AS INTEGER)) FROM alarms`).Scan(&max)
	n := int64(3065)
	if max.Valid {
		n = max.Int64
	}
	return fmt.Sprintf("AL-%d", n+1)
}

func (s *Store) CreateAlarm(typ, ch string, conf int, snapshot, meta string) (*Alarm, error) {
	a := &Alarm{ID: s.nextAlarmID(), Type: typ, Level: AlarmLevel(typ), Ch: ch, Ts: time.Now().Unix(), Conf: conf, Snapshot: snapshot, Meta: meta}
	_, err := s.DB.Exec(`INSERT INTO alarms(id,type,ch,ts,conf,ack,snapshot,meta) VALUES(?,?,?,?,?,0,?,?)`,
		a.ID, a.Type, a.Ch, a.Ts, a.Conf, a.Snapshot, a.Meta)
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (s *Store) AckAlarm(id string) error {
	_, err := s.DB.Exec(`UPDATE alarms SET ack=1 WHERE id=?`, id)
	return err
}

func (s *Store) AckAllAlarms() (int64, error) {
	res, err := s.DB.Exec(`UPDATE alarms SET ack=1 WHERE ack=0`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) UnackedCount() int {
	var n int
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM alarms WHERE ack=0`).Scan(&n)
	return n
}

// AddLog 写业务日志。用户可见的六类：报警/导出/设备/录像/登录/配置。
func (s *Store) AddLog(typ, ch, msg, user, lvl string) error {
	if lvl == "" {
		lvl = "ok"
	}
	_, err := s.DB.Exec(`INSERT INTO logs(ts,type,ch,msg,user,lvl) VALUES(?,?,?,?,?,?)`,
		now(), typ, ch, msg, user, lvl)
	return err
}

func (s *Store) ListLogs(typ, query string, limit int) ([]Log, error) {
	if limit <= 0 || limit > 1000 {
		limit = 300
	}
	sqlStr := `SELECT id,ts,type,ch,msg,user,lvl FROM logs WHERE 1=1`
	args := []any{}
	if typ != "" && typ != "全部" {
		sqlStr += ` AND type=?`
		args = append(args, typ)
	}
	if query != "" {
		sqlStr += ` AND (msg LIKE ? OR ch LIKE ? OR user LIKE ?)`
		like := "%" + query + "%"
		args = append(args, like, like, like)
	}
	sqlStr += ` ORDER BY ts DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.DB.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Log, 0, 64)
	for rows.Next() {
		var l Log
		if err := rows.Scan(&l.ID, &l.Ts, &l.Type, &l.Ch, &l.Msg, &l.User, &l.Lvl); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) PruneLogs(keepDays int) {
	if keepDays <= 0 {
		keepDays = 180
	}
	_, _ = s.DB.Exec(`DELETE FROM logs WHERE ts < ?`, time.Now().AddDate(0, 0, -keepDays).Unix())
}

func (s *Store) ListDisks() ([]Disk, error) {
	rows, err := s.DB.Query(`SELECT id,vol,name,kind,role,total,used,health,smart FROM disks ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Disk, 0, 4)
	for rows.Next() {
		var d Disk
		if err := rows.Scan(&d.ID, &d.Vol, &d.Name, &d.Kind, &d.Role, &d.Total, &d.Used, &d.Health, &d.Smart); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) AddDisk(vol, name, kind, role string) error {
	_, err := s.DB.Exec(`INSERT INTO disks(vol,name,kind,role) VALUES(?,?,?,?)
		ON CONFLICT(vol) DO UPDATE SET name=excluded.name, role=excluded.role`, vol, name, kind, role)
	return err
}

func (s *Store) GetDisk(id int64) (*Disk, error) {
	var d Disk
	err := s.DB.QueryRow(`SELECT id,vol,name,kind,role,total,used,health,smart FROM disks WHERE id=?`, id).
		Scan(&d.ID, &d.Vol, &d.Name, &d.Kind, &d.Role, &d.Total, &d.Used, &d.Health, &d.Smart)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *Store) UpdateDiskUsage(id int64, total, used int64, health string) error {
	_, err := s.DB.Exec(`UPDATE disks SET total=?, used=?, health=? WHERE id=?`, total, used, health, id)
	return err
}

func (s *Store) GetSetting(key string, dest any) error {
	var raw string
	err := s.DB.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&raw)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), dest)
}

func (s *Store) SetSetting(key string, val any) error {
	raw, err := json.Marshal(val)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`INSERT INTO settings(key,value) VALUES(?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, string(raw))
	return err
}

// SegmentStats 返回某日某通道的片段数与总时长（秒）。
func (s *Store) SegmentStats(ch int64, day string) (count int, seconds int64) {
	_ = s.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(end_ts-start_ts),0) FROM segments WHERE ch=? AND day=?`, ch, day).
		Scan(&count, &seconds)
	return
}

// ParseDay 接受 YYYY-MM-DD 或空值（默认今天）。
func ParseDay(v string) (string, error) {
	if v == "" {
		return time.Now().Format("2006-01-02"), nil
	}
	t, err := time.ParseInLocation("2006-01-02", v, time.Local)
	if err != nil {
		return "", fmt.Errorf("日期格式应为 YYYY-MM-DD")
	}
	return t.Format("2006-01-02"), nil
}

// NormalizeType 把中文日志类型归一，非法值返回空串。
func NormalizeType(v string) string {
	v = strings.TrimSpace(v)
	switch v {
	case "报警", "导出", "设备", "录像", "登录", "配置":
		return v
	}
	return ""
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }