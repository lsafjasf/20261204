package strategy

import "time"

// timeNow 间接引用 time.Now，便于保持包内时间来源统一。
func timeNow() time.Time { return time.Now() }

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
