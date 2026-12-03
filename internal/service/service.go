// Package service orchestrates health checks, the difference ledger, the
// rebuild plan, item-by-item repair and the validated index switch. It is
// shared by the CLI and the HTTP health page.
package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lsafjasf/20261204/indexhealth/internal/health"
	"github.com/lsafjasf/20261204/indexhealth/internal/mock"
	"github.com/lsafjasf/20261204/indexhealth/internal/model"
	"github.com/lsafjasf/20261204/indexhealth/internal/plan"
	"github.com/lsafjasf/20261204/indexhealth/internal/repair"
	"github.com/lsafjasf/20261204/indexhealth/internal/store"
)

// ErrGateFailed signals that the pre-switch validation gate rejected switch.
var ErrGateFailed = errors.New("switch gate failed: doc count / segment count / content hash not aligned")

// Service wires all components to a workspace + reports directory.
type Service struct {
	Root       string
	ReportsDir string
	Store      *store.Store
	Mock       *mock.Client
	Checker    *health.Checker
	Executor   *repair.Executor

	diffPath    string
	planPath    string
	healthPath  string
	gatePath    string
	receiptPath string
	logPath     string

	mu      sync.Mutex // serializes repair/switch mutations
	checkMu sync.Mutex // serializes ledger merge + report writes
}

// New creates a Service. mockURL is the base URL of the local content mock.
func New(root, reportsDir, mockURL string) *Service {
	st := store.New(root)
	mc := mock.NewClient(mockURL)
	return &Service{
		Root:       root,
		ReportsDir: reportsDir,
		Store:      st,
		Mock:       mc,
		Checker:    health.New(st, mc),
		Executor:   repair.New(st),

		diffPath:    filepath.Join(reportsDir, "differences.json"),
		planPath:    filepath.Join(reportsDir, "rebuild-plan.json"),
		healthPath:  filepath.Join(reportsDir, "health-report.json"),
		gatePath:    filepath.Join(reportsDir, "gate-report.json"),
		receiptPath: filepath.Join(reportsDir, "switch-receipt.json"),
		logPath:     filepath.Join(reportsDir, "repair-log.jsonl"),
	}
}

// Paths exposes report locations for CLI output.
func (s *Service) DifferencesPath() string { return s.diffPath }
func (s *Service) PlanPath() string        { return s.planPath }
func (s *Service) HealthPath() string      { return s.healthPath }
func (s *Service) GatePath() string        { return s.gatePath }
func (s *Service) ReceiptPath() string     { return s.receiptPath }

// Check runs the health check, merges findings into the persistent ledger
// and writes differences.json + health-report.json.
func (s *Service) Check(ctx context.Context) (*model.HealthReport, error) {
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	report, err := s.Checker.Run(ctx)
	if err != nil {
		return nil, err
	}
	old := s.LoadLedger()
	ledger := s.mergeLedger(report, old)
	if err := store.WriteJSONAtomic(s.diffPath, ledger); err != nil {
		return nil, err
	}
	idByKey := map[string]string{}
	open := []model.Diff{}
	for _, d := range ledger.Diffs {
		if d.Status == model.DiffOpen {
			idByKey[d.Key] = d.ID
			open = append(open, d)
		}
	}
	for i := range report.Diffs {
		report.Diffs[i].ID = idByKey[report.Diffs[i].Key]
	}
	report.Summary = summarize(open)
	if err := store.WriteJSONAtomic(s.healthPath, report); err != nil {
		return nil, err
	}
	return report, nil
}

// Plan runs a check and (re)writes rebuild-plan.json from the ledger.
func (s *Service) Plan(ctx context.Context) (*model.RebuildPlan, error) {
	report, err := s.Check(ctx)
	if err != nil {
		return nil, err
	}
	ledger := s.LoadLedger()
	active, _ := s.Store.LoadActive()
	switched := active != nil && active.Validated
	p := plan.Build(ledger, report.Gate != nil && report.Gate.OK, switched)
	if err := store.WriteJSONAtomic(s.planPath, p); err != nil {
		return nil, err
	}
	return p, nil
}

// Validate runs the gate and persists gate-report.json.
func (s *Service) Validate(ctx context.Context) (*model.GateResult, error) {
	report, err := s.Checker.Run(ctx)
	if err != nil {
		return nil, err
	}
	if err := store.WriteJSONAtomic(s.gatePath, report.Gate); err != nil {
		return nil, err
	}
	return report.Gate, nil
}

// Switch validates the gate and atomically flips the active pointer only
// when every criterion passes.
func (s *Service) Switch(ctx context.Context) (*model.SwitchReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	report, err := s.Checker.Run(ctx)
	if err != nil {
		return nil, err
	}
	gate := report.Gate
	previous, _ := s.Store.LoadActive()
	now := time.Now().UTC()
	receipt := &model.SwitchReceipt{
		SwitchedAt: now, Root: s.Root, Previous: previous, Gate: gate, Switched: false,
	}
	if !gate.OK {
		receipt.Message = "切换被拒绝：文档数、片段数、内容哈希闸门未全部通过"
		_ = store.WriteJSONAtomic(s.receiptPath, receipt)
		return receipt, ErrGateFailed
	}
	man, err := s.Store.LoadManifest()
	if err != nil {
		return nil, err
	}
	current := &model.ActivePointer{
		ActiveIndex: "index/manifest.json",
		IndexID:     man.IndexID,
		Generation:  man.Generation,
		Validated:   true,
		UpdatedAt:   now,
		SwitchedAt:  &now,
		Gate:        gate,
	}
	if previous != nil {
		current.Previous = previous.ActiveIndex
	}
	if err := s.Store.SaveActive(current); err != nil {
		return nil, err
	}
	receipt.Current = current
	receipt.Switched = true
	receipt.Message = "文档数/片段数/内容哈希校验通过，活动索引已原子切换"
	if err := store.WriteJSONAtomic(s.receiptPath, receipt); err != nil {
		return nil, err
	}
	_, _ = s.Plan(ctx)
	return receipt, nil
}

// RepairOutcome describes one item repair.
type RepairOutcome struct {
	DiffID   string             `json:"diff_id"`
	Key      string             `json:"key"`
	Action   string             `json:"action"`
	Note     string             `json:"note"`
	Resolved bool               `json:"resolved"`
	Plan     *model.RebuildPlan `json:"plan,omitempty"`
}

// RepairDiff fixes one ledger item by stable D-id, then re-checks and
// refreshes the ledger and plan.
func (s *Service) RepairDiff(ctx context.Context, id string) (*RepairOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ledger := s.LoadLedger()
	target := findDiff(ledger, id)
	if target == nil {
		return nil, fmt.Errorf("差异 %s 不存在于 %s", id, s.diffPath)
	}
	if target.Status == model.DiffFixed {
		p, _ := s.Plan(ctx)
		return &RepairOutcome{DiffID: id, Key: target.Key, Action: target.FixAction, Note: "该差异已修复，无需重复操作", Resolved: true, Plan: p}, nil
	}
	note, err := s.Executor.Fix(ctx, *target)
	s.appendLog(model.RepairRecord{At: time.Now().UTC(), DiffID: target.ID, Key: target.Key, Action: target.FixAction, OK: err == nil, Note: note})
	if err != nil {
		return nil, fmt.Errorf("修复 %s 失败: %w", id, err)
	}
	if _, err := s.Check(ctx); err != nil {
		return nil, err
	}
	updated := findDiff(s.LoadLedger(), id)
	resolved := updated != nil && updated.Status == model.DiffFixed
	p, err := s.Plan(ctx)
	if err != nil {
		return nil, err
	}
	return &RepairOutcome{DiffID: id, Key: target.Key, Action: target.FixAction, Note: note, Resolved: resolved, Plan: p}, nil
}

// RepairAllOutcome summarizes a bulk item-by-item repair pass.
type RepairAllOutcome struct {
	Executed int                  `json:"executed"`
	Resolved int                  `json:"resolved"`
	Records  []model.RepairRecord `json:"records"`
	Plan     *model.RebuildPlan   `json:"plan"`
}

// RepairAll fixes every open diff in canonical plan order.
func (s *Service) RepairAll(ctx context.Context) (*RepairAllOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	before := s.LoadLedger()
	open := openDiffsOrdered(before)
	beforeOpenKeys := map[string]struct{}{}
	for _, d := range open {
		beforeOpenKeys[d.Key] = struct{}{}
	}
	out := &RepairAllOutcome{Records: []model.RepairRecord{}}
	for _, d := range open {
		note, err := s.Executor.Fix(ctx, d)
		rec := model.RepairRecord{At: time.Now().UTC(), DiffID: d.ID, Key: d.Key, Action: d.FixAction, OK: err == nil, Note: note}
		if err != nil {
			rec.Note = err.Error()
		}
		s.appendLog(rec)
		out.Records = append(out.Records, rec)
		out.Executed++
	}
	if _, err := s.Check(ctx); err != nil {
		return nil, err
	}
	after := s.LoadLedger()
	for _, d := range after.Diffs {
		if _, wasOpen := beforeOpenKeys[d.Key]; wasOpen && d.Status == model.DiffFixed {
			out.Resolved++
		}
	}
	p, err := s.Plan(ctx)
	if err != nil {
		return nil, err
	}
	out.Plan = p
	return out, nil
}

// ApplyPlan executes the pending repair steps recorded in rebuild-plan.json.
func (s *Service) ApplyPlan(ctx context.Context) (*RepairAllOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p := s.LoadPlan()
	if p == nil {
		pp, err := s.Plan(ctx)
		if err != nil {
			return nil, err
		}
		p = pp
	}
	out := &RepairAllOutcome{Records: []model.RepairRecord{}}
	ledger := s.LoadLedger()
	for _, step := range p.Steps {
		if step.Action == "validate_gate" || step.Action == "switch_active" {
			continue
		}
		if step.Status == model.DiffFixed {
			continue
		}
		for _, id := range step.DiffIDs {
			d := findDiff(ledger, id)
			if d == nil || d.Status == model.DiffFixed {
				continue
			}
			note, err := s.Executor.Fix(ctx, *d)
			rec := model.RepairRecord{At: time.Now().UTC(), DiffID: d.ID, Key: d.Key, Action: d.FixAction, OK: err == nil, Note: note}
			if err != nil {
				rec.Note = err.Error()
			}
			s.appendLog(rec)
			out.Records = append(out.Records, rec)
			out.Executed++
		}
	}
	if _, err := s.Check(ctx); err != nil {
		return nil, err
	}
	after := s.LoadLedger()
	for _, d := range after.Diffs {
		if d.Status == model.DiffFixed {
			out.Resolved++
		}
	}
	pp, err := s.Plan(ctx)
	if err != nil {
		return nil, err
	}
	out.Plan = pp
	return out, nil
}

// LoadLedger reads differences.json; a missing file yields an empty ledger.
func (s *Service) LoadLedger() *model.DifferencesFile {
	var ledger model.DifferencesFile
	if err := store.ReadJSON(s.diffPath, &ledger); err != nil {
		return &model.DifferencesFile{Root: s.Root, Diffs: []model.Diff{}}
	}
	if ledger.Diffs == nil {
		ledger.Diffs = []model.Diff{}
	}
	return &ledger
}

// LoadPlan reads rebuild-plan.json; nil when absent.
func (s *Service) LoadPlan() *model.RebuildPlan {
	var p model.RebuildPlan
	if err := store.ReadJSON(s.planPath, &p); err != nil {
		return nil
	}
	return &p
}

// LoadHealth reads the latest health-report.json; nil when absent.
func (s *Service) LoadHealth() *model.HealthReport {
	var r model.HealthReport
	if err := store.ReadJSON(s.healthPath, &r); err != nil {
		return nil
	}
	return &r
}

// LoadReceipt reads switch-receipt.json; nil when absent.
func (s *Service) LoadReceipt() *model.SwitchReceipt {
	var r model.SwitchReceipt
	if err := store.ReadJSON(s.receiptPath, &r); err != nil {
		return nil
	}
	return &r
}

func (s *Service) mergeLedger(report *model.HealthReport, old *model.DifferencesFile) *model.DifferencesFile {
	now := time.Now().UTC()
	oldByKey := map[string]model.Diff{}
	maxSeq := 0
	for _, d := range old.Diffs {
		oldByKey[d.Key] = d
		if n, err := strconv.Atoi(strings.TrimPrefix(d.ID, "D-")); err == nil && n > maxSeq {
			maxSeq = n
		}
	}
	currentKeys := map[string]bool{}
	ledger := &model.DifferencesFile{GeneratedAt: now, Root: s.Root, Diffs: []model.Diff{}}
	for _, f := range report.Diffs {
		currentKeys[f.Key] = true
		d := f
		if prev, ok := oldByKey[f.Key]; ok {
			d.ID = prev.ID
			d.DetectedAt = prev.DetectedAt
			d.Status = model.DiffOpen
			d.FixedAt = nil
			d.FixNote = ""
		} else {
			maxSeq++
			d.ID = fmt.Sprintf("D-%03d", maxSeq)
			d.DetectedAt = now
			d.Status = model.DiffOpen
		}
		ledger.Diffs = append(ledger.Diffs, d)
	}
	for _, prev := range old.Diffs {
		if currentKeys[prev.Key] {
			continue
		}
		if prev.Status == model.DiffOpen {
			fixed := prev
			fixed.Status = model.DiffFixed
			t := now
			fixed.FixedAt = &t
			if fixed.FixNote == "" {
				fixed.FixNote = "复核通过：重新检查后该差异已消除"
			}
			ledger.Diffs = append(ledger.Diffs, fixed)
		} else {
			ledger.Diffs = append(ledger.Diffs, prev)
		}
	}
	sort.SliceStable(ledger.Diffs, func(i, j int) bool { return ledger.Diffs[i].ID < ledger.Diffs[j].ID })
	ledger.Summary = summarize(ledger.Diffs)
	return ledger
}

func summarize(diffs []model.Diff) model.DiffSummary {
	sum := model.DiffSummary{Total: len(diffs), ByKind: map[string]int{}}
	for _, d := range diffs {
		switch d.Status {
		case model.DiffOpen:
			sum.Open++
			sum.ByKind[string(d.Kind)]++
		case model.DiffFixed:
			sum.Fixed++
		}
	}
	return sum
}

func findDiff(ledger *model.DifferencesFile, id string) *model.Diff {
	for i := range ledger.Diffs {
		if ledger.Diffs[i].ID == id {
			return &ledger.Diffs[i]
		}
	}
	return nil
}

func openDiffsOrdered(ledger *model.DifferencesFile) []model.Diff {
	open := []model.Diff{}
	for _, d := range ledger.Diffs {
		if d.Status == model.DiffOpen {
			open = append(open, d)
		}
	}
	sort.SliceStable(open, func(i, j int) bool {
		ri, rj := plan.KindOrder(open[i].Kind), plan.KindOrder(open[j].Kind)
		if ri != rj {
			return ri < rj
		}
		return open[i].ID < open[j].ID
	})
	return open
}

func (s *Service) appendLog(rec model.RepairRecord) {
	if err := os.MkdirAll(s.ReportsDir, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(s.logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	data, _ := json.Marshal(rec)
	_, _ = w.Write(append(data, '\n'))
	_ = w.Flush()
}
