package web

import (
	"net/http"

	"handover/internal/domain"
	"handover/internal/handover"
)

type createSessionRequest struct {
	Title string `json:"title"`
}

func (app *Application) handleListSessions(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"sessions": app.svc.ListSessions()})
}

func (app *Application) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	actor := principalFromHeaders(r)
	var req createSessionRequest
	if r.Body != nil {
		_ = decodeBody(r, &req)
	}
	session, err := app.svc.CreateSession(actor, req.Title)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, session)
}

func (app *Application) handleGetSession(w http.ResponseWriter, r *http.Request) {
	session, err := app.svc.GetSession(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, session)
}

func (app *Application) handleAddGoal(w http.ResponseWriter, r *http.Request) {
	actor := principalFromHeaders(r)
	var goal domain.Goal
	if err := decodeBody(r, &goal); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	saved, err := app.svc.AddGoal(actor, r.PathValue("id"), goal)
	if err != nil {
		writeError(w, err)
		return
	}
	app.maybeExportAfterChangeForSession(r.PathValue("id"))
	writeJSON(w, http.StatusCreated, saved)
}

func (app *Application) handleAddContext(w http.ResponseWriter, r *http.Request) {
	actor := principalFromHeaders(r)
	var item domain.ContextItem
	if err := decodeBody(r, &item); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	saved, err := app.svc.AddContext(actor, r.PathValue("id"), item)
	if err != nil {
		writeError(w, err)
		return
	}
	app.maybeExportAfterChangeForSession(r.PathValue("id"))
	writeJSON(w, http.StatusCreated, saved)
}

func (app *Application) handleAddMemory(w http.ResponseWriter, r *http.Request) {
	actor := principalFromHeaders(r)
	var mem domain.Memory
	if err := decodeBody(r, &mem); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	saved, err := app.svc.AddMemory(actor, r.PathValue("id"), mem)
	if err != nil {
		writeError(w, err)
		return
	}
	app.maybeExportAfterChangeForSession(r.PathValue("id"))
	writeJSON(w, http.StatusCreated, saved)
}

func (app *Application) handleAddCheckpoint(w http.ResponseWriter, r *http.Request) {
	actor := principalFromHeaders(r)
	var cp domain.Checkpoint
	if err := decodeBody(r, &cp); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	saved, err := app.svc.AddCheckpoint(actor, r.PathValue("id"), cp)
	if err != nil {
		writeError(w, err)
		return
	}
	app.maybeExportAfterChangeForSession(r.PathValue("id"))
	writeJSON(w, http.StatusCreated, saved)
}

func (app *Application) handleAddPermission(w http.ResponseWriter, r *http.Request) {
	actor := principalFromHeaders(r)
	var entry domain.PermissionEntry
	if err := decodeBody(r, &entry); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	saved, err := app.svc.AddPermission(actor, r.PathValue("id"), entry)
	if err != nil {
		writeError(w, err)
		return
	}
	app.maybeExportAfterChangeForSession(r.PathValue("id"))
	writeJSON(w, http.StatusCreated, saved)
}

// maybeExportAfterChangeForSession refreshes the result page for the newest
// package of a session when possible; new data on an active session does not
// change a sealed package, so export is best-effort and ignores missing pkgs.
func (app *Application) maybeExportAfterChangeForSession(sessionID string) {
	for _, pkg := range app.svc.ListPackages() {
		if pkg.SessionID == sessionID {
			app.maybeExportAfterChange(pkg.ID)
			return
		}
	}
}

func (app *Application) handleListPackages(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"packages": app.svc.ListPackages()})
}

func (app *Application) handleCreatePackage(w http.ResponseWriter, r *http.Request) {
	actor := principalFromHeaders(r)
	var req handover.CreatePackageRequest
	if r.Body != nil {
		_ = decodeBody(r, &req)
	}
	pkg, err := app.svc.CreatePackage(actor, r.PathValue("id"), req)
	if err != nil {
		writeError(w, err)
		return
	}
	app.maybeExportAfterChange(pkg.ID)
	writeJSON(w, http.StatusCreated, pkg)
}

func (app *Application) handleGetPackage(w http.ResponseWriter, r *http.Request) {
	pkg, err := app.svc.GetPackage(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pkg)
}

func (app *Application) handleSealPackage(w http.ResponseWriter, r *http.Request) {
	actor := principalFromHeaders(r)
	pkg, report, err := app.svc.SealPackage(actor, r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	app.maybeExportAfterChange(pkg.ID)
	writeJSON(w, http.StatusOK, map[string]any{"package": pkg, "versionDiff": report})
}

func (app *Application) handleVersionDiff(w http.ResponseWriter, r *http.Request) {
	report, err := app.svc.VersionReport(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (app *Application) handleConfirm(w http.ResponseWriter, r *http.Request) {
	actor := principalFromHeaders(r)
	var req handover.ConfirmRequest
	if err := decodeBody(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	conf, report, err := app.svc.ConfirmPackage(actor, r.PathValue("id"), req)
	if err != nil {
		writeError(w, err)
		return
	}
	app.maybeExportAfterChange(r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]any{"confirmation": conf, "versionDiff": report})
}

func (app *Application) handleRestore(w http.ResponseWriter, r *http.Request) {
	actor := principalFromHeaders(r)
	var req handover.RestoreRequest
	if r.Body != nil {
		_ = decodeBody(r, &req)
	}
	report, err := app.svc.RestorePackage(actor, r.PathValue("id"), req)
	if err != nil {
		writeError(w, err)
		return
	}
	app.maybeExportAfterChange(r.PathValue("id"))
	writeJSON(w, http.StatusOK, report)
}

type exportRequest struct {
	PackageID string `json:"packageId"`
}

func (app *Application) handleExport(w http.ResponseWriter, r *http.Request) {
	var req exportRequest
	if r.Body != nil {
		_ = decodeBody(r, &req)
	}
	var result *ExportResult
	var err error
	if req.PackageID != "" {
		result, err = app.ExportHandoverPage(req.PackageID)
	} else {
		result, err = app.ExportLatest()
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
