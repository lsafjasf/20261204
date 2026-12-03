package audit

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
	"github.com/lsafjasf/20261204/licenseaudit/internal/store"
)

// ExportFormatJSON and ExportFormatCSV are supported export formats.
const (
	ExportFormatJSON = "json"
	ExportFormatCSV  = "csv"
)

// Export renders report into an artifact file and records the export in the
// export ledger with status, processing status and history snapshots.
func (s *Service) Export(report *model.AuditReport, format, actor string) (*model.ExportRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if report == nil {
		report = s.last
	}
	if report == nil {
		return nil, fmt.Errorf("尚无审计报告，请先运行 audit")
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = ExportFormatJSON
	}
	if format != ExportFormatJSON && format != ExportFormatCSV {
		return nil, fmt.Errorf("%w: 不支持的导出格式 %q（json|csv）", store.ErrValidation, format)
	}
	if strings.TrimSpace(actor) == "" {
		actor = "system:export"
	}

	ledger, err := s.st.LoadExports()
	if err != nil {
		return nil, err
	}
	now := s.clock()
	id := nextID("EXP-", exportIDs(ledger.Exports))
	fileName := fmt.Sprintf("license-audit-%s.%s", id, format)
	rec := model.ExportRecord{
		ID:               id,
		Format:           format,
		Scope:            "audit-run:" + report.RunID,
		RunID:            report.RunID,
		FileName:         fileName,
		FilePath:         "exports/" + fileName,
		TotalCitations:   report.Summary.Total,
		Compliant:        report.Summary.Compliant,
		ConflictCount:    report.Summary.Conflict,
		Status:           model.ExportPending,
		ProcessingStatus: model.ExportProcRequested,
		CreatedAt:        now,
		UpdatedAt:        now,
		History:          []model.ExportHistoryEntry{},
	}
	appendExportHistory(&rec, now, actor, "export.requested", "创建审计导出任务",
		"", model.ExportPending, "", model.ExportProcRequested)

	rec.ProcessingStatus = model.ExportProcRendering
	appendExportHistory(&rec, s.clock(), actor, "export.rendering",
		fmt.Sprintf("渲染 %s 审计报告（%d 条引用）", strings.ToUpper(format), report.Summary.Total),
		model.ExportPending, model.ExportPending, model.ExportProcRequested, model.ExportProcRendering)

	data, renderErr := renderExport(report, format)
	if renderErr != nil {
		rec.Status = model.ExportFailed
		rec.ProcessingStatus = model.ExportProcFailed
		rec.UpdatedAt = s.clock()
		appendExportHistory(&rec, rec.UpdatedAt, actor, "export.failed", renderErr.Error(),
			model.ExportPending, model.ExportFailed, model.ExportProcRendering, model.ExportProcFailed)
		ledger.Exports = append(ledger.Exports, rec)
		_ = s.st.SaveExports(ledger)
		return nil, fmt.Errorf("渲染导出: %w", renderErr)
	}

	path, writeErr := s.st.WriteExportArtifact(fileName, data)
	if writeErr != nil {
		rec.Status = model.ExportFailed
		rec.ProcessingStatus = model.ExportProcFailed
		rec.UpdatedAt = s.clock()
		appendExportHistory(&rec, rec.UpdatedAt, actor, "export.failed", writeErr.Error(),
			model.ExportPending, model.ExportFailed, model.ExportProcRendering, model.ExportProcFailed)
		ledger.Exports = append(ledger.Exports, rec)
		_ = s.st.SaveExports(ledger)
		return nil, fmt.Errorf("写入导出文件: %w", writeErr)
	}

	sum := sha256.Sum256(data)
	rec.SHA256 = hex.EncodeToString(sum[:])
	rec.Bytes = int64(len(data))
	rec.FilePath = path
	rec.Status = model.ExportCompleted
	rec.ProcessingStatus = model.ExportProcWritten
	rec.UpdatedAt = s.clock()
	appendExportHistory(&rec, rec.UpdatedAt, actor, "export.written",
		fmt.Sprintf("导出文件已写入 %s（%d 字节，sha256:%s…）", rec.FilePath, rec.Bytes, rec.SHA256[:12]),
		model.ExportPending, model.ExportCompleted, model.ExportProcRendering, model.ExportProcWritten)

	ledger.Exports = append(ledger.Exports, rec)
	ledger.UpdatedAt = rec.UpdatedAt
	if err := s.st.SaveExports(ledger); err != nil {
		return nil, fmt.Errorf("保存导出台账: %w", err)
	}
	return &rec, nil
}

func renderExport(report *model.AuditReport, format string) ([]byte, error) {
	if format == ExportFormatCSV {
		return renderCSV(report)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func renderCSV(report *model.AuditReport) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := []string{
		"run_id", "audit_at", "citation_id", "knowledge_id", "citation_title",
		"source_id", "source_title", "verdict", "violation_kinds", "violation_messages",
		"intended_uses", "region", "license_name", "valid_from", "valid_to", "validity_tz",
		"conflict_id", "license_page_sha256",
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, f := range report.Findings {
		kinds := make([]string, 0, len(f.Violations))
		msgs := make([]string, 0, len(f.Violations))
		for _, v := range f.Violations {
			kinds = append(kinds, string(v.Kind))
			msgs = append(msgs, v.Message)
		}
		pageHash := ""
		if f.LicensePage != nil {
			pageHash = f.LicensePage.SHA256
		}
		row := []string{
			report.RunID, report.AuditAt.Format(time.RFC3339),
			f.Citation.ID, f.Citation.KnowledgeID, f.Citation.Title,
			f.Source.ID, f.Source.Title, f.Verdict,
			strings.Join(kinds, ";"), strings.Join(msgs, " | "),
			strings.Join(codesOfUses(f.Citation.IntendedUses), ";"), f.Citation.Region,
			f.Source.License.Name, f.Source.License.ValidFrom, f.Source.License.ValidTo, f.Source.License.ValidityTZ,
			f.ConflictID, pageHash,
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func codesOfUses(uses []model.Use) []string {
	out := make([]string, 0, len(uses))
	for _, u := range uses {
		out = append(out, string(u))
	}
	return out
}

func appendExportHistory(
	rec *model.ExportRecord,
	at time.Time,
	actor, action, note string,
	fromStatus, toStatus, fromProc, toProc string,
) {
	rec.UpdatedAt = at
	rec.History = append(rec.History, model.ExportHistoryEntry{
		Seq:            len(rec.History) + 1,
		At:             at,
		Actor:          actor,
		Action:         action,
		Note:           note,
		FromStatus:     fromStatus,
		ToStatus:       toStatus,
		FromProcessing: fromProc,
		ToProcessing:   toProc,
		Snapshot:       rec.Snapshot(at),
	})
}

func exportIDs(records []model.ExportRecord) []string {
	ids := make([]string, 0, len(records))
	for _, r := range records {
		ids = append(ids, r.ID)
	}
	return ids
}
