// RTSP 拉流超时参数适配：不同版本的 FFmpeg 对“socket 读超时”的参数名不一样。
package recorder

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// rtspIOTimeoutMicros 是 RTSP/TCP 读操作的超时（微秒）：10 秒没有数据就退出重连，
// 避免摄像头断流但 TCP 没关时 ffmpeg 永久卡死。
const rtspIOTimeoutMicros = "10000000"

var (
	rtspTimeoutMu    sync.Mutex
	rtspTimeoutCache = map[string][]string{}
)

// rtspTimeoutArgs 返回当前 ffmpeg 真正表示“socket 读超时”的参数。
//
// 坑：FFmpeg 5.x 及更早版本里，RTSP 解复用器的 -timeout 是“等待入站连接的超时”，
// 一旦设置还会隐含 listen 模式——ffmpeg 会原地监听等别人推流，永远不去连摄像头，
// 表现为有告警没录像。老版本要用 -stimeout（单位微秒）。FFmpeg 6.x 起 -stimeout
// 被改名为 -timeout，语义才是 socket 读超时。
//
// 这里直接问一次该 ffmpeg 的 rtsp 解复用器帮助文本，按能力选择，不靠版本号猜。
func rtspTimeoutArgs(ffmpegPath string) []string {
	rtspTimeoutMu.Lock()
	defer rtspTimeoutMu.Unlock()
	if args, ok := rtspTimeoutCache[ffmpegPath]; ok {
		return args
	}
	args := detectRTSPTimeoutArgs(ffmpegPath)
	rtspTimeoutCache[ffmpegPath] = args
	return args
}

func detectRTSPTimeoutArgs(ffmpegPath string) []string {
	if ffmpegPath == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, ffmpegPath, "-hide_banner", "-h", "demuxer=rtsp").CombinedOutput()
	if err != nil && len(out) == 0 {
		return nil
	}
	return pickRTSPTimeoutOption(string(out))
}

// pickRTSPTimeoutOption 根据 ffmpeg -h demuxer=rtsp 的帮助文本挑选超时参数。
func pickRTSPTimeoutOption(helpText string) []string {
	// 老版本帮助里同时有 -timeout（监听超时）和 -stimeout（socket 读超时），优先 -stimeout。
	if strings.Contains(helpText, "-stimeout") {
		return []string{"-stimeout", rtspIOTimeoutMicros}
	}
	// 新版本 -timeout 才是 socket 读超时：描述里带 microseconds（老版本是 seconds，
	// 且不同小版本描述文字略有差异，如 "socket TCP I/O" / "socket I/O"）。
	if strings.Contains(helpText, "-timeout") && strings.Contains(helpText, "microseconds") && strings.Contains(helpText, "socket") {
		return []string{"-timeout", rtspIOTimeoutMicros}
	}
	// 识别不出来就干脆不传：宁可没有读超时，也不能把拉流变成监听模式。
	return nil
}
