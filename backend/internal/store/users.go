package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrNotFound          = errors.New("记录不存在")
	ErrInvalidCredential = errors.New("账号或密码错误")
	ErrLocked            = errors.New("账号已锁定，请稍后再试")
	ErrDisabled          = errors.New("账号已停用")
)

type User struct {
	Name        string `json:"name"`
	Role        string `json:"role"`
	Active      bool   `json:"active"`
	LastLogin   int64  `json:"last_login"`
	LastIP      string `json:"last_ip"`
	CreatedAt   int64  `json:"created_at"`
	LockedUntil int64  `json:"locked_until"`
	FailCount   int    `json:"fail_count"`
}

type Role struct {
	Name      string `json:"name"`
	Perms     []int  `json:"perms"`
	Builtin   bool   `json:"builtin"`
	UpdatedAt int64  `json:"updated_at"`
}

// PermModules 与前端 PERM_MODULES 顺序一致。
var PermModules = []string{"preview", "playback", "export", "devices", "storage", "users", "sys"}

func (r Role) Allowed(module string) bool {
	idx := -1
	for i, m := range PermModules {
		if m == module {
			idx = i
			break
		}
	}
	if idx < 0 || idx >= len(r.Perms) {
		return false
	}
	return r.Perms[idx] == 1
}

func (s *Store) seedAdmin(password string) error {
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if password == "" {
		password = "admin"
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`INSERT INTO users(name,pass_hash,role,active,created_at) VALUES('admin',?,'管理员',1,?)`,
		string(hash), now())
	return err
}

func (s *Store) ListUsers() ([]User, error) {
	rows, err := s.DB.Query(`SELECT name,role,active,last_login,last_ip,created_at,locked_until,fail_count
		FROM users ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]User, 0, 8)
	for rows.Next() {
		var u User
		var active int
		if err := rows.Scan(&u.Name, &u.Role, &active, &u.LastLogin, &u.LastIP, &u.CreatedAt, &u.LockedUntil, &u.FailCount); err != nil {
			return nil, err
		}
		u.Active = active == 1
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) GetUser(name string) (*User, error) {
	var u User
	var active int
	err := s.DB.QueryRow(`SELECT name,role,active,last_login,last_ip,created_at,locked_until,fail_count
		FROM users WHERE name=?`, name).
		Scan(&u.Name, &u.Role, &active, &u.LastLogin, &u.LastIP, &u.CreatedAt, &u.LockedUntil, &u.FailCount)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.Active = active == 1
	return &u, nil
}

func (s *Store) CreateUser(name, password, role string, active bool) error {
	if len(password) < 6 {
		return fmt.Errorf("密码至少 6 位")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`INSERT INTO users(name,pass_hash,role,active,created_at) VALUES(?,?,?,?,?)`,
		name, string(hash), role, b2i(active), now())
	if err != nil {
		return fmt.Errorf("账号已存在或写入失败: %w", err)
	}
	return nil
}

// UpdateUser 更新角色/启用状态；password 为空表示不改密码。
func (s *Store) UpdateUser(name, role string, active bool, password string) error {
	if password != "" {
		if len(password) < 6 {
			return fmt.Errorf("密码至少 6 位")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		_, err = s.DB.Exec(`UPDATE users SET role=?,active=?,pass_hash=?,fail_count=0,locked_until=0 WHERE name=?`,
			role, b2i(active), string(hash), name)
		return err
	}
	_, err := s.DB.Exec(`UPDATE users SET role=?,active=? WHERE name=?`, role, b2i(active), name)
	return err
}

func (s *Store) DeleteUser(name string) error {
	res, err := s.DB.Exec(`DELETE FROM users WHERE name=?`, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, _ = s.DB.Exec(`DELETE FROM sessions WHERE user=?`, name)
	return nil
}

func (s *Store) ChangePassword(name, oldPass, newPass string) error {
	u, err := s.GetUser(name)
	if err != nil {
		return err
	}
	var hash string
	if err := s.DB.QueryRow(`SELECT pass_hash FROM users WHERE name=?`, name).Scan(&hash); err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(oldPass)) != nil {
		return ErrInvalidCredential
	}
	if len(newPass) < 6 {
		return fmt.Errorf("密码至少 6 位")
	}
	nh, err := bcrypt.GenerateFromPassword([]byte(newPass), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`UPDATE users SET pass_hash=? WHERE name=?`, string(nh), u.Name)
	return err
}

// Authenticate 校验账号密码，内置登录失败锁定。
func (s *Store) Authenticate(name, password, ip string, maxFail, lockMinutes int) (*User, error) {
	var hash string
	u := &User{Name: name}
	var active int
	err := s.DB.QueryRow(`SELECT name,pass_hash,role,active,last_login,last_ip,created_at,locked_until,fail_count
		FROM users WHERE name=?`, name).
		Scan(&u.Name, &hash, &u.Role, &active, &u.LastLogin, &u.LastIP, &u.CreatedAt, &u.LockedUntil, &u.FailCount)
	if err == sql.ErrNoRows {
		return nil, ErrInvalidCredential
	}
	if err != nil {
		return nil, err
	}
	u.Active = active == 1
	if !u.Active {
		return nil, ErrDisabled
	}
	if u.LockedUntil > time.Now().Unix() {
		return nil, ErrLocked
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		u.FailCount++
		locked := int64(0)
		if u.FailCount >= maxFail {
			locked = time.Now().Add(time.Duration(lockMinutes) * time.Minute).Unix()
			u.FailCount = 0
		}
		_, _ = s.DB.Exec(`UPDATE users SET fail_count=?, locked_until=? WHERE name=?`, u.FailCount, locked, name)
		return nil, ErrInvalidCredential
	}
	_, _ = s.DB.Exec(`UPDATE users SET fail_count=0, locked_until=0, last_login=?, last_ip=? WHERE name=?`,
		now(), ip, name)
	u.LastLogin, u.LastIP, u.FailCount, u.LockedUntil = now(), ip, 0, 0
	return u, nil
}

func (s *Store) CreateSession(user, ip, ua string, ttl time.Duration) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)
	t := time.Now()
	_, err := s.DB.Exec(`INSERT INTO sessions(token,user,ip,ua,created_at,expires_at) VALUES(?,?,?,?,?,?)`,
		token, user, ip, ua, t.Unix(), t.Add(ttl).Unix())
	return token, err
}

// SessionUser 通过 token 换取用户，顺带刷新过期会话。
func (s *Store) SessionUser(token string) (*User, error) {
	var name string
	var expires int64
	err := s.DB.QueryRow(`SELECT user,expires_at FROM sessions WHERE token=?`, token).Scan(&name, &expires)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if expires < time.Now().Unix() {
		_, _ = s.DB.Exec(`DELETE FROM sessions WHERE token=?`, token)
		return nil, ErrNotFound
	}
	return s.GetUser(name)
}

func (s *Store) DeleteSession(token string) {
	_, _ = s.DB.Exec(`DELETE FROM sessions WHERE token=?`, token)
}

func (s *Store) CleanupSessions() {
	_, _ = s.DB.Exec(`DELETE FROM sessions WHERE expires_at < ?`, now())
}

func (s *Store) ListRoles() ([]Role, error) {
	rows, err := s.DB.Query(`SELECT name,perms,builtin,updated_at FROM roles ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Role, 0, 4)
	for rows.Next() {
		var r Role
		var perms string
		var builtin int
		if err := rows.Scan(&r.Name, &perms, &builtin, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Builtin = builtin == 1
		_ = json.Unmarshal([]byte(perms), &r.Perms)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetRole(name string) (*Role, error) {
	var r Role
	var perms string
	var builtin int
	err := s.DB.QueryRow(`SELECT name,perms,builtin,updated_at FROM roles WHERE name=?`, name).
		Scan(&r.Name, &perms, &builtin, &r.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Builtin = builtin == 1
	_ = json.Unmarshal([]byte(perms), &r.Perms)
	return &r, nil
}

func (s *Store) SetRolePerms(name string, perms []int) error {
	if len(perms) != len(PermModules) {
		return fmt.Errorf("权限矩阵长度必须为 %d", len(PermModules))
	}
	for _, p := range perms {
		if p != 0 && p != 1 {
			return fmt.Errorf("权限值只能是 0 或 1")
		}
	}
	raw, _ := json.Marshal(perms)
	_, err := s.DB.Exec(`UPDATE roles SET perms=?, updated_at=? WHERE name=?`, string(raw), now(), name)
	return err
}