package sessionmigrate

import "time"

func ts(t time.Time) string { return t.Format(time.RFC3339Nano) }

// BuildReport scans the JSON store and assembles the recovery report served
// at /api/recovery and written to artifacts/session-migration-report.json.
func (s *Service) BuildReport() (*Report, error) {
	records, err := s.Store.LoadRecords()
	if err != nil {
		return nil, err
	}
	points, err := s.Store.LoadRollbackPoints()
	if err != nil {
		return nil, err
	}
	snapshots, err := s.Store.SnapshotMetas()
	if err != nil {
		return nil, err
	}
	sessions, err := s.Store.SessionSummaries(records)
	if err != nil {
		return nil, err
	}

	totals := Totals{
		Sessions:       len(sessions),
		Records:        len(records),
		RollbackPoints: len(points),
		Snapshots:      len(snapshots),
	}
	for _, r := range records {
		switch r.Status {
		case StatusSucceeded:
			totals.Succeeded++
		case StatusRolledBack:
			totals.RolledBack++
		case StatusAlreadyMigrated:
			totals.AlreadyMigrated++
		}
		totals.Findings += len(r.Findings)
		totals.BlockedVerdicts += r.Counts.BlockedVerdicts
		if r.Graph != nil {
			if r.Graph.Preserved {
				totals.GraphsPreserved++
			} else {
				totals.GraphsBroken++
			}
		}
	}

	now := s.now()
	return &Report{
		GeneratedAt:   now.UTC().Format(time.RFC3339Nano),
		Toolchain:     Toolchain(),
		Module:        ModulePath,
		MockModel:     MockModel(),
		LegacyClients: LegacyClients(),
		Totals:        totals,
		State: ReportState{
			GeneratedAt:    now.Format(time.RFC3339Nano),
			DataDir:        s.Store.Label,
			Judge:          JudgeName,
			Sessions:       sessions,
			Records:        records,
			RollbackPoints: points,
			Snapshots:      snapshots,
		},
	}, nil
}
