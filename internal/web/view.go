package web

import (
	"log"
	"net/http"
	"runtime"
	"strings"
	"time"

	"handover/internal/domain"
	"handover/internal/store"
)

// ServiceInfo identifies the running service in diagnostics.
type ServiceInfo struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	GoVersion  string `json:"goVersion"`
	Module     string `json:"module"`
	MockSource string `json:"mockSource"`
}

// Diagnostics is the retained diagnostic payload for the handover page result.
type Diagnostics struct {
	GeneratedAt      time.Time        `json:"generatedAt"`
	Service          ServiceInfo      `json:"service"`
	DataDir          string           `json:"dataDir"`
	ArtifactDir      string           `json:"artifactDir"`
	CollectionCounts map[string]int   `json:"collectionCounts"`
	JSONFiles        []store.FileInfo `json:"jsonFiles"`
	AuditEvents      int              `json:"auditEvents"`
	Persistence      []string         `json:"persistence"`
	Notes            []string         `json:"notes"`
}

// PageActions tells the template/JS which lifecycle actions are available.
type PageActions struct {
	ReadOnly        bool `json:"readOnly"`
	CanSeal         bool `json:"canSeal"`
	CanConfirm      bool `json:"canConfirm"`
	NeedsVersionAck bool `json:"needsVersionAck"`
	CanRestore      bool `json:"canRestore"`
	Restored        bool `json:"restored"`
}

// PageView is the complete handover page view model. It is serialized to
// artifacts/handover-page.json and rendered by the HTML template.
type PageView struct {
	Kind           string                            `json:"kind"`
	Schema         string                            `json:"schema"`
	GeneratedAt    time.Time                         `json:"generatedAt"`
	Diagnostics    Diagnostics                       `json:"diagnostics"`
	VersionDiff    *domain.DiffReport                `json:"versionDiff"`
	ReceiverGrants []string                          `json:"receiverGrants"`
	Session        *domain.Session                   `json:"session"`
	Package        *domain.HandoverPackage           `json:"package"`
	Confirmation   *domain.Confirmation              `json:"confirmation"`
	Restore        *domain.RestoreReport             `json:"restore"`
	Actions        PageActions                       `json:"actions"`
	DecisionByKey  map[string]domain.RestoreDecision `json:"decisionByKey"`
	Snapshot       bool                              `json:"snapshot,omitempty"`
}

// IndexView feeds the console landing page.
type IndexView struct {
	GeneratedAt time.Time        `json:"generatedAt"`
	Diagnostics Diagnostics      `json:"diagnostics"`
	Sessions    []domain.Session `json:"sessions"`
	PackageRows []PackageRow     `json:"packageRows"`
	ArtifactDir string           `json:"artifactDir"`
	ResultFiles []string         `json:"resultFiles"`
}

// PackageRow pairs a package with its allowlist verdict counts for the index.
type PackageRow struct {
	Package domain.HandoverPackage `json:"package"`
	Allowed int                    `json:"allowed"`
	Denied  int                    `json:"denied"`
}

func (app *Application) buildDiagnostics() Diagnostics {
	counts := app.svc.CollectionCounts()
	return Diagnostics{
		GeneratedAt: time.Now().UTC(),
		Service: ServiceInfo{
			Name:       "cross-session-handover",
			Version:    ServiceVersion,
			GoVersion:  runtime.Version(),
			Module:     "handover",
			MockSource: "local-mock/version-catalog-v1",
		},
		DataDir:          app.svc.Store().Dir(),
		ArtifactDir:      app.artifactDir,
		CollectionCounts: counts,
		JSONFiles:        app.svc.Store().Manifest(),
		AuditEvents:      counts[store.ColAudit],
		Persistence: []string{
			"data/goals.json —— 目标留存",
			"data/memories.json —— 记忆留存",
			"data/checkpoints.json —— 检查点留存",
			"data/contexts.json / permissions.json / packages.json / confirmations.json / restores.json / audit.json",
		},
		Notes: []string{
			"模型与工具版本差异全部来自本地 mock，无网络调用。",
			"交接封存后旧会话进入只读，所有写入返回 409 并记审计。",
			"接收方必须显式重新确认；存在版本变化时还需勾选版本差异确认。",
			"恢复仅物化策略允许且接收方授权覆盖的数据，其余条目隔离留痕。",
		},
	}
}

// BuildPageView assembles the handover page model for one package.
func (app *Application) BuildPageView(packageID string) (*PageView, error) {
	pkg, err := app.svc.GetPackage(packageID)
	if err != nil {
		return nil, err
	}
	session, err := app.svc.GetSession(pkg.SessionID)
	if err != nil {
		return nil, err
	}
	report, err := app.svc.VersionReport(packageID)
	if err != nil {
		return nil, err
	}
	confirmation := app.svc.LatestConfirmation(packageID)
	restore := app.svc.LatestRestore(packageID)

	actions := PageActions{
		ReadOnly:        session.Status == domain.SessionReadOnly,
		CanSeal:         pkg.Status == domain.PackageDraft,
		CanConfirm:      pkg.Status == domain.PackageSealed || pkg.Status == domain.PackageConfirmed,
		NeedsVersionAck: report.Changed,
		Restored:        pkg.Status == domain.PackageRestored,
	}
	actions.CanRestore = pkg.Status == domain.PackageConfirmed &&
		confirmation != nil && confirmation.VersionFingerprint == report.Fingerprint

	decisionByKey := make(map[string]domain.RestoreDecision, len(pkg.Decisions))
	for _, d := range pkg.Decisions {
		decisionByKey[d.ItemKind+":"+d.ItemID] = d
	}

	return &PageView{
		Kind:           "handover-page-view",
		Schema:         "handover-page/v1",
		GeneratedAt:    time.Now().UTC(),
		Diagnostics:    app.buildDiagnostics(),
		VersionDiff:    report,
		ReceiverGrants: app.svc.Mock().Grants(),
		Session:        session,
		Package:        pkg,
		Confirmation:   confirmation,
		Restore:        restore,
		Actions:        actions,
		DecisionByKey:  decisionByKey,
	}, nil
}

func (app *Application) render(w http.ResponseWriter, templateName string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := app.tmpl.pages.ExecuteTemplate(w, templateName, data); err != nil {
		log.Printf("web: render %s: %v", templateName, err)
	}
}

func (app *Application) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	view := IndexView{
		GeneratedAt: time.Now().UTC(),
		Diagnostics: app.buildDiagnostics(),
		Sessions:    app.svc.ListSessions(),
		ArtifactDir: app.artifactDir,
		ResultFiles: []string{"handover-page.json", "handover-page.html"},
	}
	for _, pkg := range app.svc.ListPackages() {
		row := PackageRow{Package: pkg}
		for _, d := range pkg.Decisions {
			if d.Allowed {
				row.Allowed++
			} else {
				row.Denied++
			}
		}
		view.PackageRows = append(view.PackageRows, row)
	}
	app.render(w, "index.html", view)
}

func (app *Application) handleHandoverPage(w http.ResponseWriter, r *http.Request) {
	view, err := app.BuildPageView(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	app.render(w, "handover.html", view)
}

func (app *Application) handleExportHTML(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSuffix(r.PathValue("id"), ".html")
	view, err := app.BuildPageView(id)
	if err != nil {
		writeError(w, err)
		return
	}
	view.Snapshot = true
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", "inline; filename=\"handover-page-"+view.Package.ID+".html\"")
	if err := app.tmpl.pages.ExecuteTemplate(w, "handover.html", view); err != nil {
		log.Printf("web: export html: %v", err)
	}
}

func (app *Application) handlePageView(w http.ResponseWriter, r *http.Request) {
	view, err := app.BuildPageView(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (app *Application) handleDiagnostics(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, app.buildDiagnostics())
}

func (app *Application) handleAudit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"events": app.svc.ListAudit(r.URL.Query().Get("packageId"))})
}
