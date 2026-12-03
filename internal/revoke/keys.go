package revoke

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// NewID 生成带前缀的可读随机 ID，例如 REV-1a2b3c4d。
func NewID(prefix string) string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand 不可用属于环境级故障，直接暴露而非静默生成弱 ID。
		panic(fmt.Sprintf("attachrevoke: crypto/rand unavailable: %v", err))
	}
	return fmt.Sprintf("%s-%s", prefix, hex.EncodeToString(b))
}

// HashHex 返回数据的 sha256 十六进制摘要。
func HashHex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// SortedJoin 把字符串集合排序后拼接，保证证据/去重输入稳定。
func SortedJoin(items []string, sep string) string {
	cp := append([]string(nil), items...)
	sort.Strings(cp)
	return strings.Join(cp, sep)
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

// uniqueSorted 去重并排序，用于等待任务集合等确定性输出。
func uniqueSorted(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}
