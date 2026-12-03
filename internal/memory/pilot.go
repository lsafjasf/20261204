package memory

// SeedPilotScenario writes the "new-structure pilot period" state that the
// first migration must detect conflicts against: LEG-002 has a session
// scope while the snapshot maps it to user scope; LEG-003 has a revised
// content and an extended validity window; LEG-008 is already cleared.
//
// It is only used by the scripted demo and by tests that want the exact
// golden conflict scenario.
func SeedPilotScenario(s *Service) error {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()

	now := timestamp()
	invoiceSource := SourceRef{
		Kind:     "chat_message",
		Ref:      "msg-1018",
		URL:      "https://mock.local/sessions/sess-old-2026-01/msg-1018",
		Label:    "旧会话 sess-old-2026-01",
		Snapshot: legacySnapshotID,
	}
	travelSource := SourceRef{
		Kind:     "chat_message",
		Ref:      "msg-2207",
		URL:      "https://mock.local/sessions/sess-old-2026-02/msg-2207",
		Label:    "旧会话 sess-old-2026-02",
		Snapshot: legacySnapshotID,
	}

	s.store.state = State{
		Memories: []Memory{
			{
				ID:            "mem_legacy_leg_002",
				Content:       "用户订单 A-8821 的发票抬头为「杭州云栖科技有限公司」，税号 91330100MA27X2K40B。",
				Scope:         Scope{Type: "session", ID: "sess-old-2026-01"},
				ValidFrom:     "2026-01-08T02:15:00Z",
				Sources:       []SourceRef{invoiceSource},
				Tags:          []string{"legacy", "v1"},
				SchemaVersion: 2,
				Status:        "active",
				Origin:        "legacy-migration",
				CreatedAt:     "2026-01-08T02:15:00Z",
				UpdatedAt:     now,
				Revision:      4,
			},
			{
				ID:            "mem_legacy_leg_003",
				Content:       "差旅住宿标准（试点修订版）：每晚不超过 600 元。",
				Scope:         Scope{Type: "user", ID: "u-1002"},
				ValidFrom:     "2026-02-14T06:31:00Z",
				ValidUntil:    "2027-06-30T16:00:00Z",
				Sources:       []SourceRef{travelSource},
				Tags:          []string{"legacy", "v1"},
				SchemaVersion: 2,
				Status:        "active",
				Origin:        "legacy-migration",
				CreatedAt:     "2026-02-14T06:31:00Z",
				UpdatedAt:     now,
				Revision:      3,
			},
		},
		Tombstones: []Tombstone{{
			MemoryID:  "mem_legacy_leg_008",
			DeletedAt: now,
			Reason:    "用户主动清除",
			Source:    "demo-seed",
		}},
		UpdatedAt: now,
	}
	return s.store.writeJSONAtomic(s.store.path(stateFile), s.store.state)
}
