package memoryscope

import (
	"context"
	"encoding/json"
	"os"
)

// CandidateSource 抽象候选记忆来源。生产接入真实管线时可替换该接口，
// 当前系统只从本地 mock 读取，包含正常、过期与错误三类候选。
type CandidateSource interface {
	FetchCandidates(ctx context.Context) ([]Candidate, error)
}

// LocalMock 是基于本地 JSON 文件的候选源，文件不存在或为空时返回空切片。
type LocalMock struct {
	path string
}

// NewLocalMock 创建从 path 读取候选的 mock 源。
func NewLocalMock(path string) *LocalMock { return &LocalMock{path: path} }

// FetchCandidates 实现 CandidateSource。
func (m *LocalMock) FetchCandidates(context.Context) ([]Candidate, error) {
	data, err := os.ReadFile(m.path)
	if err != nil {
		if os.IsNotExist(err) {
			return []Candidate{}, nil
		}
		return nil, err
	}
	var candidates []Candidate
	if len(data) == 0 {
		return []Candidate{}, nil
	}
	if err := json.Unmarshal(data, &candidates); err != nil {
		return nil, err
	}
	return candidates, nil
}

// SliceMock 直接以内存切片作为候选源，便于单元测试构造边界场景。
type SliceMock struct {
	Candidates []Candidate
}

// FetchCandidates 实现 CandidateSource。
func (m SliceMock) FetchCandidates(context.Context) ([]Candidate, error) {
	return m.Candidates, nil
}
