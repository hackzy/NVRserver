//go:build !windows

package recorder

// reapStaleRecordFFmpeg 非 Windows 平台由 systemd 管理进程组，父进程退出时子进程会被一并回收，无需处理。
func reapStaleRecordFFmpeg(string) {}
