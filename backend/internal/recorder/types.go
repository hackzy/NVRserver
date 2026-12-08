// 运行状态与通道 worker 的内部数据结构。
package recorder

import (
	"context"
	"sync"
	"time"
)

type ChannelStatus struct {
	Ch        int    `json:"ch"`
	State     string `json:"state"` // recording | waiting | retrying | stopped
	Since     int64  `json:"since"`
	Restarts  int    `json:"restarts"`
	LastError string `json:"last_error"`
}

type worker struct {
	ch      int
	cancel  context.CancelFunc
	mu      sync.Mutex
	state   string
	since   int64
	restart int
	lastErr string
}

func (w *worker) set(state, errMsg string) {
	w.mu.Lock()
	if state != w.state {
		w.since = time.Now().Unix()
	}
	w.state = state
	if errMsg != "" {
		w.lastErr = errMsg
	}
	w.mu.Unlock()
}

func (w *worker) snapshot() ChannelStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	return ChannelStatus{Ch: w.ch, State: w.state, Since: w.since, Restarts: w.restart, LastError: w.lastErr}
}

// maxEventSpan 一段事件录像最长秒数，防止持续运动把同一片段无限延长。
const maxEventSpan = 300
