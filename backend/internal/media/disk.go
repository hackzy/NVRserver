package media

import (
	"github.com/shirou/gopsutil/v4/disk"
)

// DiskUsage 返回路径所在磁盘的总量与已用字节。
func DiskUsage(path string) (total, used uint64, err error) {
	u, err := disk.Usage(path)
	if err != nil {
		return 0, 0, err
	}
	return u.Total, u.Used, nil
}