package memoryscope

import "time"

// Clock 抽象时间来源，生产环境使用系统时钟，测试中可注入固定时钟。
type Clock interface {
	Now() time.Time
}

// SystemClock 返回真实的当前时间。
type SystemClock struct{}

// Now 实现 Clock。
func (SystemClock) Now() time.Time { return time.Now() }

// FixedClock 在测试中返回固定时间。
type FixedClock struct {
	T time.Time
}

// Now 实现 Clock。
func (c FixedClock) Now() time.Time { return c.T }
