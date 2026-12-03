package store

import (
	"errors"
	"testing"

	"agentcancel/internal/agent"
)

func TestLocalMockCheckpointKeepsLastOnly(t *testing.T) {
	store := NewLocalMockCheckpoint(t.TempDir())

	if _, err := store.Load(); !errors.Is(err, agent.ErrNoCheckpoint) {
		t.Fatalf("空存储应返回 ErrNoCheckpoint, 实际 %v", err)
	}

	first := &agent.Checkpoint{TaskID: "t", LastCompletedIndex: 0, State: agent.StateRunning}
	if err := store.Save(first); err != nil {
		t.Fatal(err)
	}
	second := &agent.Checkpoint{TaskID: "t", LastCompletedIndex: 2, State: agent.StateCanceled}
	if err := store.Save(second); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.LastCompletedIndex != 2 || loaded.State != agent.StateCanceled {
		t.Fatalf("应只保留最后检查点, 实际 %+v", loaded)
	}
}
