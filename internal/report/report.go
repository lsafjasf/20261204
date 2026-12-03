// Package report serializes compatibility results (JSON/Markdown) and renders
// the migration HTML page strictly from result data via html/template.
package report

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/lsafjasf/20261204/contractgate/internal/compat"
)

// RunStep is one timeline event shown on the migration page.
type RunStep struct {
	Seq           int    `json:"seq"`
	At            string `json:"at"`
	Phase         string `json:"phase"`
	Message       string `json:"message"`
	OK            bool   `json:"ok"`
	Detail        string `json:"detail,omitempty"`
	FlightID      string `json:"flight_id,omitempty"`
	BoundVersion  string `json:"bound_version,omitempty"`
	ActiveVersion string `json:"active_version,omitempty"`
}

// RollbackView records a migration-failure rollback drill/run.
type RollbackView struct {
	Occurred       bool      `json:"occurred"`
	Scenario       string    `json:"scenario"`
	Reason         string    `json:"reason"`
	At             time.Time `json:"at"`
	RestoredActive string    `json:"restored_active"`
	Steps          []RunStep `json:"steps"`
}

// MigrationView is the result of one migration scenario (success or rollback).
type MigrationView struct {
	Scenario       string        `json:"scenario"`
	Status         string        `json:"status"` // succeeded | rolled_back | failed
	ActiveContract string        `json:"active_contract"`
	StartedAt      time.Time     `json:"started_at"`
	FinishedAt     time.Time     `json:"finished_at"`
	Steps          []RunStep     `json:"steps"`
	FlightEvents   []RunStep     `json:"flight_events,omitempty"`
	FlightSummary  string        `json:"flight_summary,omitempty"`
	Rollback       *RollbackView `json:"rollback,omitempty"`
	StateFile      string        `json:"state_file,omitempty"`
}

// PageData is the single input for the migration page template.
type PageData struct {
	Title       string
	GeneratedAt time.Time
	Toolchain   string
	ActiveNow   string
	Report      *compat.Report
	Success     *MigrationView
	Rollback    *MigrationView
}

// WriteJSON atomically writes indented JSON.
func WriteJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal json %s: %w", path, err)
	}
	b = append(b, '\n')
	return atomicWrite(path, b, 0o644)
}

// WriteBytes atomically writes raw bytes.
func WriteBytes(path string, b []byte, perm os.FileMode) error {
	return atomicWrite(path, b, perm)
}

func atomicWrite(path string, b []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("mkdir for %s: %w", path, err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, perm); err != nil {
		return fmt.Errorf("write temp %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename %s -> %s: %w", tmp, path, err)
	}
	return nil
}

// VersionsPath is the canonical legacy-versions JSON file name.
const VersionsPath = "compat-versions.json"

// ReportJSONPath / MarkdownPath / PagePath are the standard deliverables.
const (
	ReportJSONPath    = "compat-report.json"
	MarkdownPath      = "compat-report.md"
	PagePath          = "migration.html"
	StatePath         = "migration-state.json"
	RollbackStatePath = "migration-state-rollback.json"
	DemoResultPath    = "demo-result.json"
)
