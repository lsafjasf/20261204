package conv_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lsafjasf/20261204/longconv/internal/conv"
)

// mockDir returns the repository mock directory when tests run with the
// package directory as cwd (go test convention).
func mockDir(t *testing.T) string {
	t.Helper()
	candidates := []string{
		filepath.Join("..", "..", "mock"),
		filepath.Join("..", "mock"),
		"mock",
	}
	for _, dir := range candidates {
		if _, err := os.Stat(filepath.Join(dir, "messages.json")); err == nil {
			return dir
		}
	}
	t.Fatal("cannot locate mock/messages.json from test working directory")
	return ""
}

func loadMockFixtures(t *testing.T) *mockFixtures {
	t.Helper()
	src := conv.NewMockSource(mockDir(t))
	msgs, err := src.LoadMessages()
	if err != nil {
		t.Fatalf("load messages: %v", err)
	}
	goals, err := src.LoadGoals()
	if err != nil {
		t.Fatalf("load goals: %v", err)
	}
	retention, err := src.LoadRetention()
	if err != nil {
		t.Fatalf("load retention: %v", err)
	}
	candidates, err := src.LoadCandidates()
	if err != nil {
		t.Fatalf("load candidates: %v", err)
	}
	newMsgs, err := src.LoadNewMessages()
	if err != nil {
		t.Fatalf("load new messages: %v", err)
	}
	return &mockFixtures{
		Messages:    msgs.Messages,
		Goals:       goals.Goals,
		Constraints: retention.Constraints,
		Candidates:  candidates.Candidates,
		NewMessages: newMsgs.Messages,
	}
}

type mockFixtures struct {
	Messages    []conv.Message
	Goals       []conv.Goal
	Constraints []conv.HardConstraint
	Candidates  []conv.SummaryCandidate
	NewMessages []conv.Message
}
