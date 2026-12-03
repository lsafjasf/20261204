package escalation

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// NewID 生成带前缀的可读随机 ID，例如 REQ-1a2b3c4d。
func NewID(prefix string) string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand 不可用属于环境级故障，直接暴露而非静默生成弱 ID。
		panic(fmt.Sprintf("escalation: crypto/rand unavailable: %v", err))
	}
	return fmt.Sprintf("%s-%s", prefix, hex.EncodeToString(b))
}

// CanonicalScope 把范围归一化为稳定字符串，资源与操作排序后参与去重。
func CanonicalScope(s Scope) string {
	resources := append([]string(nil), s.Resources...)
	operations := append([]string(nil), s.Operations...)
	sort.Strings(resources)
	sort.Strings(operations)
	return strings.Join([]string{s.ResourceType, strings.Join(resources, ","), strings.Join(operations, ",")}, "|")
}

// DedupKey 计算同一任务下“同一目标动作 + 同一必要范围”的重复申请键。
// 权限严格绑定任务，因此 TaskID 参与哈希；跨任务的相同动作不算重复。
func DedupKey(taskID, actionID string, scope Scope) string {
	raw := taskID + "\x00" + actionID + "\x00" + CanonicalScope(scope)
	sum := sha256.Sum256([]byte(raw))
	return "dedup-" + hex.EncodeToString(sum[:6])
}

// ResourceTypeOf 从资源 URI 中提取 scheme 作为资源类型，例如 mock-vault://... -> mock-vault。
func ResourceTypeOf(uri string) string {
	if idx := strings.Index(uri, "://"); idx >= 0 {
		return uri[:idx]
	}
	return "unknown"
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
