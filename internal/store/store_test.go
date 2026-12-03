package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"promptgate/internal/model"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	seeds, err := SeedTemplates()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.LoadOrSeed(seeds); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestPublishAndReadBackPersistsVersionedJSON(t *testing.T) {
	st := newTestStore(t)
	rel, analysis, err := st.Publish("support-reply")
	if err != nil {
		t.Fatalf("publish: %v (%v)", err, analysis.Issues)
	}
	if rel.Version != "v1.3.0" || len(rel.Usage) == 0 {
		t.Fatalf("release snapshot incomplete: %+v", rel)
	}
	path := filepath.Join(st.Dir(), "templates", "support-reply", "releases", "v1.3.0.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var disk map[string]any
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
	if disk["version"] != "v1.3.0" {
		t.Fatalf("unexpected release file: %s", raw)
	}
	got, ok := st.Release("support-reply", "v1.3.0")
	if !ok || got.Body != rel.Body {
		t.Fatalf("read-back mismatch: %+v", got)
	}
	if _, _, err := st.Publish("support-reply"); err == nil {
		t.Fatal("publishing the same version twice should fail")
	}
}

func TestPublishBlocksMissingVariable(t *testing.T) {
	st := newTestStore(t)
	tpl, _ := st.Get("release-notes")
	tpl.Body += "\n{{ghost}}"
	if _, err := st.SaveDraft(tpl); err != nil {
		t.Fatal(err)
	}
	_, analysis, err := st.Publish("release-notes")
	if err == nil || analysis.OK {
		t.Fatal("publish should be blocked by missing variable")
	}
	found := false
	for _, issue := range analysis.Issues {
		if issue.Code == "missing_variable" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing_variable issue absent: %+v", analysis.Issues)
	}
}

func TestRenamePersistsMappingAndOldInputsByVersion(t *testing.T) {
	st := newTestStore(t)
	if _, _, err := st.Publish("release-notes"); err != nil {
		t.Fatalf("seed publish: %v", err)
	}
	before, _ := st.Get("release-notes")
	upd, mig, err := st.Rename("release-notes", "audience", "reader", "v2.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if mig.FromVersion != "v2.0.1" || mig.ToVersion != "v2.1.0" {
		t.Fatalf("migration versions = %q -> %q", mig.FromVersion, mig.ToVersion)
	}
	if mig.Mapping["audience"] != "reader" {
		t.Fatalf("mapping = %+v", mig.Mapping)
	}
	if len(mig.OldInputs) != len(before.Examples) {
		t.Fatalf("old inputs count = %d", len(mig.OldInputs))
	}
	if len(mig.Checklist) == 0 {
		t.Fatal("migration checklist is empty")
	}
	path := filepath.Join(st.Dir(), "templates", "release-notes", "migrations", "v2.1.0.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0]["mapping"].(map[string]any)["audience"] != "reader" {
		t.Fatalf("migration file wrong: %s", raw)
	}
	if _, ok := upd.Examples[0].Inputs["audience"]; ok {
		t.Fatalf("draft example still has old key: %+v", upd.Examples[0].Inputs)
	}

	// A caller still sending the old name is rejected by validation.
	mutated := upd
	mutated.Examples = append([]model.Example(nil), upd.Examples...)
	ex := mutated.Examples[0]
	ex.Inputs = map[string]any{}
	for k, v := range upd.Examples[0].Inputs {
		ex.Inputs[k] = v
	}
	ex.Inputs["audience"] = "internal"
	mutated.Examples[0] = ex
	a := st.Analyze(mutated)
	if a.OK {
		t.Fatal("old caller input should be rejected")
	}
	found := false
	for _, issue := range a.Issues {
		if issue.Code == "stale_example" {
			found = true
		}
	}
	if !found {
		t.Fatalf("stale_example missing: %+v", a.Issues)
	}
}

func TestMockScenarios(t *testing.T) {
	st := newTestStore(t)
	for _, scenario := range []string{"missing_variable", "stale_example", "type_mismatch"} {
		res, err := st.Simulate("support-reply", scenario)
		if err != nil {
			t.Fatalf("%s: %v", scenario, err)
		}
		if res.Analysis.OK {
			t.Fatalf("%s should produce blocking issues", scenario)
		}
	}
	draft, _ := st.Get("support-reply")
	if draft.Body != "{{#if refund_amount > 0}}\n{{tone}} {{customer_name}}, we approved {{refund_amount}} for order {{order_id}}.\n{{else}}\n{{tone}} {{customer_name}}, order {{order_id}} is still being processed.\n{{/if}}" {
		t.Fatalf("mock mutated the stored draft: %q", draft.Body)
	}
}
