// 回放片段查询与录像根目录安全校验。
package api

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"nvrserver/internal/store"
)

func (s *Server) playbackSegments(w http.ResponseWriter, r *http.Request) {
	ch, err := strconv.ParseInt(r.URL.Query().Get("ch"), 10, 64)
	if err != nil || ch <= 0 {
		fail(w, http.StatusBadRequest, "缺少有效的通道号 ch")
		return
	}
	day, err := store.ParseDay(r.URL.Query().Get("date"))
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	segs, err := s.store.ListSegments(ch, day)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	// ffmpeg 正在写的分片要等关闭时才写入 moov，回放会报 Invalid data。
	// 最近几个文件逐个检查 MP4 索引，未封盘或写坏的先从时间轴隐藏，
	// 这样用户点“最新”时会落到上一段完整录像，而不是黑屏。
	if len(segs) > 0 {
		start := len(segs) - 8
		if start < 0 {
			start = 0
		}
		for i := start; i < len(segs); i++ {
			if !mp4Playable(segs[i].Path) {
				segs = append(segs[:i], segs[i+1:]...)
				i--
			}
		}
	}
	days, _ := s.store.RecentDays(14)

	type item struct {
		Start   int64  `json:"start"` // 当天 00:00 起的秒偏移
		End     int64  `json:"end"`
		StartTs int64  `json:"start_ts"`
		EndTs   int64  `json:"end_ts"`
		Type    string `json:"type"`
		ID      string `json:"id,omitempty"`
		Conf    int    `json:"conf,omitempty"`
		Ack     bool   `json:"ack,omitempty"`
		Alarm   string `json:"alarm_type,omitempty"`
		Level   string `json:"level,omitempty"`
		Path    string `json:"path"`
		Size    int64  `json:"size"`
		URL     string `json:"url"`
		OrigURL string `json:"orig_url"`
	}
	base := dayStart(day)
	out := make([]item, 0, len(segs))
	for _, g := range segs {
		href := "/api/playback/stream?path=" + g.Path
		out = append(out, item{
			Start: g.StartTs - base, End: g.EndTs - base,
			StartTs: g.StartTs, EndTs: g.EndTs, Type: g.Kind,
			Path: g.Path, Size: g.Size,
			URL:     href + "&q=540",
			OrigURL: href + "&q=orig",
		})
	}
	// 事件报警点：不管通道是全天连续还是移动侦测，报警都要落到事件时间轴上；
	// 这类点没有独立视频文件，点它时前端会落到下面覆盖该时刻的连续片段。
	if alarms, err := s.store.ListAlarmsBetween(base, base+86400); err == nil {
		dev, _ := s.store.GetDevice(ch)
		for _, a := range alarms {
			if !alarmOfChannel(a, ch, dev) {
				continue
			}
			out = append(out, item{
				Start: a.Ts - base, End: a.Ts - base + 20,
				StartTs: a.Ts, EndTs: a.Ts + 20,
				Type: "alarm", ID: a.ID, Conf: a.Conf, Ack: a.Ack,
				Alarm: a.Type, Level: a.Level,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	ok(w, map[string]any{
		"ch":       ch,
		"channel":  s.store.ChannelOf(ch),
		"date":     day,
		"segments": out,
		"days":     days,
		"total":    len(out),
	})
}

func dayStart(day string) int64 {
	t, err := time.ParseInLocation("2006-01-02", day, time.Local)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// mp4Playable 检查 MP4 是否有 moov 索引。ffmpeg 写盘过程中只有 mdat，
// 文件关闭时才补 moov，此时用播放器打开会得到 Invalid data。
func mp4Playable(path string) bool {
	if !strings.EqualFold(filepath.Ext(path), ".mp4") {
		return true
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Size() < 8 {
		return false
	}
	head := make([]byte, 64*1024)
	n, _ := f.ReadAt(head, 0)
	if bytes.Contains(head[:n], []byte("moov")) {
		return true
	}
	tailLen := int64(2 * 1024 * 1024)
	if fi.Size() < tailLen {
		tailLen = fi.Size()
	}
	tail := make([]byte, tailLen)
	n, _ = f.ReadAt(tail, fi.Size()-tailLen)
	return n > 0 && bytes.Contains(tail[:n], []byte("moov"))
}

// safeRecordPath 确保请求的录像文件位于录像根目录内。
func (s *Server) safeRecordPath(p string) (string, error) {
	if p == "" {
		return "", fmt.Errorf("缺少 path 参数")
	}
	full, err := filepath.Abs(filepath.FromSlash(p))
	if err != nil {
		return "", err
	}
	inside := false
	for _, root := range s.recordRoots() {
		abs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		if full == abs || strings.HasPrefix(full, abs+string(os.PathSeparator)) {
			inside = true
			break
		}
	}
	if !inside {
		return "", fmt.Errorf("非法路径")
	}
	if _, err := os.Stat(full); err != nil {
		return "", fmt.Errorf("录像文件不存在")
	}
	if !mp4Playable(full) {
		return "", fmt.Errorf("该录像仍在写入或文件不完整，请选择更早的片段")
	}
	return full, nil
}

// pbProfile 是回放转码档位。摄像头普遍是 H.265，浏览器多数不支持硬解，
// 直连原文件会黑屏，所以回放统一走"低码率 H.264 代理"，导出仍用原文件。
type pbProfile struct {
	Name    string
	Height  int
	FPS     int
	Bitrate string
	Maxrate string
	Bufsize string
	GOP     int
}

var pbProfiles = map[string]pbProfile{
	"360": {Name: "360", Height: 360, FPS: 10, Bitrate: "320k", Maxrate: "420k", Bufsize: "800k", GOP: 20},
	"540": {Name: "540", Height: 540, FPS: 12, Bitrate: "700k", Maxrate: "900k", Bufsize: "1400k", GOP: 24},
	"720": {Name: "720", Height: 720, FPS: 15, Bitrate: "1400k", Maxrate: "1800k", Bufsize: "2800k", GOP: 30},
}

func pickProfile(q string) pbProfile {
	q = strings.ToLower(strings.TrimSpace(q))
	q = strings.TrimSuffix(q, "p")
	switch q {
	case "360":
		return pbProfiles["360"]
	case "720", "hd":
		return pbProfiles["720"]
	default:
		return pbProfiles["540"]
	}
}

// playbackStream 输出回放视频流。
//   - q=orig：直接下发原始 mp4（Range 支持，秒开、可拖动），给"原画"档与导出预览用；
//   - 其他档位：服务端按需转码成低码率 H.264 分片 mp4（fragmented mp4）实时推流，
//     t 为片段内起始秒，浏览器不带 Range 也能播，拖动=重新发起一次带 t 的请求。
