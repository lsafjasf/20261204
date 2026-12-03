package sync

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"knowledge-freshness/internal/mock"
	"knowledge-freshness/internal/model"
	"knowledge-freshness/internal/store"
)

// Sentinel errors returned by the orchestrator.
var (
	ErrNotFound = errors.New("source not found")
	ErrBusy     = errors.New("a sync task is already running for this source")
	ErrInvalid  = errors.New("invalid source configuration")
)

// Clock abstracts time so the freshness logic is deterministic in tests.
type Clock interface {
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// Manager orchestrates scheduled and manual synchronization using only the
// Go standard library: time.Ticker drives the schedule and freshness scan,
// context.Context carries cancellation and sync.WaitGroup tracks workers.
type Manager struct {
	store  *store.Store
	remote mock.Remote
	clock  Clock

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewManager builds the orchestrator.
func NewManager(st *store.Store, remote mock.Remote, clock Clock) *Manager {
	if clock == nil {
		clock = realClock{}
	}
	return &Manager{store: st, remote: remote, clock: clock}
}

// AddSource registers a new external knowledge source.
func (m *Manager) AddSource(id, name string, interval, threshold time.Duration) (*model.Source, error) {
	if id == "" || name == "" || interval <= 0 || threshold <= 0 {
		return nil, fmt.Errorf("%w: id/name required and durations must be positive", ErrInvalid)
	}
	now := m.clock.Now()
	src := &model.Source{
		ID:             id,
		Name:           name,
		SyncInterval:   model.Duration{Duration: interval},
		StaleThreshold: model.Duration{Duration: threshold},
		Status:         model.StatusNeverSynced,
		CreatedAt:      now,
	}
	err := m.store.Mutate(func(state *model.State) error {
		for _, existing := range state.Sources {
			if existing.ID == id {
				return fmt.Errorf("%w: source %q already exists", ErrInvalid, id)
			}
		}
		state.Sources = append(state.Sources, src)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return src, nil
}

// Start launches the scheduler and freshness scan loops.
func (m *Manager) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	m.cancel = cancel
	m.wg.Add(2)
	go m.schedulerLoop(ctx)
	go m.freshnessLoop(ctx)
}

// Stop signals the loops to stop and waits for in-flight work to settle.
func (m *Manager) Stop() {
	if m.cancel != nil {
		m.cancel()
	}
	m.wg.Wait()
}

// schedulerTick is the interval at which the standard-library ticker
// wakes the scheduler to decide which sources are due.
const schedulerTick = 500 * time.Millisecond

func (m *Manager) schedulerLoop(ctx context.Context) {
	defer m.wg.Done()
	ticker := time.NewTicker(schedulerTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.dueSources(ctx)
		}
	}
}

func (m *Manager) dueSources(ctx context.Context) {
	now := m.clock.Now()
	snapshot := m.store.Snapshot()
	for _, src := range snapshot.Sources {
		base := src.CreatedAt
		if src.LastSuccessAt != nil {
			base = *src.LastSuccessAt
		}
		if now.Sub(base) < src.SyncInterval.Duration {
			continue
		}
		task, err := m.TriggerSync(src.ID, "scheduled")
		if err != nil && !errors.Is(err, ErrBusy) {
			continue
		}
		if task != nil {
			m.runTask(ctx, task.ID, task.SourceID)
		}
	}
}

func (m *Manager) freshnessLoop(ctx context.Context) {
	defer m.wg.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.refreshFreshness()
		}
	}
}

// refreshFreshness re-evaluates delay thresholds without touching the index.
func (m *Manager) refreshFreshness() {
	now := m.clock.Now()
	_ = m.store.Mutate(func(state *model.State) error {
		for _, src := range state.Sources {
			if src.RunningTaskID != 0 {
				src.Status = model.StatusSyncing
				continue
			}
			// A failed source keeps its failure state until the next
			// successful sync; the delay threshold can still escalate it
			// to stale below.
			if src.Status == model.StatusFailed {
				if src.IsStale(now) {
					src.Status = model.StatusStale
					src.StaleReason = fmt.Sprintf(
						"sync delay %s exceeds threshold %s",
						src.Delay(now).Round(time.Second),
						src.StaleThreshold.Duration,
					)
				}
				continue
			}
			if !src.IsStale(now) {
				if src.LastSuccessAt != nil {
					src.Status = model.StatusFresh
					src.StaleReason = ""
				}
				continue
			}
			src.Status = model.StatusStale
			src.StaleReason = fmt.Sprintf(
				"sync delay %s exceeds threshold %s",
				src.Delay(now).Round(time.Second),
				src.StaleThreshold.Duration,
			)
		}
		return nil
	})
}

// Now returns the orchestrator clock time.
func (m *Manager) Now() time.Time {
	return m.clock.Now()
}

// RefreshFreshness triggers an immediate threshold evaluation.
func (m *Manager) RefreshFreshness() {
	m.refreshFreshness()
}
