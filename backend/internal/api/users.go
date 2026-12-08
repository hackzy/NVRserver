package api

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"nvrserver/internal/store"
)

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range users {
		users[i].LastIP = strings.TrimSpace(users[i].LastIP)
	}
	ok(w, users)
}

type userReq struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	Role     string `json:"role"`
	Active   *bool  `json:"active"`
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var req userReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 32 {
		fail(w, http.StatusBadRequest, "账号名必填且不超过 32 字符")
		return
	}
	if _, err := s.store.GetRole(req.Role); err != nil {
		fail(w, http.StatusBadRequest, "角色不存在")
		return
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	if err := s.store.CreateUser(req.Name, req.Password, req.Role, active); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.AddLog("配置", "—", "创建账号 "+req.Name+"（"+req.Role+"）", s.current(r).User.Name, "ok")
	ok(w, map[string]any{"name": req.Name, "role": req.Role, "active": active})
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	var req userReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	u, err := s.store.GetUser(name)
	if err != nil {
		fail(w, http.StatusNotFound, "账号不存在")
		return
	}
	role := firstNonEmpty(req.Role, u.Role)
	if _, err := s.store.GetRole(role); err != nil {
		fail(w, http.StatusBadRequest, "角色不存在")
		return
	}
	active := u.Active
	if req.Active != nil {
		active = *req.Active
	}
	if !active && name == "admin" {
		fail(w, http.StatusBadRequest, "不能停用内置管理员账号")
		return
	}
	if err := s.store.UpdateUser(name, role, active, req.Password); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.AddLog("配置", "—", "更新账号 "+name+"（"+role+"）", s.current(r).User.Name, "ok")
	ok(w, map[string]any{"name": name, "role": role, "active": active})
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if name == "admin" {
		fail(w, http.StatusBadRequest, "不能删除内置管理员账号")
		return
	}
	if name == s.current(r).User.Name {
		fail(w, http.StatusBadRequest, "不能删除当前登录账号")
		return
	}
	if err := s.store.DeleteUser(name); err != nil {
		fail(w, http.StatusNotFound, "账号不存在")
		return
	}
	_ = s.store.AddLog("配置", "—", "删除账号 "+name, s.current(r).User.Name, "warn")
	ok(w, nil)
}

func (s *Server) listRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := s.store.ListRoles()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w, map[string]any{"modules": store.PermModules, "roles": roles})
}

type roleReq struct {
	Perms []int `json:"perms"`
}

func (s *Server) putRole(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	var req roleReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if name == "管理员" {
		fail(w, http.StatusBadRequest, "内置管理员权限不可修改")
		return
	}
	if err := s.store.SetRolePerms(name, req.Perms); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.AddLog("配置", "—", "更新角色权限矩阵："+name, s.current(r).User.Name, "ok")
	role, _ := s.store.GetRole(name)
	ok(w, role)
}
