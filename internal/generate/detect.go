// Package generate 把本地 mock 种子按主题/版本/权限范围物化为测试样本，
// 并执行重复判定与答案泄露检测，命中的样本进入隔离状态。
package generate

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode"
)

// NormalizeQuestion 归一化题干用于重复/泄露判定：
// 小写化后仅保留字母（含汉字）与数字，丢弃空白与全部标点。
// 例如 “付款后 7 天内，可以吗？” 与 “付款后7天内可以吗” 归一结果相同。
func NormalizeQuestion(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Fingerprint 返回归一化题干的 SHA-256 指纹。
func Fingerprint(normalized string) string {
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

// LeakedSpans 返回直接出现在题干中的答案片段（归一化后子串匹配）。
// 长度按 rune 计至少 2，避免单字/单数字误报。
func LeakedSpans(questionNormalized string, spans []string) []string {
	var leaked []string
	seen := map[string]bool{}
	for _, span := range spans {
		normSpan := NormalizeQuestion(span)
		if len([]rune(normSpan)) < 2 {
			continue
		}
		key := normSpan
		if seen[key] {
			continue
		}
		if strings.Contains(questionNormalized, normSpan) {
			seen[key] = true
			leaked = append(leaked, strings.TrimSpace(span))
		}
	}
	return leaked
}

// RenderQuestion 替换题干模板中的资料占位符；普通字面题干原样返回。
func RenderQuestion(question string, docTitle, sectionTitle, topicLabel string) string {
	repl := strings.NewReplacer(
		"{doc_title}", docTitle,
		"{section_title}", sectionTitle,
		"{topic_label}", topicLabel,
	)
	return repl.Replace(question)
}
