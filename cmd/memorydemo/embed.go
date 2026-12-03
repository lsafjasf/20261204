package main

import (
	"embed"
	"os"
	"path/filepath"
)

//go:embed candidates.json
var embeddedCandidates embed.FS

// materializeMock 把内嵌的 mock 候选 JSON 释放到数据目录，
// LocalMock 再以本地文件方式读取，满足“从本地 mock 读取”的要求。
func materializeMock(dataDir string) (string, error) {
	data, err := embeddedCandidates.ReadFile("candidates.json")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dataDir, "candidates.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}
