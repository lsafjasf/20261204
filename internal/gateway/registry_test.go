package gateway

import (
	"testing"

	"github.com/lsafjasf/20261204/contractgate/internal/contract"
)

const v1Sample = `{
  "ticket_id":"T-1","category":"billing","priority":"urgent","summary":"s",
  "sentiment":"negative","confidence":0.9,"tags":["a"],"assignee":"Alice",
  "estimated_hours":2,"metadata":{"language":"en","channel":"web"},"created_at":"2026-01-01T00:00:00Z"
}`

const v2Sample = `{
  "case_id":"C-1","issue_category":"security","severity":"P0","summary":"s","locale":"en",
  "owner":{"id":"o-1","display_name":"Alice"},"channel":"web","sentiment":"frustrated",
  "confidence_score":0.9,"labels":["a"],"estimate":{"value":2,"unit":"hours"}
}`

func testRegistry(t *testing.T) *Registry {
	t.Helper()
	v1, err := contract.LoadContract("../../contracts/triage-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	v2, err := contract.LoadContract("../../contracts/triage-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	return NewRegistry(v1, v2)
}

func TestFlightBindsOriginalContractAcrossCutover(t *testing.T) {
	reg := testRegistry(t)
	if reg.Active() != V1 {
		t.Fatalf("initial active should be v1, got %s", reg.Active())
	}

	oldFlight, err := reg.BeginFlight("FLT-OLD", V1)
	if err != nil {
		t.Fatal(err)
	}
	if oldFlight.BoundContractVersion() != V1 {
		t.Fatal("flight must pin v1")
	}

	if err := reg.SetActive(V2); err != nil {
		t.Fatal(err)
	}
	if reg.Active() != V2 {
		t.Fatal("cutover should switch active to v2")
	}

	// The already-running flight still validates against its pinned v1 snapshot.
	failures, err := oldFlight.Validate([]byte(v1Sample))
	if err != nil {
		t.Fatal(err)
	}
	if len(failures) != 0 {
		t.Fatalf("pinned v1 flight should accept v1 doc after cutover: %+v", failures)
	}
	if err := oldFlight.StrictDecode([]byte(v1Sample), &contract.TriageV1{}); err != nil {
		t.Fatalf("pinned v1 strict decode failed: %v", err)
	}

	// A v1 document must NOT be accepted by the active v2 contract path.
	v2Binding, _ := reg.Binding(V2)
	if f, _ := contract.ValidateDocument([]byte(v1Sample), v2Binding); len(f) == 0 {
		t.Fatal("v1 doc should fail against v2 contract")
	}

	newFlight, err := reg.BeginFlight("FLT-NEW", V2)
	if err != nil {
		t.Fatal(err)
	}
	if failures, err := newFlight.Validate([]byte(v2Sample)); err != nil || len(failures) != 0 {
		t.Fatalf("new v2 flight should accept v2 doc: failures=%v err=%v", failures, err)
	}

	// Rollback restores the pointer; the old flight binding remains intact.
	if err := reg.SetActive(V1); err != nil {
		t.Fatal(err)
	}
	if reg.Active() != V1 {
		t.Fatal("rollback should restore active v1")
	}
	if failures, _ := oldFlight.Validate([]byte(v1Sample)); len(failures) != 0 {
		t.Fatalf("old flight still bound to v1 after rollback: %+v", failures)
	}
}

func TestRunFlightDemoTrace(t *testing.T) {
	reg := testRegistry(t)
	res := RunFlightDemo(reg, FlightDemoInput{
		InFlightV1: []FlightSample{{ID: "F1", Label: "old", Raw: []byte(v1Sample)}},
		NewV2:      []FlightSample{{ID: "F2", Label: "new", Raw: []byte(v2Sample)}},
	})
	if !res.AllInFlightStillValid {
		t.Fatal("all in-flight v1 requests should remain valid")
	}
	if res.ActiveAfterCutover != V2 {
		t.Fatalf("demo should cut over to v2, got %s", res.ActiveAfterCutover)
	}
	if len(res.InFlightBoundV1) != 1 || len(res.NewRequestsBoundV2) != 1 {
		t.Fatalf("flight id lists wrong: %+v", res)
	}
	var sawCutover, sawPinnedComplete bool
	for _, e := range res.Events {
		if e.Phase == "cutover" && e.ActiveVersion == V2 {
			sawCutover = true
		}
		if e.Phase == "flight_complete" && e.BoundVersion == V1 && e.ActiveVersion == V2 && e.OK {
			sawPinnedComplete = true
		}
	}
	if !sawCutover || !sawPinnedComplete {
		t.Fatalf("trace missing cutover/pinned completion events: %+v", res.Events)
	}
}
