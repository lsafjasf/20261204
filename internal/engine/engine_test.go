package engine

import (
	"testing"
	"time"

	"wfupgrade/internal/mock"
	"wfupgrade/internal/store"
	"wfupgrade/internal/types"
)

func TestInstanceStaysPinnedToOldVersion(t *testing.T) {
	dataStore, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	v1 := mock.SeedV1(time.Now().UTC())
	if err := dataStore.SaveDefinition(v1); err != nil {
		t.Fatal(err)
	}

	workflowEngine := New(dataStore, 20*time.Millisecond)
	defer workflowEngine.Shutdown()

	instance, err := workflowEngine.StartInstance(v1.ID, map[string]any{"recordCount": 3})
	if err != nil {
		t.Fatal(err)
	}
	if instance.DefinitionVersion != 1 {
		t.Fatalf("bound version = %d, want 1", instance.DefinitionVersion)
	}

	// Pause mid-flight, publish v2, then resume: completion must stay on v1.
	waitForStep(t, dataStore, instance.ID, 1)
	if err := workflowEngine.Pause(instance.ID); err != nil {
		t.Fatal(err)
	}
	v2 := mock.GenerateV2(v1, time.Now().UTC())
	if err := dataStore.SaveDefinition(v2); err != nil {
		t.Fatal(err)
	}
	if err := workflowEngine.Resume(instance.ID); err != nil {
		t.Fatal(err)
	}

	waitForStatus(t, dataStore, instance.ID, types.StatusCompleted)
	finished, _ := dataStore.GetInstance(instance.ID)
	if finished.DefinitionVersion != 1 {
		t.Fatalf("finished version = %d, want pinned v1", finished.DefinitionVersion)
	}

	// A fresh instance binds the newly published version.
	fresh, err := workflowEngine.StartInstance(v1.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.DefinitionVersion != 2 {
		t.Fatalf("new instance version = %d, want 2", fresh.DefinitionVersion)
	}
	waitForStatus(t, dataStore, fresh.ID, types.StatusCompleted)
}

func waitForStep(t *testing.T, dataStore *store.Store, instanceID string, step int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		instance, ok := dataStore.GetInstance(instanceID)
		if ok && instance.CurrentStep >= step {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("instance %s did not reach step %d", instanceID, step)
}

func waitForStatus(t *testing.T, dataStore *store.Store, instanceID string, status types.InstanceStatus) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		instance, ok := dataStore.GetInstance(instanceID)
		if ok && instance.Status == status {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	instance, _ := dataStore.GetInstance(instanceID)
	t.Fatalf("instance %s status = %s, want %s", instanceID, instance.Status, status)
}
