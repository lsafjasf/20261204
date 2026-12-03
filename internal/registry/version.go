package registry

import (
	"fmt"
	"strconv"
	"strings"
)

// ParseVersion 解析 "major.minor.patch" 形式的语义化版本。
func ParseVersion(s string) ([3]int, error) {
	var v [3]int
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) < 2 || len(parts) > 3 {
		return v, fmt.Errorf("非法版本号 %q，期望 major.minor[.patch]", s)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, fmt.Errorf("非法版本号 %q", s)
		}
		v[i] = n
	}
	return v, nil
}

// Compatible 判断 agentVersion 是否落在工具的兼容版本集合中。
// 兼容条目支持精确版本（"1.2.0"）与前缀通配（"1.2"、"1"）。
func Compatible(compatibleVersions []string, agentVersion string) bool {
	agent, err := ParseVersion(agentVersion)
	if err != nil {
		return false
	}
	for _, entry := range compatibleVersions {
		ev, err := ParseVersion(entry)
		if err != nil {
			continue
		}
		depth := len(strings.Split(strings.TrimPrefix(entry, "v"), "."))
		match := true
		for i := 0; i < depth; i++ {
			if ev[i] != agent[i] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
