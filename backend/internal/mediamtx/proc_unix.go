//go:build !windows

package mediamtx

import (
	"os/exec"
	"syscall"
)

// setProcAttr 让子进程独立成组，主进程退出时可整组回收。
func setProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
