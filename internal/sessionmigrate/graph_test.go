package sessionmigrate

import (
	"encoding/json"
	"testing"
)

const (
	refManualFingerprint = "df224c640275f13ad45e5fb99a7b3075d4dd4fd7d976e358e43b3f5346d15b88"
	refBranchFingerprint = "6dacb215c7e23b15bf027aa4174128cd2d2b335274bb53e9a481840c3434219d"
)

var refManualEdges = []string{
	"parent|mn-fork|mn-main|fork@mn-m-2",
	"parent|mn-main|<root>|fork@-",
}

var refBranchEdges = []string{
	"merge|br-release|into|br-main",
	"parent|br-auth-oauth|br-auth|fork@auth-2",
	"parent|br-auth|br-main|fork@main-4",
	"parent|br-fix-login|br-main|fork@main-6",
	"parent|br-main|<root>|fork@-",
	"parent|br-release|br-main|fork@main-5",
}

func TestCanonicalFingerprintMatchesReference(t *testing.T) {
	if got := CanonicalFingerprint(refManualEdges); got != refManualFingerprint {
		t.Fatalf("manual fingerprint = %s, want %s", got, refManualFingerprint)
	}
	if got := CanonicalFingerprint(refBranchEdges); got != refBranchFingerprint {
		t.Fatalf("branch fingerprint = %s, want %s", got, refBranchFingerprint)
	}
	// Order independence: shuffled input must yield the same checksum.
	shuffled := []string{refBranchEdges[5], refBranchEdges[0], refBranchEdges[2], refBranchEdges[4], refBranchEdges[1], refBranchEdges[3]}
	if got := CanonicalFingerprint(shuffled); got != refBranchFingerprint {
		t.Fatalf("shuffled fingerprint = %s, want %s", got, refBranchFingerprint)
	}
}

func loadSeedV1(t *testing.T, id string) *V1Document {
	t.Helper()
	seeds, err := DemoSeeds()
	if err != nil {
		t.Fatalf("load seeds: %v", err)
	}
	for _, seed := range seeds {
		if seed.ID != id {
			continue
		}
		var doc V1Document
		if err := json.Unmarshal(seed.Raw, &doc); err != nil {
			t.Fatalf("unmarshal seed %s: %v", id, err)
		}
		return &doc
	}
	t.Fatalf("seed %s not found", id)
	return nil
}

func TestBuildGraphManualFixture(t *testing.T) {
	graph := BuildGraphV1(loadSeedV1(t, "sess-demo-manual"))
	if graph.FingerprintBefore != refManualFingerprint {
		t.Fatalf("manual graph fp = %s", graph.FingerprintBefore)
	}
	if graph.Nodes != 2 || graph.ParentEdges != 1 || graph.MergeEdges != 0 {
		t.Fatalf("unexpected counts: nodes=%d parent=%d merge=%d", graph.Nodes, graph.ParentEdges, graph.MergeEdges)
	}
	if len(graph.Roots) != 1 || graph.Roots[0] != "mn-main" {
		t.Fatalf("roots = %v", graph.Roots)
	}
	if len(graph.EdgeLines) != len(refManualEdges) {
		t.Fatalf("edge lines = %v", graph.EdgeLines)
	}
	for i, want := range refManualEdges {
		if graph.EdgeLines[i] != want {
			t.Fatalf("edge[%d] = %q, want %q (all: %v)", i, graph.EdgeLines[i], want, graph.EdgeLines)
		}
	}
	wantTree := "mn-main\n  mn-fork  (fork@mn-m-2)"
	if graph.Tree != wantTree {
		t.Fatalf("tree =\n%q\nwant\n%q", graph.Tree, wantTree)
	}
	if !graph.Preserved || graph.FingerprintAfter != graph.FingerprintBefore {
		t.Fatalf("graph not preserved: %+v", graph)
	}
}

func TestBuildGraphBranchFixture(t *testing.T) {
	graph := BuildGraphV1(loadSeedV1(t, "sess-demo-branch"))
	if graph.FingerprintBefore != refBranchFingerprint {
		t.Fatalf("branch graph fp = %s, want %s", graph.FingerprintBefore, refBranchFingerprint)
	}
	if graph.Nodes != 5 || graph.ParentEdges != 4 || graph.MergeEdges != 1 {
		t.Fatalf("unexpected counts: nodes=%d parent=%d merge=%d", graph.Nodes, graph.ParentEdges, graph.MergeEdges)
	}
	if len(graph.Roots) != 1 || graph.Roots[0] != "br-main" {
		t.Fatalf("roots = %v", graph.Roots)
	}
	for i, want := range refBranchEdges {
		if graph.EdgeLines[i] != want {
			t.Fatalf("edge[%d] = %q, want %q", i, graph.EdgeLines[i], want)
		}
	}
	wantTree := "br-main\n" +
		"  br-auth  (fork@main-4)\n" +
		"    br-auth-oauth  (fork@auth-2)\n" +
		"  br-fix-login  (fork@main-6)\n" +
		"  br-release  (fork@main-5)  --merge--> br-main"
	if graph.Tree != wantTree {
		t.Fatalf("tree =\n%s\nwant\n%s", graph.Tree, wantTree)
	}
}
