//go:build windows

package mediamtx

import (
	"os/exec"
	"syscall"
)

// setProcAttr 让子进程不弹控制台窗口。
func setProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
}
