// MediaMTX 托管参数、运行状态与内部结构。
package mediamtx

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"
)

// Options 是托管参数。
type Options struct {
	Binary   string // mediamtx 可执行文件路径，空表示不托管
	DataDir  string // 配置与日志目录
	APIAddr  string // 127.0.0.1:9997
	RTSPAddr string // :8554
	WHEPAddr string // :8889
	FFmpeg   string // 转码用的 ffmpeg
	// TranscodeHEVC 为 true 时，H.265 通道自动用 ffmpeg 转成 H.264 再给浏览器
	TranscodeHEVC bool
	// PreviewTranscode 为 true 时所有通道都转码成无 B 帧的 H.264。
	// WebRTC 遇到 H.264 B 帧会直接关闭会话（MediaMTX 日志："doesn't support
	// H264 streams with B-frames"），部分 IPC 的 SPS 又不可靠，统一转码最稳。
	PreviewTranscode bool
}

// Manager 托管 MediaMTX 子进程。
type Manager struct {
	opt    Options
	cmd    *exec.Cmd
	logf   *os.File
	mu     sync.Mutex
	owns   bool   // 是否由本进程拉起
	reason string // 未托管时的原因

	codecMu sync.Mutex
	codecs  map[int]codecEntry

	// 转码通道由本进程直接拉起 ffmpeg 推流（不依赖 MediaMTX 的 runOnDemand），
	// 这样 WHEP 请求进来时 path 已经 ready，不会出现 "source has timed out"。
	pubMu  sync.Mutex
	pubs   map[int]*exec.Cmd
	pubAt  map[int]time.Time // 最近一次有人观看的时间
	pubRun bool
	stopCh chan struct{}
}

// ErrSourceNotReady 表示取流路径已经登记、但摄像头/转码进程还没出第一帧。
// API 层把它映射成 425 Too Early，让浏览器短间隔重试，而不是卡住 15 秒。
var ErrSourceNotReady = errors.New("视频源正在启动")

type codecEntry struct {
	url  string
	info StreamInfo
	at   time.Time
}
