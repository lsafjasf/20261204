package service

import (
	"context"
	"fmt"
	"os"
	"time"

	"qcrouter/internal/domain"
	"qcrouter/internal/samples"
	"qcrouter/internal/sim"
	"qcrouter/internal/store"
)

const AppVersion = "qcrouter/1.0"

// Service 编排模拟引擎、存储与本地 mock。
type Service struct {
	Engine     *sim.Engine
	Strategies *store.StrategyStore
	Snapshots  *store.SnapshotStore
	Shadows    *store.ShadowStore
	SampleSet  samples.Set
}

func New(engine *sim.Engine, strategyStore *store.StrategyStore, snapshotStore *store.SnapshotStore, shadowStore *store.ShadowStore, sampleSet samples.Set) *Service {
	return &Service{
		Engine: engine, Strategies: strategyStore,
		Snapshots: snapshotStore, Shadows: shadowStore, SampleSet: sampleSet,
	}
}

func (s *Service) Samples() []domain.Sample { return s.SampleSet.Samples }

func (s *Service) provenance(strategy domain.Strategy) domain.Provenance {
	host, _ := os.Hostname()
	return domain.Provenance{
		GeneratedAt:   time.Now().UTC(),
		Host:          host,
		AppVersion:    AppVersion,
		SampleSet:     s.SampleSet.Source,
		SampleCount:   len(s.SampleSet.Samples),
		SampleSource:  s.SampleSet.Source,
		MockSource:    s.Engine.ProviderSource(),
		StrategyID:    strategy.ID,
		StrategyRev:   strategy.Revision,
		EngineVersion: sim.EngineVersion,
	}
}

// RunComparison 对比全部策略（含影子/生产/归档），不产生任何流量变更。
func (s *Service) RunComparison(ctx context.Context, notes string) (*domain.Snapshot, error) {
	strategies := s.Strategies.List()
	reports, decisions, err := s.Engine.Compare(ctx, s.SampleSet.Samples, strategies)
	if err != nil {
		return nil, err
	}
	prov := domain.Provenance{
		GeneratedAt: time.Now().UTC(), EngineVersion: sim.EngineVersion,
		AppVersion: AppVersion, SampleSet: s.SampleSet.Source,
		SampleCount: len(s.SampleSet.Samples), SampleSource: s.SampleSet.Source,
		MockSource: s.Engine.ProviderSource(),
	}
	if host, err := os.Hostname(); err == nil {
		prov.Host = host
	}
	snapshot := &domain.Snapshot{
		ID:        fmt.Sprintf("%d", time.Now().UTC().UnixNano()),
		CreatedAt: time.Now().UTC(), Provenance: prov,
		Reports: reports, Decisions: decisions, Notes: notes,
	}
	if _, err := s.Snapshots.Save(snapshot); err != nil {
		return nil, err
	}
	return snapshot, nil
}

// PreviewThreshold 用当前生产策略阈值作为基线，预览提议阈值的影响。
func (s *Service) PreviewThreshold(ctx context.Context, proposed domain.Thresholds) (sim.PreviewSummary, error) {
	active, ok := s.Strategies.Active()
	if !ok {
		return sim.PreviewSummary{}, fmt.Errorf("尚无生产策略，请先创建并晋升策略")
	}
	return s.Engine.PreviewThreshold(ctx, s.SampleSet.Samples, active.Thresholds, proposed)
}
