// 对外查询接口与抓图。
package recorder

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"nvrserver/internal/store"
)

func (m *Manager) ctxOrBackground() context.Context {
	if m.ctx != nil {
		return m.ctx
	}
	return context.Background()
}

// LastEvent 返回通道最近一次事件的 Unix 秒。
func (m *Manager) LastEvent(ch int) int64 {
	m.eventMu.Lock()
	defer m.eventMu.Unlock()
	return m.lastEvent[ch]
}

// EventRecording 通道当前是否正因事件在录像。
func (m *Manager) EventRecording(ch int) bool {
	m.eventMu.Lock()
	defer m.eventMu.Unlock()
	return m.eventRun[ch]
}

// Snapshot 从 RTSP 抓一张 JPEG 到快照目录。
func (m *Manager) Snapshot(ch int, dev *store.Device) (string, error) {
	ffmpeg, err := exec.LookPath(m.config.Media.FFmpeg)
	if err != nil {
		return "", fmt.Errorf("未找到 ffmpeg")
	}
	dir := filepath.Join(m.config.Storage.SnapshotRoot, time.Now().Format("2006-01-02"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("CH%02d_%s.jpg", ch, time.Now().Format("150405"))
	dst := filepath.Join(dir, name)
	rtsp := store.BuildRTSP(dev)
	if rtsp == "" {
		return "", fmt.Errorf("未配置 RTSP 地址")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-rtsp_transport", "tcp", "-i", rtsp, "-frames:v", "1", "-q:v", "2", dst)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("抓图失败: %s", strings.TrimSpace(string(out)))
	}
	return dst, nil
}
