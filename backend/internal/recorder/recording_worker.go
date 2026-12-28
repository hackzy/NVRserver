// 单路录像进程的启动、重连与状态维护。
package recorder

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"nvrserver/internal/store"
)

func (m *Manager) run(ctx context.Context, w *worker) {
	backoff := time.Second
	ffmpeg, err := exec.LookPath(m.config.Media.FFmpeg)
	if err != nil {
		w.set("stopped", "未找到 ffmpeg，可执行文件不在 PATH 中")
		return
	}

	for ctx.Err() == nil {
		dev, err := m.store.GetDevice(int64(w.ch))
		if err != nil {
			w.set("stopped", "通道配置不存在")
			return
		}
		rule, err := m.store.GetRule(w.ch)
		if err != nil || rule == nil || !rule.Enabled || rule.Mode == "off" {
			w.set("stopped", "")
			return
		}
		// 报警联动 / 移动侦测：平时不录，只开"预录环形缓冲"等事件，收到事件才生成片段。
		if rule.Mode == "alarm" || rule.Mode == "motion" {
			// 移动侦测要遵守计划时段：不在时段内不布防，事件来了也不录。
			if rule.Mode == "motion" && !activeNow(rule) {
				m.stopPreBuf(w.ch)
				w.set("waiting", "不在录像计划时段内")
				_ = m.store.SetDeviceStatus(int64(w.ch), "online")
				sleepCtx(ctx, 30*time.Second)
				continue
			}
			rtsp := store.BuildRTSP(dev)
			pre := rule.PreSec
			if pre < 0 {
				pre = 0
			}
			if pre > 30 {
				pre = 30
			}
			if rtsp != "" && pre > 0 {
				m.ensurePreBuf(ctx, w.ch, rtsp, pre)
				state, _, msg := m.preBufState(w.ch)
				if state == "running" {
					w.set("armed", fmt.Sprintf("已布防：预录缓冲运行中（事前 %d 秒），等待摄像头事件", pre))
				} else if state != "" {
					w.set("armed", "已布防：预录缓冲启动中，等待摄像头事件")
					_ = msg
				} else {
					w.set("armed", "已布防，等待摄像头事件")
				}
			} else {
				m.stopPreBuf(w.ch)
				w.set("armed", "已布防，等待摄像头事件（未启用预录）")
			}
			sleepCtx(ctx, 15*time.Second)
			continue
		}
		// 连续 / 定时录像：计划时段内拉流切片，不需要预录缓冲。
		m.stopPreBuf(w.ch)
		if !activeNow(rule) {
			w.set("waiting", "不在录像计划时段内")
			_ = m.store.SetDeviceStatus(int64(w.ch), "online")
			sleepCtx(ctx, 30*time.Second)
			continue
		}
		rtsp := store.BuildRTSP(dev)
		if rtsp == "" {
			w.set("stopped", "未配置 RTSP 地址")
			return
		}

		root, pattern := m.indexer.SegmentPattern(w.ch, m.needGB(w.ch))
		m.setRoot(w.ch, root)
		args := []string{
			"-hide_banner", "-loglevel", "warning", "-nostdin",
			"-rtsp_transport", "tcp",
		}
		// 摄像头断流但没关 TCP 时，socket 读取 10 秒无数据就退出重连，避免进程永久卡死
		// （参数名按 ffmpeg 版本自动适配：老版本 -stimeout，新版本 -timeout）
		args = append(args, rtspTimeoutArgs(ffmpeg)...)
		args = append(args,
			"-i", rtsp,
			"-map", "0:v:0", "-map", "0:a:0?",
			// 视频原样拷贝（不降分辨率），音频转 AAC：不少 IPC 的 G.711(pcm_mulaw) 无法直接封装进 mp4
			"-c:v", "copy", "-c:a", "aac", "-b:a", "64k",
			"-f", "segment", "-segment_time", strconv.Itoa(m.config.Storage.SegmentMinutes*60),
			"-reset_timestamps", "1", "-strftime", "1", "-segment_format", "mp4",
			pattern,
		)
		runCtx, runCancel := context.WithCancel(ctx)
		cmd := exec.CommandContext(runCtx, ffmpeg, args...)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		start := time.Now()
		if err := cmd.Start(); err != nil {
			runCancel()
			w.set("retrying", err.Error())
			m.logCh(w.ch, "启动 ffmpeg 失败: "+err.Error(), "bad")
			backoff = nextBackoff(ctx, backoff)
			continue
		}
		go m.watchVolume(runCtx, w, root, runCancel)

		w.set("recording", "")
		_ = m.store.SetDeviceStatus(int64(w.ch), "rec")
		m.publish()

		waitErr := cmd.Wait()
		runCancel()
		elapsed := time.Since(start)
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 300 {
			msg = msg[len(msg)-300:]
		}

		if ctx.Err() != nil {
			return
		}
		w.mu.Lock()
		w.restart++
		w.mu.Unlock()

		if waitErr != nil {
			if elapsed < 5*time.Second {
				_ = m.store.SetDeviceStatus(int64(w.ch), "offline")
			}
			w.set("retrying", msg)
			m.logCh(w.ch, fmt.Sprintf("拉流中断（本次持续 %s），%s 后重连", elapsed.Round(time.Second), backoff), "bad")
			backoff = nextBackoff(ctx, backoff)
		} else {
			// 正常退出（例如跨零点或计划结束），立即重试
			backoff = time.Second
		}
		_ = m.store.SetDeviceStatus(int64(w.ch), "online")
		m.publish()
	}
}

func (m *Manager) logCh(ch int, msg, lvl string) {
	_ = m.store.AddLog("设备", m.store.ChannelOf(int64(ch)),
		fmt.Sprintf("CH%02d %s", ch, msg), "system", lvl)
}

func nextBackoff(ctx context.Context, cur time.Duration) time.Duration {
	next := cur * 2
	if next > 30*time.Second {
		next = 30 * time.Second
	}
	sleepCtx(ctx, cur)
	return next
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// activeNow 判断当前是否落在录像计划时段内。cont 模式全天录，其余按周计划。
func activeNow(r *store.RecordRule) bool {
	if r.Mode == "cont" {
		return true
	}
	return r.ActiveAt(time.Now())
}

// Event 由事件联动调用：收到一次移动侦测/报警事件后触发报警录像。
// 预录缓冲可用时，把"事前 pre_sec 秒 + 事后 event_sec 秒"拼成一个报警片段（真预录）；
// 缓冲没起来时回退为直接抓流录 event_sec 秒，保证事件不丢。
// 返回录像文件路径（异步生成，正常返回空串），由 WebSocket 推送到前端。
