package migration

import (
	"testing"
	"time"

	"wfupgrade/internal/engine"
	"wfupgrade/internal/mock"
	"wfupgrade/internal/store"
	"wfupgrade/internal/types"
)

func TestSimulateQueuesUnmappableStepsAndApplyKeepsInstancesPinned(t *testing.T) {
	dataStore, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	v1 := mock.SeedV1(time.Now().UTC())
	if err := dataStore.SaveDefinition(v1); err != nil {
		t.Fatal(err)
	}

	workflowEngine := engine.New(dataStore, 20*time.Millisecond)
	defer workflowEngine.Shutdown()

	instance, err := workflowEngine.StartInstance(v1.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitStep(t, dataStore, instance.ID, 2)
	_ = workflowEngine.Pause(instance.ID)

	v2 := mock.GenerateV2(v1, time.Now().UTC())
	if err := dataStore.SaveDefinition(v2); err != nil {
		t.Fatal(err)
	}

	service := New(dataStore)
	simulation, err := service.Simulate(v1, v2)
	if err != nil {
		t.Fatal(err)
	}
	if len(simulation.Instances) != 1 {
		t.Fatalf("instance reports = %d, want 1", len(simulation.Instances))
	}
	report := simulation.Instances[0]
	if report.Strategy != "pin-to-bound-version-until-complete" {
		t.Fatalf("strategy = %q", report.Strategy)
	}

	// Remaining v1 steps from index 2: manual-review (semantic),
	// legacy-archive (removed), send-confirmation (cosmetic -> mappable).
	if report.UnmappableCount != 2 {
		t.Fatalf("unmappable = %d, want 2: %+v", report.UnmappableCount, report.RemainingStepDiffs)
	}
	if len(simulation.ManualTaskIDs) != 2 {
		t.Fatalf("manual tasks = %d, want 2", len(simulation.ManualTaskIDs))
	}

	// Report is persisted as JSON and reloadable.
	reloaded, ok := dataStore.GetSimulation(simulation.ID)
	if !ok || reloaded.FromVersion != 1 || reloaded.ToVersion != 2 {
		t.Fatalf("simulation persistence failed: %+v ok=%v", reloaded, ok)
	}

	tasks := dataStore.ListManualTasks()
	if len(tasks) != 2 {
		t.Fatalf("queued tasks = %d, want 2", len(tasks))
	}
	resolved, err := service.ResolveManualTask(tasks[0].ID, "mapped by ops", "tester", false)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Status != types.ManualResolved {
		t.Fatalf("task status = %s", resolved.Status)
	}

	applied, err := service.Apply(simulation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !applied.Applied {
		t.Fatal("simulation should be marked applied")
	}

	current, _ := dataStore.GetInstance(instance.ID)
	if current.DefinitionVersion != 1 {
		t.Fatalf("instance version = %d, must stay pinned to v1", current.DefinitionVersion)
	}

	events, err := dataStore.ReadHistory()
	if err != nil {
		t.Fatal(err)
	}
	if !historyContains(events, types.EventMigrationApplied) ||
		!historyContains(events, types.EventManualQueued) ||
		!historyContains(events, types.EventManualResolved) {
		t.Fatalf("history missing migration events: %+v", events)
	}
}

func waitStep(t *testing.T, dataStore *store.Store, instanceID string, step int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		instance, ok := dataStore.GetInstance(instanceID)
		if ok && instance.CurrentStep >= step {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("instance did not reach step %d", step)
}

func historyContains(events []types.HistoryEvent, target types.EventType) bool {
	for _, event := range events {
		if event.Type == target {
			return true
		}
	}
	return false
}
