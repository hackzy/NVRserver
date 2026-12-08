//go:build windows

package recorder

import (
	"log"
	"os/exec"
	"strings"
)

// reapStaleRecordFFmpeg 在服务启动时清掉上一次进程残留的 ffmpeg（父进程被强杀时子进程会变孤儿，
// 继续往同一目录写切片，导致录像/预录缓冲出现重复内容）。
func reapStaleRecordFFmpeg(recordRoot string) {
	recordRoot = strings.TrimSpace(recordRoot)
	if recordRoot == "" {
		return
	}
	esc := strings.ReplaceAll(recordRoot, `'`, `''`)
	script := `$root='` + esc + `';` +
		`$p=Get-CimInstance Win32_Process -Filter "Name='ffmpeg.exe'" | Where-Object { $_.CommandLine -and $_.CommandLine.Contains($root) };` +
		`if($p){ $p | ForEach-Object { try{ Stop-Process -Id $_.ProcessId -Force -ErrorAction Stop }catch{}; $_.ProcessId } }`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	out, err := cmd.Output()
	if err != nil {
		log.Printf("清理残留 ffmpeg 失败: %v", err)
		return
	}
	if ids := strings.TrimSpace(string(out)); ids != "" {
		log.Printf("已清理上次残留的录像 ffmpeg 进程: %s", strings.Join(strings.Fields(ids), ","))
	}
}
