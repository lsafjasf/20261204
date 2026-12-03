package store

import (
	"errors"
	"path/filepath"
	"sync"

	"agentcancel/internal/agent"
)

// CheckpointStore 是检查点存储接口，本地实现只保留最后一份。
type CheckpointStore interface {
	Save(cp *agent.Checkpoint) error
	Load() (*agent.Checkpoint, error)
}

// LocalMockCheckpoint 把检查点写到本地单个 JSON 文件，
// 每次 Save 原子覆盖，因此恢复只能从最后检查点继续。
type LocalMockCheckpoint struct {
	mu   sync.Mutex
	path string
}

func NewLocalMockCheckpoint(dir string) *LocalMockCheckpoint {
	return &LocalMockCheckpoint{path: filepath.Join(dir, "checkpoint.json")}
}

func (s *LocalMockCheckpoint) Save(cp *agent.Checkpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSONAtomic(s.path, cp)
}

func (s *LocalMockCheckpoint) Load() (*agent.Checkpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cp agent.Checkpoint
	if err := readJSONFile(s.path, &cp); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, agent.ErrNoCheckpoint
		}
		return nil, err
	}
	return &cp, nil
}
