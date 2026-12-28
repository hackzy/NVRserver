// 预录环形缓冲：启动、清理与事件取帧。
package recorder

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (m *Manager) ensurePreBuf(ctx context.Context, ch int, rtsp string, pre int) {
	m.preMu.Lock()
	defer m.preMu.Unlock()
	if p, ok := m.pre[ch]; ok {
		if p.pctx.Err() == nil {
			p.mu.Lock()
			same := p.preSec == pre
			p.mu.Unlock()
			if same {
				return
			}
			// 预录秒数改了：环形缓冲长度按旧值算的，必须重建才能真的覆盖新窗口
			p.cancel()
		}
		delete(m.pre, ch)
		m.volMu.Lock()
		delete(m.preDirPin, ch)
		m.volMu.Unlock()
	}
	dir := m.indexer.PreBufDir(ch)
	_ = os.MkdirAll(dir, 0o755)
	m.pinPreDir(ch, dir)
	cleanPreDir(dir, 0)
	pctx, cancel := context.WithCancel(ctx)
	p := &preBuf{ch: ch, dir: dir, segSec: 2, preSec: pre, cancel: cancel, pctx: pctx,
		state: "starting", since: time.Now().Unix()}
	m.pre[ch] = p
	go m.loopPreBuf(pctx, p, rtsp)
}

func (m *Manager) loopPreBuf(ctx context.Context, p *preBuf, rtsp string) {
	defer func() {
		p.set("stopped", "")
		m.preMu.Lock()
		if cur, ok := m.pre[p.ch]; ok && cur == p {
			delete(m.pre, p.ch)
		}
		m.preMu.Unlock()
	}()
	ffmpeg, err := exec.LookPath(m.config.Media.FFmpeg)
	if err != nil {
		p.set("failed", "未找到 ffmpeg")
		m.logCh(p.ch, "预录缓冲启动失败：未找到 ffmpeg", "bad")
		return
	}
	backoff := time.Second
	for ctx.Err() == nil {
		p.mu.Lock()
		pre, seg := p.preSec, p.segSec
		p.mu.Unlock()
		if seg <= 0 {
			seg = 2
		}
		// 环形长度 = 预录秒数 × 4 + 余量，用 -segment_wrap 循环覆盖旧切片，不用清理进程
		ring := pre*4 + 10
		if ring < 24 {
			ring = 24
		}
		wrap := ring / seg
		if wrap < 6 {
			wrap = 6
		}
		pattern := filepath.Join(p.dir, "seg_%05d.mp4")
		args := []string{
			"-hide_banner", "-loglevel", "warning", "-nostdin",
			"-rtsp_transport", "tcp",
		}
		// 断流防卡死：socket 10 秒无数据即退出重连（参数名按 ffmpeg 版本自动适配）
		args = append(args, rtspTimeoutArgs(ffmpeg)...)
		args = append(args,
			"-i", rtsp,
			"-map", "0:v:0", "-map", "0:a:0?",
			"-c:v", "copy", "-c:a", "aac", "-b:a", "64k",
			"-f", "segment",
			"-segment_time", strconv.Itoa(seg),
			"-segment_wrap", strconv.Itoa(wrap),
			"-reset_timestamps", "1",
			"-segment_format", "mp4",
			pattern,
		)
		cmd := exec.CommandContext(ctx, ffmpeg, args...)
		var sb strings.Builder
		cmd.Stderr = &sb
		if err := cmd.Start(); err != nil {
			p.set("failed", err.Error())
			m.logCh(p.ch, "预录缓冲启动失败: "+err.Error(), "bad")
			backoff = nextBackoff(ctx, backoff)
			continue
		}
		p.set("running", "")
		m.publish()
		begin := time.Now()
		_ = cmd.Wait()
		if ctx.Err() != nil {
			return
		}
		elapsed := time.Since(begin)
		msg := strings.TrimSpace(sb.String())
		if len(msg) > 240 {
			msg = msg[len(msg)-240:]
		}
		p.set("retrying", msg)
		if elapsed > 20*time.Second {
			backoff = time.Second
		}
		m.logCh(p.ch, fmt.Sprintf("预录缓冲中断（持续 %s），%s 后重连", elapsed.Round(time.Second), backoff), "warn")
		backoff = nextBackoff(ctx, backoff)
	}
}

func (m *Manager) stopPreBuf(ch int) {
	m.preMu.Lock()
	p, ok := m.pre[ch]
	if ok {
		if p.cancel != nil {
			p.cancel()
		}
		delete(m.pre, ch)
		m.volMu.Lock()
		delete(m.preDirPin, ch)
		m.volMu.Unlock()
	}
	m.preMu.Unlock()
	if ok {
		_ = os.RemoveAll(p.dir)
	}
}

// preBufState 返回 (状态 running/starting/retrying/failed, 预录秒数, 错误信息)。
func (m *Manager) preBufState(ch int) (string, int, string) {
	m.preMu.Lock()
	defer m.preMu.Unlock()
	if p, ok := m.pre[ch]; ok {
		return p.snap()
	}
	return "", 0, ""
}

// PreRecord 供接口层展示：该通道预录缓冲状态与秒数。
func (m *Manager) PreRecord(ch int) (string, int) {
	s, pre, _ := m.preBufState(ch)
	return s, pre
}

func cleanPreDir(dir string, keep time.Duration) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cut := time.Now().Add(-keep)
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		if keep > 0 {
			if info, err := e.Info(); err == nil && info.ModTime().After(cut) {
				continue
			}
		}
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
}

// collectPreFiles 取目录内修改时间落在 [from, until] 的切片，按时间升序。
// 只返回"已经写完"的切片：分段封装器一开新片就创建文件，moov 要等关片才写，
// 读到正在写的半截 mp4 会让 concat 提前结束。
func collectPreFiles(dir string, from, until time.Time) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	type chunk struct {
		p string
		t time.Time
	}
	var list []chunk
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".mp4") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		mt := info.ModTime()
		if mt.Before(from) || mt.After(until) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if !chunkReady(p, info.Size()) {
			continue
		}
		list = append(list, chunk{t: mt, p: p})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].t.Before(list[j].t) })
	out := make([]string, 0, len(list))
	for _, c := range list {
		out = append(out, c.p)
	}
	return out, nil
}
