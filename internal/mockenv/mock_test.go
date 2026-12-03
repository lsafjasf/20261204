package mockenv

import (
	"testing"
)

func TestDefaultDiffReportsFiveChanges(t *testing.T) {
	p := New()
	report := p.Diff(p.Source())
	if !report.Changed || report.ChangedCount != 5 {
		t.Fatalf("default diff changed=%v count=%d, want true/5", report.Changed, report.ChangedCount)
	}
	if report.Fingerprint == "" {
		t.Fatal("fingerprint must not be empty")
	}
	seen := map[string]bool{}
	for _, d := range report.Diffs {
		seen[d.Name+":"+string(d.Change)] = true
		if d.RequiresReconfirm != (d.Change != "unchanged") {
			t.Fatalf("reconfirm flag wrong for %s %s", d.Name, d.Change)
		}
	}
	for _, want := range []string{
		"relay-coder-model:changed",
		"codex-cli:changed",
		"web-search:changed",
		"playwright-shot:added",
		"legacy-http-client:removed",
		"apply-patch:unchanged",
	} {
		if !seen[want] {
			t.Errorf("missing diff coordinate %s", want)
		}
	}

	// Fingerprint is deterministic for the same inputs.
	if p.Diff(p.Source()).Fingerprint != report.Fingerprint {
		t.Fatal("fingerprint should be stable")
	}
}

func TestEqualProfilesProduceNoChange(t *testing.T) {
	p := New()
	report := p.Diff(p.Receiver())
	if report.Changed || report.ChangedCount != 0 {
		t.Fatalf("comparing receiver to itself should show no change, got %d", report.ChangedCount)
	}
}

func TestReceiverDriftChangesFingerprint(t *testing.T) {
	p := New()
	baseline := p.Source()
	before := p.Diff(baseline).Fingerprint
	drifted := ReceiverProfile()
	drifted.Model.Version = "2.0.0"
	p.SetReceiver(drifted)
	after := p.Diff(baseline)
	if after.Fingerprint == before {
		t.Fatal("fingerprint must change after receiver version drift")
	}
	if after.ChangedCount < 5 {
		t.Fatalf("drifted report should still list changes, got %d", after.ChangedCount)
	}
}

func TestHasGrant(t *testing.T) {
	grants := ReceiverGrants()
	if !HasGrant(grants, "memory.task_fact.read") {
		t.Fatal("expected task_fact grant")
	}
	if HasGrant(grants, "memory.secret.read") {
		t.Fatal("secret memory scope must not be granted by default mock")
	}
	if !HasGrant(grants, "") {
		t.Fatal("empty scope should require no grant")
	}
}

func TestSeverityForSemver(t *testing.T) {
	cases := map[[2]string]string{
		{"1.8.0", "2.0.0"}:     "high",
		{"0.167.2", "0.168.3"}: "high",
		{"1.1.0", "1.2.0"}:     "medium",
		{"1.0.0", "1.0.1"}:     "low",
	}
	for pair, want := range cases {
		if got := severityFor(pair[0], pair[1]); got != want {
			t.Errorf("severityFor(%s,%s)=%s want %s", pair[0], pair[1], got, want)
		}
	}
}
