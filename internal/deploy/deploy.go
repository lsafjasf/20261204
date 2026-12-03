// Package deploy orchestrates the publish/rollback workflow: validate the
// checklist against the registry, replay local mocks for the pre-publish
// simulation, block on any inconsistency, and persist an auditable receipt.
package deploy

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"time"

	"promptdeploy/internal/manifest"
	"promptdeploy/internal/replay"
	"promptdeploy/internal/store"
)

// Receipt is the immutable record handed back for every publish/rollback.
type Receipt struct {
	ReceiptID    string         `json:"receiptId"`
	Action       string         `json:"action"`
	Status       string         `json:"status"` // success | blocked
	ManifestID   string         `json:"manifestId"`
	ManifestName string         `json:"manifestName"`
	Version      string         `json:"version"`
	Owners       []string       `json:"owners"`
	Operator     string         `json:"operator"`
	SimReport    *replay.Report `json:"simulation,omitempty"`
	BlockReasons []string       `json:"blockReasons,omitempty"`
	IssuedAt     time.Time      `json:"issuedAt"`
	ManifestHash string         `json:"manifestFileHash"`
}

// Service wires together the registry, mock replay and JSON storage.
type Service struct {
	Registry    *manifest.Registry
	BaseDir     string
	Store       *store.Store
	DefaultTape string
}

// NewService loads the registry and opens the history store.
func NewService(registryPath, baseDir, storeRoot, defaultTape string) (*Service, error) {
	registry, err := manifest.LoadRegistry(registryPath)
	if err != nil {
		return nil, err
	}
	historyStore, err := store.Open(storeRoot)
	if err != nil {
		return nil, err
	}
	return &Service{
		Registry:    registry,
		BaseDir:     baseDir,
		Store:       historyStore,
		DefaultTape: defaultTape,
	}, nil
}

// Result is returned to callers (CLI, web) after a deployment attempt.
type Result struct {
	Allowed bool
	Receipt *Receipt
	Record  store.Record
}

// Publish runs the full gate. Inconsistent manifests or failed mock
// simulations are blocked and never reach a successful status.
func (s *Service) Publish(m *manifest.Manifest, manifestPath, tapePath, operator string) (*Result, error) {
	return s.run("publish", m, manifestPath, tapePath, operator, nil)
}

// Rollback re-runs the same checklist version. It additionally requires that
// the exact manifest content was successfully deployed before, so rollback
// always targets a known-good version rather than arbitrary content.
func (s *Service) Rollback(m *manifest.Manifest, manifestPath, tapePath, operator string) (*Result, error) {
	manifestID, err := m.ComputeID()
	if err != nil {
		return nil, err
	}
	prior, err := s.Store.RecordsByManifest(manifestID)
	if err != nil {
		return nil, err
	}
	hasSuccess := false
	for _, record := range prior {
		if record.Status == "success" {
			hasSuccess = true
			break
		}
	}
	if !hasSuccess {
		return s.run("rollback", m, manifestPath, tapePath, operator, []string{
			"no prior successful deployment found for manifest " + manifestID + "; rollback target must be a previously released checklist version"})
	}
	return s.run("rollback", m, manifestPath, tapePath, operator, nil)
}

func (s *Service) run(action string, m *manifest.Manifest, manifestPath, tapePath, operator string, extraReasons []string) (*Result, error) {
	manifestID, err := m.ComputeID()
	if err != nil {
		return nil, err
	}
	receipt := &Receipt{
		ReceiptID:    newReceiptID(action, manifestID),
		Action:       action,
		ManifestID:   manifestID,
		ManifestName: m.Metadata.Name,
		Version:      m.Metadata.Version,
		Owners:       append([]string(nil), m.Metadata.Owners...),
		Operator:     operator,
		IssuedAt:     time.Now().UTC(),
	}
	if manifestPath != "" {
		if hash, err := hashFile(manifestPath); err == nil {
			receipt.ManifestHash = hash
		}
	}

	blockReasons := append([]string(nil), extraReasons...)
	if err := m.Validate(s.Registry, s.BaseDir); err != nil {
		if validationErr, ok := err.(*manifest.ValidationError); ok {
			for _, issue := range validationErr.Issues {
				blockReasons = append(blockReasons, issue.Error())
			}
		} else {
			blockReasons = append(blockReasons, err.Error())
		}
	}

	tape, tapeErr := replay.LoadTape(tapePath)
	if tapeErr != nil {
		blockReasons = append(blockReasons, tapeErr.Error())
	} else {
		report, err := replay.Run(tape, m)
		if err != nil {
			return nil, err
		}
		receipt.SimReport = report
		if !report.AllPassed {
			blockReasons = append(blockReasons, report.Failures...)
			for _, metric := range report.Metrics {
				if !metric.Pass {
					blockReasons = append(blockReasons,
						fmt.Sprintf("metric %s failed: %s", metric.Metric, metric.Reason))
				}
			}
		}
	}

	record := store.Record{
		ManifestID:   manifestID,
		ManifestPath: manifestPath,
		Name:         m.Metadata.Name,
		Version:      m.Metadata.Version,
		Action:       action,
		Operator:     operator,
		CreatedAt:    receipt.IssuedAt,
	}

	if len(blockReasons) > 0 {
		receipt.Status = "blocked"
		receipt.BlockReasons = blockReasons
		record.Status = "blocked"
		record.Reason = joinReasons(blockReasons)
	} else {
		receipt.Status = "success"
		record.Status = "success"
	}

	if _, err := s.Store.AppendRecord(record); err != nil {
		return nil, err
	}
	receiptPath, err := s.Store.SaveReceipt(receipt.ReceiptID, receipt)
	if err != nil {
		return nil, err
	}
	record.ReceiptPath = receiptPath

	return &Result{
		Allowed: receipt.Status == "success",
		Receipt: receipt,
		Record:  record,
	}, nil
}

func newReceiptID(action, manifestID string) string {
	sum := sha256.Sum256([]byte(action + ":" + manifestID + ":" + time.Now().UTC().Format(time.RFC3339Nano)))
	return "rcp-" + hex.EncodeToString(sum[:12])
}

func hashFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func joinReasons(reasons []string) string {
	out := ""
	for i, reason := range reasons {
		if i > 0 {
			out += "; "
		}
		out += reason
	}
	return out
}
