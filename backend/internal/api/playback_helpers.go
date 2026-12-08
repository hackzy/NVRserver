// 回放辅助：时间格式化、报警匹配、通道号解析。
package api

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"nvrserver/internal/store"
)

func hms(sec int) string {
	return fmt.Sprintf("%02d:%02d:%02d", sec/3600, (sec/60)%60, sec%60)
}

// alarmOfChannel 判断一条报警是否属于某个通道。
// 新报警的 Ch 写的是 CHxx；老数据写的是设备名，只能靠 meta 里的 IP 或名称兜底匹配。
func alarmOfChannel(a store.Alarm, ch int64, d *store.Device) bool {
	if n, ok := channelNo(a.Ch); ok {
		return n == ch
	}
	if d == nil || d.ID == 0 {
		return false
	}
	var meta struct {
		IP string `json:"ip"`
	}
	if json.Unmarshal([]byte(a.Meta), &meta) == nil && meta.IP != "" {
		return meta.IP == d.IP
	}
	return a.Ch == d.Name
}

func channelNo(s string) (int64, bool) {
	if len(s) >= 3 && strings.EqualFold(s[:2], "CH") {
		if n, err := strconv.ParseInt(s[2:], 10, 64); err == nil {
			return n, true
		}
	}
	return 0, false
}
