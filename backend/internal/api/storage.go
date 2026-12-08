package api

import (
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/go-chi/chi/v5"

	"nvrserver/internal/media"
	"nvrserver/internal/volmgr"
)

func (s *Server) storageRoots() []volmgr.Info {
	if s.Vol != nil {
		return s.Vol.Usage()
	}
	// 兜底：没有卷管理器时按单目录返回
	total, used, err := media.DiskUsage(s.config.Storage.RecordRoot)
	count, bytes := s.store.SegmentTotals()
	info := volmgr.Info{Path: s.config.Storage.RecordRoot, Segments: count, Size: bytes}
	if err == nil && total > 0 {
		info.TotalGB = round1(int64(total))
		info.UsedGB = round1(int64(used))
		info.FreeGB = round1(int64(total - used))
		info.Percent = percent(int64(used), int64(total))
		info.Online = true
		info.Writable = true
	} else {
		info.Err = "目录不可访问"
	}
	return []volmgr.Info{info}
}

func (s *Server) listStorage(w http.ResponseWriter, r *http.Request) {
	disks, err := s.store.ListDisks()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(disks))
	for _, d := range disks {
		total, used, err := media.DiskUsage(d.Vol)
		if err != nil {
			// 路径暂不可用时保留上次记录值，并标记异常
			out = append(out, map[string]any{
				"id": d.ID, "vol": d.Vol, "name": d.Name, "kind": d.Kind, "role": d.Role,
				"total_gb": round1(d.Total), "used_gb": round1(d.Used),
				"percent": percent(d.Used, d.Total), "health": "不可访问", "smart": d.Smart,
			})
			continue
		}
		_ = s.store.UpdateDiskUsage(d.ID, int64(total), int64(used), healthOf(used, total))
		health := healthOf(used, total)
		out = append(out, map[string]any{
			"id": d.ID, "vol": d.Vol, "name": d.Name, "kind": d.Kind, "role": d.Role,
			"total_gb": round1(int64(total)), "used_gb": round1(int64(used)),
			"percent": percent(int64(used), int64(total)), "health": health, "smart": d.Smart,
		})
	}
	roots := s.storageRoots()
	payload := map[string]any{
		"disks": out,
		"roots": roots,
		"policy": map[string]any{
			"overwrite_percent": s.config.Storage.OverwritePercent,
			"overwrite_enabled": s.config.Storage.OverwriteEnabled,
			"keep_days":         s.config.Storage.KeepDays,
			"segment_minutes":   s.config.Storage.SegmentMinutes,
			"min_free_gb":       s.config.Storage.MinFreeGB,
		},
	}
	// 兼容旧前端：record_root 仍然给出第一块盘（主卷）的汇总
	if len(roots) > 0 {
		payload["record_root"] = roots[0]
	}
	ok(w, payload)
}

type policyReq struct {
	OverwritePercent *int      `json:"overwrite_percent"`
	OverwriteEnabled *bool     `json:"overwrite_enabled"`
	KeepDays         *int      `json:"keep_days"`
	SegmentMinutes   *int      `json:"segment_minutes"`
	MinFreeGB        *int      `json:"min_free_gb"`
	RecordRoots      *[]string `json:"record_roots"`
}

func (s *Server) putStoragePolicy(w http.ResponseWriter, r *http.Request) {
	var req policyReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	st := &s.config.Storage
	if req.OverwritePercent != nil {
		if *req.OverwritePercent < 50 || *req.OverwritePercent > 98 {
			fail(w, http.StatusBadRequest, "覆盖阈值应在 50–98 之间")
			return
		}
		st.OverwritePercent = *req.OverwritePercent
	}
	if req.OverwriteEnabled != nil {
		st.OverwriteEnabled = *req.OverwriteEnabled
	}
	if req.KeepDays != nil {
		if *req.KeepDays < 1 {
			fail(w, http.StatusBadRequest, "保留天数至少 1 天")
			return
		}
		st.KeepDays = *req.KeepDays
	}
	if req.SegmentMinutes != nil {
		if *req.SegmentMinutes < 1 || *req.SegmentMinutes > 60 {
			fail(w, http.StatusBadRequest, "切片时长应在 1–60 分钟之间")
			return
		}
		st.SegmentMinutes = *req.SegmentMinutes
	}
	if req.MinFreeGB != nil {
		if *req.MinFreeGB < 0 || *req.MinFreeGB > 200 {
			fail(w, http.StatusBadRequest, "空间门槛应在 0–200 GB 之间")
			return
		}
		st.MinFreeGB = *req.MinFreeGB
	}
	// 录像目录列表：每项就是一块"硬盘"，按顺序写满切换
	if req.RecordRoots != nil {
		roots := make([]string, 0, len(*req.RecordRoots))
		for _, p := range *req.RecordRoots {
			if p == "" {
				continue
			}
			abs, err := filepath.Abs(p)
			if err != nil {
				fail(w, http.StatusBadRequest, "无效目录: "+p)
				return
			}
			if err := os.MkdirAll(abs, 0o755); err != nil {
				fail(w, http.StatusBadRequest, "目录不可用: "+abs+"（"+err.Error()+"）")
				return
			}
			roots = append(roots, abs)
		}
		if len(roots) == 0 {
			fail(w, http.StatusBadRequest, "至少保留一个录像目录")
			return
		}
		if s.Vol != nil {
			saved, err := s.Vol.SetRoots(roots)
			if err != nil {
				fail(w, http.StatusBadRequest, err.Error())
				return
			}
			if saved != nil {
				st.RecordRoots, st.RecordRoot = saved, saved[0]
			}
		} else {
			st.RecordRoots, st.RecordRoot = roots, roots[0]
		}
	}
	if err := s.config.Save(); err != nil {
		fail(w, http.StatusInternalServerError, "保存配置失败: "+err.Error())
		return
	}
	_ = s.store.AddLog("配置", "—",
		fmt.Sprintf("存储策略更新：%d 块录像目录，占用 %d%% 触发覆盖，保留 %d 天，切片 %d 分钟",
			len(s.config.Storage.Roots()), st.OverwritePercent, st.KeepDays, st.SegmentMinutes), s.current(r).User.Name, "ok")
	ok(w, map[string]any{"policy": st, "roots": s.storageRoots()})
}

type diskReq struct {
	Vol  string `json:"vol"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Role string `json:"role"`
}

func (s *Server) addDisk(w http.ResponseWriter, r *http.Request) {
	var req diskReq
	if err := decodeJSON(r, &req); err != nil || req.Vol == "" {
		fail(w, http.StatusBadRequest, "请填写存储路径")
		return
	}
	if fi, err := os.Stat(req.Vol); err != nil || !fi.IsDir() {
		fail(w, http.StatusBadRequest, "路径不存在或不是目录: "+req.Vol)
		return
	}
	if req.Name == "" {
		req.Name = req.Vol
	}
	if req.Kind == "" {
		req.Kind = "NAS 磁盘卷"
	}
	if req.Role == "" {
		req.Role = "轮巡"
	}
	if err := s.store.AddDisk(req.Vol, req.Name, req.Kind, req.Role); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AddLog("配置", "—", "绑定存储目录 "+req.Vol, s.current(r).User.Name, "ok")
	ok(w, nil)
}

func (s *Server) deleteDisk(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if _, err := s.store.DB.Exec(`DELETE FROM disks WHERE id=?`, id); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w, nil)
}

func (s *Server) refreshDisks(w http.ResponseWriter, r *http.Request) {
	disks, _ := s.store.ListDisks()
	for _, d := range disks {
		total, used, err := media.DiskUsage(d.Vol)
		if err != nil {
			continue
		}
		_ = s.store.UpdateDiskUsage(d.ID, int64(total), int64(used), healthOf(used, total))
	}
	s.listStorage(w, r)
}

func percent(used, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return math.Round(float64(used)/float64(total)*1000) / 10
}

func round1(v int64) float64 { return math.Round(float64(v)/(1<<30)*10) / 10 }

func healthOf(used, total uint64) string {
	if total == 0 {
		return "未知"
	}
	p := float64(used) / float64(total) * 100
	switch {
	case p >= 95:
		return "空间告警"
	case p >= 90:
		return "空间紧张"
	}
	return "正常"
}
