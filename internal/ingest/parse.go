package ingest

import (
	"os"
	"regexp"

	"factcheck/internal/model"
)

// claimMark 匹配答案中的事实主张标记，例如 [[C1: Go 1.24 新增 crypto/sha3 包]]。
var claimMark = regexp.MustCompile(`\[\[\s*([A-Za-z0-9_-]+)\s*:\s*(.*?)\s*\]\]`)

// RawClaim 是从答案文本里解析出来、尚未核查的主张。
type RawClaim struct {
	ID   string
	Text string
}

// ParseAnswer 读取答案文件并提取全部主张标记。
func ParseAnswer(path string) (string, []RawClaim, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil, err
	}
	body := string(data)
	matches := claimMark.FindAllStringSubmatch(body, -1)
	raw := make([]RawClaim, 0, len(matches))
	for _, m := range matches {
		raw = append(raw, RawClaim{ID: m[1], Text: m[2]})
	}
	return body, raw, nil
}

// StripMarkers 去掉标记，只保留主张正文，供核查页展示。
func StripMarkers(body string) string {
	return claimMark.ReplaceAllString(body, "$2")
}

// LoadSnippetsFile 从任意路径读取引用片段 JSON。
func LoadSnippetsFile(path string) ([]model.Snippet, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	snippets := []model.Snippet{}
	if err := unmarshalSnippets(data, &snippets); err != nil {
		return nil, err
	}
	return snippets, nil
}
