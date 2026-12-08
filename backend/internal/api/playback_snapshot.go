// 回放画面抓图。
package api

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type pbSnapReq struct {
	Ch    int64   `json:"ch"`
	Ts    int64   `json:"ts"`
	Path  string  `json:"path"`  // 直接指定片段文件（单帧步进用，避免按秒反查）
	Off   float64 `json:"off"`   // 片段内相对秒数（支持小数，精确到帧）
	Still bool    `json:"still"` // 单帧步进用，不写操作日志
}

// playbackSnapshot 从回放时间点抽帧，用于"截图/证据留存"和单帧步进。
func (s *Server) playbackSnapshot(w http.ResponseWriter, r *http.Request) {
	var req pbSnapReq
	if err := decodeJSON(r, &req); err != nil || req.Ch <= 0 {
		fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	var (
		full   string
		segTs  int64
		offset float64
	)
	if req.Path != "" {
		var err error
		full, err = s.safeRecordPath(req.Path)
		if err != nil {
			fail(w, http.StatusNotFound, err.Error())
			return
		}
		offset = req.Off
		if offset < 0 {
			offset = 0
		}
		if seg, okSeg := s.indexer.ParseSegmentPath(full); okSeg {
			segTs = seg.StartTs + int64(offset)
		}
	} else {
		if req.Ts <= 0 {
			fail(w, http.StatusBadRequest, "缺少 ts 或 path")
			return
		}
		segs, err := s.store.SegmentsBetween(req.Ch, req.Ts-2, req.Ts+2)
		if err != nil || len(segs) == 0 {
			fail(w, http.StatusNotFound, "该时间点没有录像")
			return
		}
		var err2 error
		full, err2 = s.safeRecordPath(segs[0].Path)
		if err2 != nil {
			fail(w, http.StatusNotFound, err2.Error())
			return
		}
		segTs = req.Ts
		offset = float64(req.Ts - segs[0].StartTs)
		if offset < 0 {
			offset = 0
		}
	}
	ffmpeg, err := exec.LookPath(s.config.Media.FFmpeg)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "未找到 ffmpeg")
		return
	}
	dir := filepath.Join(s.config.Storage.SnapshotRoot, time.Now().Format("2006-01-02"))
	if req.Still {
		dir = filepath.Join(s.config.Storage.SnapshotRoot, "_still")
	}
	_ = os.MkdirAll(dir, 0o755)
	name := fmt.Sprintf("CH%02d_%s.jpg", req.Ch, time.Now().Format("150405.000"))
	if req.Still {
		name = fmt.Sprintf("CH%02d_%d_%03d.jpg", req.Ch, segTs, int(offset*1000)%1000)
	}
	dst := filepath.Join(dir, name)
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-ss", strconv.FormatFloat(offset, 'f', 3, 64), "-i", full, "-frames:v", "1", "-q:v", "2", dst)
	if out, err := cmd.CombinedOutput(); err != nil {
		fail(w, http.StatusInternalServerError, "抽帧失败: "+strings.TrimSpace(string(out)))
		return
	}
	if !req.Still {
		_ = s.store.AddLog("录像", s.store.ChannelOf(req.Ch),
			fmt.Sprintf("回放截图 CH%02d @ %s", req.Ch, time.Unix(segTs, 0).Format("2006-01-02 15:04:05")),
			s.current(r).User.Name, "ok")
	}
	rel, _ := filepath.Rel(s.config.Storage.SnapshotRoot, dst)
	ok(w, map[string]any{"path": dst, "url": "/media/snap/" + filepath.ToSlash(rel)})
}
