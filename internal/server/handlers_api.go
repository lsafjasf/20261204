package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"tool-discovery/internal/discovery"
	"tool-discovery/internal/plan"
)

func (s *Server) handleDiscover(w http.ResponseWriter, r *http.Request) {
	intent := parseIntent(r)
	report := discovery.Match(s.Registry, intent)
	writeJSON(w, http.StatusOK, report)
}

func parseIntent(r *http.Request) discovery.Intent {
	query := r.URL.Query()
	intent := discovery.Intent{
		TaskID:        query.Get("taskId"),
		Text:          query.Get("q"),
		Capabilities:  splitCSV(query.Get("capabilities")),
		GrantedScopes: splitCSV(query.Get("scopes")),
	}
	if value := query.Get("maxCost"); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			intent.MaxCostPerCall = &parsed
		}
	}
	if value := query.Get("maxP95"); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			intent.MaxP95Millis = &parsed
		}
	}
	return intent
}

func splitCSV(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func (s *Server) handleReplay(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	tool, ok := s.Registry.Find(query.Get("toolId"))
	if !ok {
		writeError(w, http.StatusNotFound, "tool not found in registry")
		return
	}
	capability := query.Get("capability")
	recording, err := s.Replayer.Replay(tool, capability)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, recording)
}

type createPlanRequest struct {
	TaskID     string `json:"taskId"`
	IntentText string `json:"intentText"`
	Picks      []struct {
		ToolID     string `json:"toolId"`
		Capability string `json:"capability"`
	} `json:"picks"`
}

func (s *Server) handleCreatePlan(w http.ResponseWriter, r *http.Request) {
	var request createPlanRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body: "+err.Error())
		return
	}
	if len(request.Picks) == 0 {
		writeError(w, http.StatusBadRequest, "at least one pick is required")
		return
	}
	selections := make([]plan.SelectedTool, 0, len(request.Picks))
	for _, pick := range request.Picks {
		tool, ok := s.Registry.Find(pick.ToolID)
		if !ok {
			writeError(w, http.StatusUnprocessableEntity, "unknown tool: "+pick.ToolID)
			return
		}
		selections = append(selections, plan.NewSelection(tool, pick.Capability))
	}
	pending := plan.Build("plan-"+strconv.FormatInt(planEpoch(), 10), request.TaskID, request.IntentText, selections)
	path, err := plan.Save(s.PlanDir, pending)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"plan": pending, "path": path})
}

func (s *Server) handleReadback(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "query parameter id is required")
		return
	}
	pending, err := plan.Read(s.PlanDir + "/" + id + ".json")
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan.Verify(pending, s.Registry))
}
