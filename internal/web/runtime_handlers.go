package web

import "net/http"

func (app *Application) handleListInstances(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, app.Store.ListInstances())
}

type startInstanceRequest struct {
	Input map[string]any `json:"input"`
}

func (app *Application) handleStartInstance(w http.ResponseWriter, r *http.Request) {
	workflowID := r.PathValue("id")
	var request startInstanceRequest
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &request); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
			return
		}
	}
	instance, err := app.Engine.StartInstance(workflowID, request.Input)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, instance)
}

func (app *Application) handlePause(w http.ResponseWriter, r *http.Request) {
	if err := app.Engine.Pause(r.PathValue("id")); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	instance, _ := app.Store.GetInstance(r.PathValue("id"))
	writeJSON(w, http.StatusOK, instance)
}

func (app *Application) handleResume(w http.ResponseWriter, r *http.Request) {
	if err := app.Engine.Resume(r.PathValue("id")); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	instance, _ := app.Store.GetInstance(r.PathValue("id"))
	writeJSON(w, http.StatusOK, instance)
}

func (app *Application) handleListSimulations(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, app.Store.ListSimulations())
}

func (app *Application) handleGetSimulation(w http.ResponseWriter, r *http.Request) {
	simulation, ok := app.Store.GetSimulation(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "simulation not found")
		return
	}
	writeJSON(w, http.StatusOK, simulation)
}

func (app *Application) handleApplySimulation(w http.ResponseWriter, r *http.Request) {
	simulation, err := app.Migration.Apply(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, simulation)
}

func (app *Application) handleListTasks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, app.Store.ListManualTasks())
}

type resolveRequest struct {
	Resolution string `json:"resolution"`
	Operator   string `json:"operator"`
	Ignore     bool   `json:"ignore"`
}

func (app *Application) handleResolveTask(w http.ResponseWriter, r *http.Request) {
	var request resolveRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	if request.Operator == "" {
		request.Operator = "operator"
	}
	task, err := app.Migration.ResolveManualTask(
		r.PathValue("id"), request.Resolution, request.Operator, request.Ignore,
	)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (app *Application) handleHistory(w http.ResponseWriter, r *http.Request) {
	events, err := app.Store.ReadHistory()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, events)
}
