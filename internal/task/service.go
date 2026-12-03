package task

import (
	"errors"
	"fmt"
	"regexp"
	"time"

	"longtask/internal/lease"
	"longtask/internal/store"
)

var validID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$`)

// Clock returns the current time; injectable for deterministic tests.
type Clock func() time.Time

// Service persists tasks and applies lease/fencing guards to every mutation.
type Service struct {
	store  *store.Store
	leases *lease.Manager
	now    Clock
}

// NewService builds a Service over the given store and lease manager.
func NewService(s *store.Store, lm *lease.Manager) *Service {
	return &Service{store: s, leases: lm, now: time.Now}
}

// WithClock returns a copy using the given clock.
func (svc *Service) WithClock(clock Clock) *Service {
	cp := *svc
	cp.now = clock
	return &cp
}

func taskKey(id string) string { return "tasks/" + id + "/task" }

// Create persists a new queued task with named, pending steps.
func (svc *Service) Create(id string, stepNames []string) (*Task, error) {
	if !validID.MatchString(id) {
		return nil, fmt.Errorf("task: invalid id %q", id)
	}
	if len(stepNames) == 0 {
		return nil, errors.New("task: at least one step is required")
	}
	release, err := svc.store.Lock("task:" + id)
	if err != nil {
		return nil, err
	}
	defer release()

	if ok, err := svc.store.Exists(taskKey(id)); err != nil {
		return nil, err
	} else if ok {
		return nil, fmt.Errorf("task: %q already exists", id)
	}
	now := svc.now()
	doc := &Task{
		ID: id, Status: StatusQueued, CurrentStep: 0,
		Steps:     make([]Step, len(stepNames)),
		CreatedAt: now, UpdatedAt: now,
	}
	for i, name := range stepNames {
		doc.Steps[i] = Step{Name: name, State: StepPending}
	}
	if err := svc.save(doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// Get reads a task by id.
func (svc *Service) Get(id string) (*Task, error) {
	var doc Task
	if err := svc.store.ReadJSON(taskKey(id), &doc); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrTaskNotFound
		}
		return nil, err
	}
	return &doc, nil
}

func (svc *Service) save(doc *Task) error {
	doc.UpdatedAt = svc.now()
	version, err := svc.store.WriteJSON(taskKey(doc.ID), doc)
	if err != nil {
		return err
	}
	doc.Version = version
	return nil
}

// List returns all known task ids.
func (svc *Service) List() ([]string, error) {
	return svc.store.ListDir("tasks")
}
