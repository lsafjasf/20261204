package knowledge

import "time"

// Clock 抽象当前时间，便于测试与按查询时点回看。
type Clock interface {
	Now() time.Time
}

// SystemClock 直接委托标准库 time.Now。
type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now() }

// FixedClock 返回固定时点，用于历史查询与测试。
type FixedClock struct{ T time.Time }

func (c FixedClock) Now() time.Time { return c.T }

// ParseDate 使用标准库 time.Parse 解析 yyyy-mm-dd 形式的查询日期（UTC）。
func ParseDate(s string) (time.Time, error) {
	return time.Parse("2006-01-02", s)
}
