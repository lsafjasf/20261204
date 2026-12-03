package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	// PageResultFile is the JSON data result that retains the handover page
	// view model together with diagnostics.
	PageResultFile = "handover-page.json"
	// PageSnapshotFile is the standalone static HTML snapshot of the page.
	PageSnapshotFile = "handover-page.html"
)

// ExportResult describes the files written into the diagnostic result dir.
type ExportResult struct {
	OK          bool      `json:"ok"`
	Dir         string    `json:"dir"`
	PackageID   string    `json:"packageId"`
	JSONPath    string    `json:"jsonPath"`
	HTMLPath    string    `json:"htmlPath"`
	GeneratedAt time.Time `json:"generatedAt"`
	View        *PageView `json:"view,omitempty"`
}

// ExportHandoverPage writes the handover page data result (JSON with
// diagnostics) and a self-contained HTML snapshot into the artifact dir.
func (app *Application) ExportHandoverPage(packageID string) (*ExportResult, error) {
	if app.artifactDir == "" {
		return nil, errors.New("export: artifact directory is not configured")
	}
	view, err := app.BuildPageView(packageID)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(app.artifactDir, 0o755); err != nil {
		return nil, fmt.Errorf("export: create artifact dir: %w", err)
	}

	envelope := map[string]any{
		"kind":        "handover-page-data-result",
		"schema":      "handover-page/v1",
		"requirement": "交接页放在保留诊断信息的数据结果",
		"generatedAt": view.GeneratedAt,
		"diagnostics": view.Diagnostics,
		"page":        view,
	}
	if err := writeJSONAtomic(filepath.Join(app.artifactDir, PageResultFile), envelope); err != nil {
		return nil, err
	}

	snapshot := *view
	snapshot.Snapshot = true
	var buf bytes.Buffer
	if err := app.tmpl.pages.ExecuteTemplate(&buf, "handover.html", &snapshot); err != nil {
		return nil, fmt.Errorf("export: render snapshot: %w", err)
	}
	htmlPath := filepath.Join(app.artifactDir, PageSnapshotFile)
	if err := os.WriteFile(htmlPath, buf.Bytes(), 0o644); err != nil {
		return nil, fmt.Errorf("export: write html snapshot: %w", err)
	}

	return &ExportResult{
		OK: true, Dir: app.artifactDir, PackageID: packageID,
		JSONPath: filepath.Join(app.artifactDir, PageResultFile),
		HTMLPath: htmlPath, GeneratedAt: time.Now().UTC(), View: view,
	}, nil
}

// ExportLatest exports the most recently created package page.
func (app *Application) ExportLatest() (*ExportResult, error) {
	pkgs := app.svc.ListPackages()
	if len(pkgs) == 0 {
		return nil, errors.New("export: no handover packages yet")
	}
	return app.ExportHandoverPage(pkgs[len(pkgs)-1].ID)
}

// maybeExportAfterChange refreshes the diagnostic result; failures are logged
// by the caller but never break the state transition.
func (app *Application) maybeExportAfterChange(packageID string) {
	if _, err := app.ExportHandoverPage(packageID); err != nil {
		app.logExportError(err)
	}
}

func (app *Application) logExportError(err error) {
	fmt.Fprintf(os.Stderr, "web: export handover page failed: %v\n", err)
}

func writeJSONAtomic(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("export: encode %s: %w", path, err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".export-*.tmp")
	if err != nil {
		return fmt.Errorf("export: temp %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("export: write %s: %w", path, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("export: sync %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("export: close %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("export: rename %s: %w", path, err)
	}
	return nil
}
