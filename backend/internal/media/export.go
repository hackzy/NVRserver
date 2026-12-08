package media

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"nvrserver/internal/config"
	"nvrserver/internal/store"
	"nvrserver/internal/ws"
)

// Exporter 串行执行导出任务：concat 片段 → 转封装/转码 → 进度推送。
type Exporter struct {
	st  *store.Store
	cfg *config.Config
	hub *ws.Hub

	mu      sync.Mutex
	running bool
}

func NewExporter(st *store.Store, cfg *config.Config, hub *ws.Hub) *Exporter {
	return &Exporter{st: st, cfg: cfg, hub: hub}
}

// Start 轮询排队任务，服务退出时中断当前 ffmpeg。
func (e *Exporter) Start(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.mu.Lock()
			if e.running {
				e.mu.Unlock()
				continue
			}
			e.running = true
			e.mu.Unlock()

			go func() {
				defer func() {
					e.mu.Lock()
					e.running = false
					e.mu.Unlock()
				}()
				for ctx.Err() == nil {
					task, err := e.st.NextQueuedExport()
					if err != nil {
						log.Printf("读取导出队列失败: %v", err)
						return
					}
					if task == nil {
						return
					}
					e.process(ctx, task)
				}
			}()
		}
	}
}

func (e *Exporter) publish(task *store.ExportTask) {
	if t, err := e.st.GetExport(task.ID); err == nil {
		e.hub.Publish("tasks", map[string]any{"type": "export", "task": t})
	}
}

func (e *Exporter) process(ctx context.Context, task *store.ExportTask) {
	_ = e.st.UpdateExport(task.ID, "running", 0, "", 0, "")
	e.publish(task)

	fail := func(msg string) {
		_ = e.st.UpdateExport(task.ID, "failed", task.Progress, "", 0, msg)
		_ = e.st.AddLog("导出", task.ChName, fmt.Sprintf("导出任务 %s 失败：%s", task.ID, msg), task.User, "bad")
		e.publish(task)
	}

	ffmpeg, err := exec.LookPath(e.cfg.Media.FFmpeg)
	if err != nil {
		fail("未找到 ffmpeg，请先安装并加入 PATH")
		return
	}

	segs, err := e.st.SegmentsBetween(task.Ch, task.StartTs, task.EndTs)
	if err != nil {
		fail("查询录像索引失败: " + err.Error())
		return
	}
	files := ListSegmentFiles(segs)
	if len(files) == 0 {
		fail("所选时段没有可用录像文件")
		return
	}

	out := filepath.Join(e.cfg.Storage.ExportRoot, task.ID+".mp4")
	listFile, err := WriteConcatList(files)
	if err != nil {
		fail("生成片段清单失败: " + err.Error())
		return
	}
	defer os.Remove(listFile)

	// 计算导出总时长（按所选时间窗裁剪）
	totalSec := 0.0
	for _, s := range segs {
		from, to := s.StartTs, s.EndTs
		if from < task.StartTs {
			from = task.StartTs
		}
		if to > task.EndTs {
			to = task.EndTs
		}
		if to > from {
			totalSec += float64(to - from)
		}
	}
	if totalSec <= 0 {
		totalSec = 1
	}

	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-f", "concat", "-safe", "0", "-i", listFile}
	if strings.Contains(strings.ToLower(task.Fmt), "h264") || strings.Contains(task.Fmt, "转码") {
		args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-c:a", "aac")
	} else {
		args = append(args, "-c", "copy")
	}
	args = append(args, "-movflags", "+faststart", "-progress", "pipe:1", "-nostats", out)

	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		fail(err.Error())
		return
	}
	var stderr strings.Builder
	cmd.Stderr = &limitedWriter{w: &stderr, limit: 8192}
	if err := cmd.Start(); err != nil {
		fail("启动 ffmpeg 失败: " + err.Error())
		return
	}

	lastPublish := time.Now()
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "out_time_us=") {
			continue
		}
		us, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "out_time_us=")), 10, 64)
		if err != nil || us < 0 {
			continue
		}
		p := int(float64(us) / 1e6 / totalSec * 100)
		if p > 99 {
			p = 99
		}
		if p > task.Progress {
			task.Progress = p
			_ = e.st.UpdateExport(task.ID, "running", p, "", 0, "")
			if time.Since(lastPublish) > 1500*time.Millisecond {
				lastPublish = time.Now()
				e.publish(task)
			}
		}
	}

	if err := cmd.Wait(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		fail("ffmpeg 执行失败: " + msg)
		return
	}

	var size int64
	if fi, err := os.Stat(out); err == nil {
		size = fi.Size()
	}
	_ = e.st.UpdateExport(task.ID, "done", 100, out, size, "")

	if task.Snap {
		go e.snapshot(task, ffmpeg, files)
	}

	_ = e.st.AddLog("导出", task.ChName,
		fmt.Sprintf("导出任务 %s 完成，%s → %s", task.ID, humanSize(size), out), task.User, "ok")
	e.publish(task)
}

// snapshot 从首段录像抽一张 JPEG，便于导出列表预览。
func (e *Exporter) snapshot(task *store.ExportTask, ffmpeg string, files []string) {
	dstDir := filepath.Join(e.cfg.Storage.SnapshotRoot, "export")
	_ = os.MkdirAll(dstDir, 0o755)
	dst := filepath.Join(dstDir, task.ID+".jpg")
	offset := 0
	if segs, err := e.st.SegmentsBetween(task.Ch, task.StartTs, task.EndTs); err == nil && len(segs) > 0 {
		if d := int(task.StartTs - segs[0].StartTs); d > 0 {
			offset = d
		}
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-ss", strconv.Itoa(offset),
		"-i", files[0], "-frames:v", "1", "-q:v", "3", dst}
	if err := exec.Command(ffmpeg, args...).Run(); err != nil {
		log.Printf("导出快照失败 %s: %v", task.ID, err)
	}
}

type limitedWriter struct {
	w     *strings.Builder
	limit int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if l.w.Len() < l.limit {
		l.w.Write(p)
	}
	return len(p), nil
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}