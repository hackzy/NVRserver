package media

import (
	"bytes"
	"io"
	"os"
)

// MP4Complete 判断 mp4 是否已经写完整：正常封口的文件末尾有 moov atom；
// 正在录制、或者 ffmpeg 被中途杀掉的文件没有 moov，拿去 concat/播放都会失败。
func MP4Complete(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Size() < 16 {
		return false
	}
	start := fi.Size() - (1 << 20)
	if start < 0 {
		start = 0
	}
	buf := make([]byte, fi.Size()-start)
	if _, err := f.ReadAt(buf, start); err != nil && err != io.EOF {
		return false
	}
	return bytes.Contains(buf, []byte("moov"))
}
