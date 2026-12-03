package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode/utf8"
)

// 本地 mock 摘要器：不调用外部服务，仅对敏感提示词做
// 截断式摘要，配合 SHA-256 哈希用于展示与留存。
type mockSummarizer struct{}

func (mockSummarizer) Summarize(prompt string) (summary, hash string) {
	sum := sha256.Sum256([]byte(prompt))
	hash = hex.EncodeToString(sum[:])

	redacted := redactSecrets(prompt)
	const maxRunes = 48
	if utf8.RuneCountInString(redacted) > maxRunes {
		runes := []rune(redacted)
		redacted = string(runes[:maxRunes]) + "…"
	}
	return redacted, hash
}

// 简单脱敏：遮蔽常见的密钥样式片段。
func redactSecrets(s string) string {
	fields := strings.Fields(s)
	for i, f := range fields {
		lower := strings.ToLower(f)
		if strings.Contains(lower, "key=") || strings.Contains(lower, "token=") ||
			strings.Contains(lower, "secret=") || strings.Contains(lower, "password=") {
			if idx := strings.Index(f, "="); idx >= 0 {
				fields[i] = f[:idx+1] + "***"
			}
		}
	}
	return strings.Join(fields, " ")
}
