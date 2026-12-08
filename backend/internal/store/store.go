// Package store 封装 SQLite 数据访问：建表、种子数据、各业务表的读写。
// 采用纯 Go 驱动 modernc.org/sqlite，交叉编译到 NAS（x86/ARM）时无需 CGO。
package store

import (
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store 是所有业务表的唯一入口。上层只通过它读写 SQLite，
// 不直接持有 *sql.DB，便于后续统一加事务、重试或迁移。
type Store struct {
	DB *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS roles(
  name       TEXT PRIMARY KEY,
  perms      TEXT NOT NULL,
  builtin    INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS users(
  name         TEXT PRIMARY KEY,
  pass_hash    TEXT NOT NULL,
  role         TEXT NOT NULL,
  active       INTEGER NOT NULL DEFAULT 1,
  created_at   INTEGER NOT NULL DEFAULT 0,
  last_login   INTEGER NOT NULL DEFAULT 0,
  last_ip      TEXT NOT NULL DEFAULT '',
  fail_count   INTEGER NOT NULL DEFAULT 0,
  locked_until INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS sessions(
  token      TEXT PRIMARY KEY,
  user       TEXT NOT NULL,
  ip         TEXT NOT NULL DEFAULT '',
  ua         TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS devices(
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  name       TEXT NOT NULL,
  brand      TEXT NOT NULL DEFAULT '',
  model      TEXT NOT NULL DEFAULT '',
  ip         TEXT NOT NULL,
  port       INTEGER NOT NULL DEFAULT 554,
  proto      TEXT NOT NULL DEFAULT 'ONVIF',
  rtsp_url   TEXT NOT NULL DEFAULT '',
  username   TEXT NOT NULL DEFAULT '',
  password   TEXT NOT NULL DEFAULT '',
  res        TEXT NOT NULL DEFAULT '',
  fps        INTEGER NOT NULL DEFAULT 0,
  kbps       INTEGER NOT NULL DEFAULT 0,
  ptz        INTEGER NOT NULL DEFAULT 0,
  audio      INTEGER NOT NULL DEFAULT 0,
  enabled    INTEGER NOT NULL DEFAULT 1,
  status     TEXT NOT NULL DEFAULT 'offline',
  last_seen  INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS record_rules(
  ch         INTEGER PRIMARY KEY,
  mode       TEXT NOT NULL DEFAULT 'schedule',
  start_min  INTEGER NOT NULL DEFAULT 480,
  end_min    INTEGER NOT NULL DEFAULT 1200,
  pre_sec    INTEGER NOT NULL DEFAULT 5,
  post_sec   INTEGER NOT NULL DEFAULT 10,
  stream     TEXT NOT NULL DEFAULT 'main',
  enabled    INTEGER NOT NULL DEFAULT 1,
  updated_at INTEGER NOT NULL DEFAULT 0,
  plan       TEXT NOT NULL DEFAULT '',
  events     INTEGER NOT NULL DEFAULT 0,
  event_sec  INTEGER NOT NULL DEFAULT 30
);

CREATE TABLE IF NOT EXISTS segments(
  path     TEXT PRIMARY KEY,
  ch       INTEGER NOT NULL,
  day      TEXT NOT NULL,
  start_ts INTEGER NOT NULL,
  end_ts   INTEGER NOT NULL,
  kind     TEXT NOT NULL DEFAULT 'cont',
  size     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_segments_ch_day ON segments(ch, day, start_ts);

CREATE TABLE IF NOT EXISTS alarms(
  id       TEXT PRIMARY KEY,
  type     TEXT NOT NULL,
  ch       TEXT NOT NULL,
  ts       INTEGER NOT NULL,
  conf     INTEGER NOT NULL DEFAULT 0,
  ack      INTEGER NOT NULL DEFAULT 0,
  snapshot TEXT NOT NULL DEFAULT '',
  meta     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_alarms_ts ON alarms(ts DESC);

CREATE TABLE IF NOT EXISTS logs(
  id   INTEGER PRIMARY KEY AUTOINCREMENT,
  ts   INTEGER NOT NULL,
  type TEXT NOT NULL DEFAULT '',
  ch   TEXT NOT NULL DEFAULT '',
  msg  TEXT NOT NULL DEFAULT '',
  user TEXT NOT NULL DEFAULT '',
  lvl  TEXT NOT NULL DEFAULT 'ok'
);
CREATE INDEX IF NOT EXISTS idx_logs_ts ON logs(ts DESC);

CREATE TABLE IF NOT EXISTS export_tasks(
  id          TEXT PRIMARY KEY,
  ch          INTEGER NOT NULL DEFAULT 0,
  start_ts    INTEGER NOT NULL DEFAULT 0,
  end_ts      INTEGER NOT NULL DEFAULT 0,
  fmt         TEXT NOT NULL DEFAULT 'mp4',
  size        INTEGER NOT NULL DEFAULT 0,
  status      TEXT NOT NULL DEFAULT 'queue',
  progress    INTEGER NOT NULL DEFAULT 0,
  path        TEXT NOT NULL DEFAULT '',
  snap        INTEGER NOT NULL DEFAULT 0,
  err         TEXT NOT NULL DEFAULT '',
  created_at  INTEGER NOT NULL DEFAULT 0,
  finished_at INTEGER NOT NULL DEFAULT 0,
  user        TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS disks(
  id     INTEGER PRIMARY KEY AUTOINCREMENT,
  vol    TEXT NOT NULL UNIQUE,
  name   TEXT NOT NULL DEFAULT '',
  kind   TEXT NOT NULL DEFAULT 'NAS 磁盘卷',
  role   TEXT NOT NULL DEFAULT '主录',
  total  INTEGER NOT NULL DEFAULT 0,
  used   INTEGER NOT NULL DEFAULT 0,
  health TEXT NOT NULL DEFAULT '正常',
  smart  TEXT NOT NULL DEFAULT 'PASSED'
);

CREATE TABLE IF NOT EXISTS settings(
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
`

// Open 打开数据库并执行建表。
func Open(path string) (*Store, error) {
	p := filepath.ToSlash(path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(p, "/") {
		p = "/" + p // Windows 盘符需要 file:///D:/... 形式
	}
	u := &url.URL{Scheme: "file", Path: p}
	q := u.Query()
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Add("_pragma", "foreign_keys(1)")
	u.RawQuery = q.Encode()

	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(0)

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("连接数据库失败: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("初始化表结构失败: %w", err)
	}
	s := &Store{DB: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("升级表结构失败: %w", err)
	}
	return s, nil
}

// migrate 给老库补列（SQLite 不支持 ADD COLUMN IF NOT EXISTS，先查表结构）。
func (s *Store) migrate() error {
	cols := []struct {
		table, column, ddl string
	}{
		{"record_rules", "plan", `ALTER TABLE record_rules ADD COLUMN plan TEXT NOT NULL DEFAULT ''`},
		{"record_rules", "events", `ALTER TABLE record_rules ADD COLUMN events INTEGER NOT NULL DEFAULT 0`},
		{"record_rules", "event_sec", `ALTER TABLE record_rules ADD COLUMN event_sec INTEGER NOT NULL DEFAULT 30`},
	}
	for _, c := range cols {
		if s.hasColumn(c.table, c.column) {
			continue
		}
		if _, err := s.DB.Exec(c.ddl); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) hasColumn(table, column string) bool {
	rows, err := s.DB.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return false
		}
		if name == column {
			return true
		}
	}
	return false
}

func (s *Store) Close() error { return s.DB.Close() }

func now() int64 { return time.Now().Unix() }

// Seed 首次启动写入角色、管理员、示例通道与磁盘。
func (s *Store) Seed(adminPassword string, demo bool) error {
	if err := s.seedRoles(); err != nil {
		return err
	}
	if err := s.seedAdmin(adminPassword); err != nil {
		return err
	}
	if !demo {
		return nil
	}
	if err := s.seedDemoDevices(); err != nil {
		return err
	}
	if err := s.seedDemoAlarms(); err != nil {
		return err
	}
	return nil
}

func (s *Store) seedRoles() error {
	roles := []struct {
		Name  string
		Perms string
	}{
		{"管理员", "[1,1,1,1,1,1,1]"},
		{"普通查看员", "[1,1,0,0,0,0,0]"},
		{"值班保安", "[1,1,1,0,0,0,0]"},
	}
	for _, r := range roles {
		_, err := s.DB.Exec(`INSERT INTO roles(name, perms, builtin, updated_at)
			VALUES(?,?,1,?) ON CONFLICT(name) DO NOTHING`, r.Name, r.Perms, now())
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) seedDemoDevices() error {
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM devices`).Scan(&n); err != nil || n > 0 {
		return err
	}
	type d struct {
		name, brand, model, ip, proto, res string
		fps, kbps                          int
		ptz, audio                         bool
		status                             string
	}
	list := []d{
		{"大门口", "海康威视", "DS-2CD3T47EWD", "192.168.1.64", "ONVIF", "2688×1520", 25, 4096, true, true, "rec"},
		{"停车场入口", "大华", "IPC-HFW3441T", "192.168.1.65", "RTSP", "2560×1440", 25, 3072, true, false, "online"},
		{"一号仓库", "宇视", "IPC2124SR3", "192.168.1.72", "ONVIF", "1920×1080", 25, 2048, false, true, "rec"},
		{"收银区", "TP-LINK", "TL-IPC544", "192.168.1.83", "ONVIF", "1920×1080", 20, 1536, false, true, "online"},
		{"后门通道", "海康威视", "DS-2CD1023", "192.168.1.66", "RTSP", "1920×1080", 0, 0, false, false, "offline"},
		{"二楼走廊", "大华", "IPC-HDW2431", "192.168.1.67", "ONVIF", "2560×1440", 25, 2560, false, false, "online"},
		{"装卸区", "宇视", "IPC2324S", "192.168.1.73", "RTSP", "1920×1080", 25, 2048, true, true, "rec"},
		{"前台", "海康威视", "DS-2CD2T27", "192.168.1.68", "ONVIF", "1920×1080", 25, 1792, false, true, "online"},
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, x := range list {
		rtsp := fmt.Sprintf("rtsp://%s:554/Streaming/Channels/10%d", x.ip, (i+1)%10)
		if _, err := tx.Exec(`INSERT INTO devices(name,brand,model,ip,port,proto,rtsp_url,res,fps,kbps,ptz,audio,status,enabled,created_at)
			VALUES(?,?,?,?,554,?,?,?,?,?,?,?,?,1,?)`,
			x.name, x.brand, x.model, x.ip, x.proto, rtsp, x.res, x.fps, x.kbps,
			b2i(x.ptz), b2i(x.audio), x.status, now()); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO record_rules(ch,mode,start_min,end_min,enabled,updated_at)
			VALUES(?,?,480,1200,1,?) ON CONFLICT(ch) DO NOTHING`, i+1, "schedule", now()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) seedDemoAlarms() error {
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM alarms`).Scan(&n); err != nil || n > 0 {
		return err
	}
	t := time.Now()
	add := func(id, typ, ch string, ts time.Time, conf int, ack bool, snap string) error {
		_, err := s.DB.Exec(`INSERT INTO alarms(id,type,ch,ts,conf,ack,snapshot) VALUES(?,?,?,?,?,?,?)`,
			id, typ, ch, ts.Unix(), conf, b2i(ack), snap)
		return err
	}
	items := []struct {
		id, typ, ch string
		ago         time.Duration
		conf        int
		ack         bool
	}{
		{"AL-3071", "移动侦测", "收银区", 2 * time.Hour, 92, false},
		{"AL-3070", "越界侦测", "装卸区", 7 * time.Hour, 88, false},
		{"AL-3069", "移动侦测", "大门口", 12 * time.Hour, 76, true},
		{"AL-3068", "视频遮挡", "后门通道", 26 * time.Hour, 95, true},
		{"AL-3067", "移动侦测", "停车场入口", 30 * time.Hour, 81, true},
		{"AL-3066", "硬盘告警", "存储池", 34 * time.Hour, 0, true},
	}
	for _, a := range items {
		if err := add(a.id, a.typ, a.ch, t.Add(-a.ago), a.conf, a.ack, ""); err != nil {
			return err
		}
	}
	// 演示日志
	logs := []struct{ typ, ch, msg, user, lvl string }{
		{"录像", "全部通道", "定时录像计划生效：08:00–20:00 主码流连续录制", "system", "ok"},
		{"登录", "—", "管理员 admin 登录成功", "admin", "ok"},
		{"配置", "—", "存储策略已加载：磁盘占用 90% 触发自动覆盖", "admin", "ok"},
	}
	for _, l := range logs {
		if err := s.AddLog(l.typ, l.ch, l.msg, l.user, l.lvl); err != nil {
			return err
		}
	}
	return nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
