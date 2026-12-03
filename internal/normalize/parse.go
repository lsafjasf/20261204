// Package normalize 实现基于本地 mock 规范的字段归一、规范 diff 与增量影响分析。
package normalize

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"fieldnormalizer/internal/model"
	"time"
)

var (
	spaceRe   = regexp.MustCompile(`\s+`)
	dateLoose = regexp.MustCompile(`^(\d{4})\D+(\d{1,2})\D+(\d{1,2})\D*$`)
	bracketRe = regexp.MustCompile(`^[\s]*[【\[〔][^】\]〕]*[】\]〕][\s]*`)
)

// NormToken 对候选令牌与待匹配原值做统一的键归一（去空白、小写、全角空格）。
func NormToken(s string) string {
	s = strings.ReplaceAll(s, "\u3000", " ")
	return strings.ToLower(strings.TrimSpace(spaceRe.ReplaceAllString(s, " ")))
}

// ApplyText 按 mock 规则中声明的步骤顺序执行无损文本归一。
// 返回归一结果与实际执行的步骤说明。
func ApplyText(raw string, steps []string) (string, []string) {
	out := raw
	applied := make([]string, 0, len(steps))
	for _, step := range steps {
		switch step {
		case "trim":
			out = strings.TrimSpace(out)
			applied = append(applied, "trim")
		case "collapse_space":
			out = spaceRe.ReplaceAllString(out, " ")
			applied = append(applied, "collapse_space")
		case "fullwidth_ascii":
			out = fullwidthToHalfwidth(out)
			applied = append(applied, "fullwidth_ascii")
		case "strip_leading_brackets":
			for {
				next := bracketRe.ReplaceAllString(out, "")
				if next == out {
					break
				}
				out = next
			}
			out = strings.TrimSpace(out)
			applied = append(applied, "strip_leading_brackets")
		default:
			applied = append(applied, "unknown:"+step)
		}
	}
	return out, applied
}

// fullwidthToHalfwidth 把全角 ASCII（U+FF01..U+FF5E）与全角空格转为半角。
func fullwidthToHalfwidth(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\u3000':
			b.WriteRune(' ')
		case r >= '\uFF01' && r <= '\uFF5E':
			b.WriteRune(r - 0xFEE0)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// NormalizeVersion 把 v/V 前缀与不定段版本归一为三段数字版本（缺段补 0）。
// 无法解析时返回 false，调用方保留原值。
func NormalizeVersion(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	parts := strings.Split(s, ".")
	if len(parts) < 1 || len(parts) > 3 {
		return "", false
	}
	nums := make([]int, 0, 3)
	for _, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n < 0 {
			return "", false
		}
		nums = append(nums, n)
	}
	for len(nums) < 3 {
		nums = append(nums, 0)
	}
	return fmt.Sprintf("%d.%d.%d", nums[0], nums[1], nums[2]), true
}

// ParsePeriod 按规则声明的分隔符与日期格式解析生效期。
// 区间返回 Start/End；单个日期返回仅含 Start 的 Period；失败返回 false。
func ParsePeriod(raw string, separators []string) (*model.Period, string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, "", false
	}
	seps := append([]string(nil), separators...)
	for i := 0; i < len(seps); i++ { // 长分隔符优先，避免 " 至 " 被 "至" 抢先
		for j := i + 1; j < len(seps); j++ {
			if len(seps[j]) > len(seps[i]) {
				seps[i], seps[j] = seps[j], seps[i]
			}
		}
	}
	for _, sep := range seps {
		if sep == "" || !strings.Contains(s, sep) {
			continue
		}
		parts := strings.SplitN(s, sep, 2)
		start, ok1 := parseDateLoose(parts[0])
		end, ok2 := parseDateLoose(parts[1])
		if ok1 && ok2 {
			p := &model.Period{Start: start, End: end}
			return p, p.Start + "/" + p.End, true
		}
	}
	if start, ok := parseDateLoose(s); ok {
		p := &model.Period{Start: start}
		return p, start, true
	}
	return nil, "", false
}

// parseDateLoose 接受 2025-03-01、2025/3/1、2025年3月1日 等宽松写法并输出 ISO 日期。
func parseDateLoose(s string) (string, bool) {
	m := dateLoose.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", false
	}
	year, err1 := strconv.Atoi(m[1])
	month, err2 := strconv.Atoi(m[2])
	day, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return "", false
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if t.Year() != year || int(t.Month()) != month || t.Day() != day {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

// PeriodKey 给出生效期的冲突比较键。
func PeriodKey(p *model.Period) string {
	if p == nil {
		return ""
	}
	return p.Start + "|" + p.End
}
