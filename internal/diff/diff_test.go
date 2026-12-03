package diff

import (
	"testing"

	"wfupgrade/internal/types"
)

func TestCompareDetectsAllChangeKinds(t *testing.T) {
	from := types.Definition{
		ID:      "wf",
		Version: 1,
		Nodes: []types.Node{
			{ID: "keep", Type: "notify", Name: "Old Name", Config: map[string]any{"channel": "email"}},
			{ID: "drop", Type: "gateway", Name: "Drop", Config: map[string]any{"condition": "x"}},
			{ID: "tune", Type: "http.call", Name: "Call", Config: map[string]any{"retries": 2}},
		},
	}
	to := types.Definition{
		ID:      "wf",
		Version: 2,
		Nodes: []types.Node{
			{ID: "keep", Type: "notify", Name: "New Name", Config: map[string]any{"channel": "email"}},
			{ID: "tune", Type: "http.call", Name: "Call", Config: map[string]any{"retries": 4}},
			{ID: "born", Type: "approval", Name: "Born", Config: map[string]any{"approver": "team"}},
		},
	}

	result := Compare(from, to)
	kinds := map[string]types.ChangeKind{}
	for _, change := range result.Changes {
		kinds[change.NodeID] = change.Kind
	}

	if kinds["born"] != types.ChangeAdded {
		t.Fatalf("born = %v, want added", kinds["born"])
	}
	if kinds["drop"] != types.ChangeRemoved {
		t.Fatalf("drop = %v, want removed", kinds["drop"])
	}
	if kinds["tune"] != types.ChangeSemantic {
		t.Fatalf("tune = %v, want semantic", kinds["tune"])
	}
	if kinds["keep"] != types.ChangeCosmetic {
		t.Fatalf("keep = %v, want cosmetic", kinds["keep"])
	}
	if !result.HasStructuralChange() {
		t.Fatal("expected structural change to be detected")
	}

	tune := findChange(result.Changes, "tune")
	if len(tune.ConfigChanges) != 1 || tune.ConfigChanges[0].Path != "retries" {
		t.Fatalf("unexpected config changes: %+v", tune.ConfigChanges)
	}
}

func TestFingerprintIgnoresCosmeticFields(t *testing.T) {
	first := types.Node{ID: "n", Type: "notify", Name: "A", Description: "one",
		Config: map[string]any{"channel": "sms"}}
	second := types.Node{ID: "n", Type: "notify", Name: "B", Description: "two",
		Config: map[string]any{"channel": "sms"}}
	if Fingerprint(first) != Fingerprint(second) {
		t.Fatal("fingerprint should ignore name and description")
	}

	second.Config["channel"] = "email"
	if Fingerprint(first) == Fingerprint(second) {
		t.Fatal("fingerprint should change when config changes")
	}
}

func findChange(changes []types.NodeChange, nodeID string) types.NodeChange {
	for _, change := range changes {
		if change.NodeID == nodeID {
			return change
		}
	}
	return types.NodeChange{}
}
