package escalation

import (
	"sync"
	"time"
)

// Clock 抽象时间来源，生产用 SystemClock，测试可注入 FixedClock。
type Clock interface {
	Now() time.Time
}

// SystemClock 返回真实本地时间。
type SystemClock struct{}

// Now 实现 Clock。
func (SystemClock) Now() time.Time { return time.Now() }

// FixedClock 是可手动推进的测试时钟，并发安全。
type FixedClock struct {
	mu sync.Mutex
	t  time.Time
}

// NewFixedClock 创建固定时钟。
func NewFixedClock(t time.Time) *FixedClock {
	return &FixedClock{t: t}
}

// Now 返回当前固定时间。
func (c *FixedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// Advance 将时钟向前推进 d。
func (c *FixedClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}
