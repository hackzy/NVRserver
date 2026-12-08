package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"nvrserver/internal/store"
)

type loginReq struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !s.allowLogin(ip) {
		fail(w, http.StatusTooManyRequests, "登录尝试过于频繁，请稍后再试")
		return
	}
	var req loginReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || req.Password == "" {
		fail(w, http.StatusBadRequest, "请输入账号和密码")
		return
	}

	u, err := s.store.Authenticate(req.Name, req.Password, ip,
		s.config.Auth.MaxFail, s.config.Auth.LockMinutes)
	if err != nil {
		lvl := "bad"
		msg := "登录失败：账号或密码错误"
		switch {
		case errors.Is(err, store.ErrLocked):
			msg = "登录失败：账号已锁定（连续密码错误）"
		case errors.Is(err, store.ErrDisabled):
			msg = "登录失败：账号已停用"
		}
		_ = s.store.AddLog("登录", "—", msg+"，账号 "+req.Name+"，来源 "+ip, req.Name, lvl)
		fail(w, http.StatusUnauthorized, err.Error())
		return
	}

	ttl := time.Duration(s.config.Auth.SessionHours) * time.Hour
	if req.Remember {
		ttl = 7 * 24 * time.Hour
	}
	token, err := s.store.CreateSession(u.Name, ip, r.UserAgent(), ttl)
	if err != nil {
		fail(w, http.StatusInternalServerError, "创建会话失败")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "nvr_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || strings.HasPrefix(s.config.Server.BaseURL, "https://"),
		MaxAge:   int(ttl.Seconds()),
	})
	_ = s.store.AddLog("登录", "—", "用户 "+u.Name+" 通过 "+ip+" 登录成功", u.Name, "ok")

	role, _ := s.store.GetRole(u.Role)
	ok(w, map[string]any{
		"token":      token,
		"user":       u,
		"role":       role,
		"expires_at": time.Now().Add(ttl).Unix(),
	})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if t := bearer(r); t != "" {
		s.store.DeleteSession(t)
	}
	http.SetCookie(w, &http.Cookie{Name: "nvr_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	ok(w, nil)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	token := bearer(r)
	if token == "" {
		fail(w, http.StatusUnauthorized, "未登录")
		return
	}
	u, err := s.store.SessionUser(token)
	if err != nil {
		fail(w, http.StatusUnauthorized, "登录已过期")
		return
	}
	role, _ := s.store.GetRole(u.Role)
	ok(w, map[string]any{"user": u, "role": role})
}

type changePwdReq struct {
	Old string `json:"old"`
	New string `json:"new"`
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	sess := s.current(r)
	if sess == nil {
		fail(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req changePwdReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.store.ChangePassword(sess.User.Name, req.Old, req.New); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.AddLog("配置", "—", "用户 "+sess.User.Name+" 修改了自己的密码", sess.User.Name, "ok")
	ok(w, nil)
}

// allowLogin 是简单的每 IP 限流：1 分钟最多 12 次尝试。
func (s *Server) allowLogin(ip string) bool {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	nowT := time.Now()
	cutoff := nowT.Add(-time.Minute)
	hits := s.loginHits[ip][:0]
	for _, t := range s.loginHits[ip] {
		if t.After(cutoff) {
			hits = append(hits, t)
		}
	}
	if len(hits) >= 12 {
		s.loginHits[ip] = hits
		return false
	}
	s.loginHits[ip] = append(hits, nowT)
	return true
}
