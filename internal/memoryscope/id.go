package memoryscope

import (
	"crypto/rand"
	"encoding/hex"
)

// newID 生成带前缀的随机标识，避免不同实体的 ID 在日志中混淆。
func newID(prefix string) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand 失败在现代系统上几乎不可能；直接 panic 以暴露环境问题。
		panic("memoryscope: cannot read random bytes: " + err.Error())
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}
