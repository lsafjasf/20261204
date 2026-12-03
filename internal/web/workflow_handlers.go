package web

import (
	"net/http"
	"strconv"
	"time"

	"wfupgrade/internal/diff"
	"wfupgrade/internal/mock"
	"wfupgrade/internal/types"
)

func (app *Application) handleWorkflows(w http.ResponseWriter, r *http.Request) {
	type workflowSummary struct {
		ID            string `json:"id"`
		LatestVersion int    `json:"latestVersion"`
		Snapshots     int    `json:"snapshots"`
	}
	var summaries []workflowSummary
	for _, id := range app.Store.SortedWorkflows() {
		version, _ := app.Store.LatestVersion(id)
		summaries = append(summaries, workflowSummary{
			ID:            id,
			LatestVersion: version,
			Snapshots:     len(app.Store.ListDefinitions(id)),
		})
	}
	writeJSON(w, http.StatusOK, summaries)
}

func (app *Application) handleVersions(w http.ResponseWriter, r *http.Request) {
	workflowID := r.PathValue("id")
	definitions := app.Store.ListDefinitions(workflowID)
	if definitions == nil {
		writeError(w, http.StatusNotFound, "workflow not found")
		return
	}
	writeJSON(w, http.StatusOK, definitions)
}

func (app *Application) handleDefinition(w http.ResponseWriter, r *http.Request) {
	workflowID := r.PathValue("id")
	version, err := strconv.Atoi(r.PathValue("version"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid version")
		return
	}
	definition, ok := app.Store.GetDefinition(workflowID, version)
	if !ok {
		writeError(w, http.StatusNotFound, "snapshot not found")
		return
	}
	writeJSON(w, http.StatusOK, definition)
}

func (app *Application) handleDiff(w http.ResponseWriter, r *http.Request) {
	workflowID := r.PathValue("id")
	fromVersion, err := strconv.Atoi(r.PathValue("from"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid from version")
		return
	}
	toVersion, err := strconv.Atoi(r.PathValue("to"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid to version")
		return
	}
	from, ok := app.Store.GetDefinition(workflowID, fromVersion)
	if !ok {
		writeError(w, http.StatusNotFound, "from snapshot not found")
		return
	}
	to, ok := app.Store.GetDefinition(workflowID, toVersion)
	if !ok {
		writeError(w, http.StatusNotFound, "to snapshot not found")
		return
	}
	writeJSON(w, http.StatusOK, diff.Compare(from, to))
}

type customUpgradeRequest struct {
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Nodes       []types.Node `json:"nodes"`
}

func (app *Application) handleCustomPreview(w http.ResponseWriter, r *http.Request) {
	workflowID := r.PathValue("id")
	var request customUpgradeRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	if len(request.Nodes) == 0 {
		writeError(w, http.StatusBadRequest, "new definition must contain at least one node")
		return
	}

	fromVersion, ok := app.Store.LatestVersion(workflowID)
	if !ok {
		writeError(w, http.StatusNotFound, "workflow not found")
		return
	}
	from, _ := app.Store.GetDefinition(workflowID, fromVersion)

	target := types.Definition{
		ID:          workflowID,
		Version:     fromVersion + 1,
		Name:        request.Name,
		Description: request.Description,
		Nodes:       request.Nodes,
		CreatedAt:   time.Now().UTC(),
	}
	if target.Name == "" {
		target.Name = from.Name
	}

	result, err := app.publishAndSimulate(from, target)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (app *Application) handleMockUpgrade(w http.ResponseWriter, r *http.Request) {
	workflowID := r.PathValue("id")
	fromVersion, ok := app.Store.LatestVersion(workflowID)
	if !ok {
		writeError(w, http.StatusNotFound, "workflow not found")
		return
	}
	from, _ := app.Store.GetDefinition(workflowID, fromVersion)
	target := mock.GenerateV2(from, time.Now().UTC())

	result, err := app.publishAndSimulate(from, target)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

type upgradeResult struct {
	Definition types.Definition          `json:"definition"`
	Diff       types.DefinitionDiff      `json:"diff"`
	Simulation types.MigrationSimulation `json:"simulation"`
}

func (app *Application) publishAndSimulate(from, target types.Definition) (upgradeResult, error) {
	if err := app.Store.SaveDefinition(target); err != nil {
		return upgradeResult{}, err
	}
	_, _ = app.Store.AppendHistory(types.HistoryEvent{
		Type:       types.EventDefinitionCreated,
		WorkflowID: target.ID,
		Message:    "definition snapshot v" + strconv.Itoa(target.Version) + " published",
		Payload:    map[string]any{"version": target.Version},
	})
	simulation, err := app.Migration.Simulate(from, target)
	if err != nil {
		return upgradeResult{}, err
	}
	return upgradeResult{
		Definition: target,
		Diff:       simulation.Diff,
		Simulation: simulation,
	}, nil
}
