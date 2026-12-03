package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"capabilityrouter/internal/capability"
	"capabilityrouter/internal/engine"
	"capabilityrouter/internal/store"
	"capabilityrouter/internal/toolbox"
)

type panelCell struct {
	Capability capability.Capability `json:"capability"`
	Label      string                `json:"label"`
	Mark       string                `json:"mark"`
	Status     string                `json:"status"`
	Value      any                   `json:"value"`
	Display    string                `json:"display"`
}

type panelRow struct {
	ModelID  string      `json:"model_id"`
	Name     string      `json:"name"`
	Provider string      `json:"provider"`
	Cells    []panelCell `json:"cells"`
}

type panelResponse struct {
	Columns []string   `json:"columns"`
	Rows    []panelRow `json:"rows"`
	Legend  []string   `json:"legend"`
}

type modelsResponse struct {
	RegistryRevision int64              `json:"registry_revision"`
	ProbedAt         time.Time          `json:"probed_at"`
	Vendor           string             `json:"vendor"`
	Drifted          bool               `json:"drifted"`
	Models           []capability.Model `json:"models"`
	Panel            panelResponse      `json:"capability_panel"`
	BuiltinTools     []capability.Tool  `json:"builtin_tools"`
	DegradationFile  string             `json:"degradation_file"`
}

type negotiateResponse struct {
	Plan            capability.Plan `json:"plan"`
	Persisted       bool            `json:"persisted"`
	DegradationFile string          `json:"degradation_file"`
}

type runInput struct {
	capability.Request
	NegotiationID string `json:"negotiation_id,omitempty"`
}

type runResponse struct {
	Plan            capability.Plan `json:"plan"`
	Result          engine.Result   `json:"result"`
	Revalidated     bool            `json:"revalidated"`
	Persisted       bool            `json:"persisted"`
	DegradationFile string          `json:"degradation_file"`
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":            "ok",
		"vendor":            a.vendor.Name(),
		"registry_revision": a.registry.Revision(),
		"degradation_file":  a.store.Path(),
		"mode":              "local-mock",
	})
}

func (a *App) handleModels(w http.ResponseWriter, r *http.Request) {
	models, revision, probedAt := a.registry.Snapshot()
	drifted := false
	if a.drifter != nil {
		drifted = a.drifter.Drifted()
	}
	writeJSON(w, http.StatusOK, modelsResponse{
		RegistryRevision: revision,
		ProbedAt:         probedAt,
		Vendor:           a.vendor.Name(),
		Drifted:          drifted,
		Models:           models,
		Panel:            modelPanel(models),
		BuiltinTools:     toolbox.Definitions(),
		DegradationFile:  a.store.Path(),
	})
}

func (a *App) handleProbe(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	update, err := a.Probe(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	models, revision, _ := a.registry.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"probe":             update,
		"registry_revision": revision,
		"models":            models,
		"capability_panel":  modelPanel(models),
	})
}

func (a *App) handleDrift(w http.ResponseWriter, r *http.Request) {
	if a.drifter == nil {
		writeError(w, http.StatusNotImplemented, errors.New("vendor does not expose mock drift control"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeOptionalJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	enabled := !a.drifter.Drifted()
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	a.drifter.SetDrift(enabled)
	update, err := a.Probe(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"drifted":           enabled,
		"probe":             update,
		"registry_revision": a.registry.Revision(),
		"message":           "本地 mock 供应商能力已变更并重新探测；旧协商令牌将在执行时重新验证。",
	})
}

func (a *App) handleNegotiate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
	var request capability.Request
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := capability.ValidateRequest(request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	plan, err := capability.Negotiate(a.registry, request)
	if err != nil {
		writeError(w, statusForNegotiationError(err), err)
		return
	}
	persisted, err := a.persistPlan(plan)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	a.addSession(plan, request, persisted)
	writeJSON(w, http.StatusOK, negotiateResponse{
		Plan:            publicPlan(plan),
		Persisted:       persisted,
		DegradationFile: a.store.Path(),
	})
}

func (a *App) handleRun(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
	var input runInput
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := capability.ValidateRequest(input.Request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	original := input.Request
	persisted := false
	revalidated := false
	var plan capability.Plan
	hasToken := input.NegotiationID != ""

	if hasToken {
		item, ok := a.getSession(input.NegotiationID)
		if !ok {
			writeError(w, http.StatusGone, errors.New("negotiation token not found or expired"))
			return
		}
		original = item.Request
		plan = item.Plan
		persisted = item.Persisted
	} else {
		next, err := capability.Negotiate(a.registry, original)
		if err != nil {
			writeError(w, statusForNegotiationError(err), err)
			return
		}
		plan = next
	}

	if hasToken {
		next, changed, err := a.revalidate(plan, original)
		if err != nil {
			writeError(w, statusForNegotiationError(err), err)
			return
		}
		if changed {
			plan = next
			revalidated = true
			persisted = false
		}
	}

	if plan.Degraded() && !persisted {
		if _, err := a.persistPlan(plan); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		persisted = true
	}

	if plan.Payload.Stream {
		a.streamRun(w, r, plan, persisted, revalidated)
		return
	}
	result, err := a.engine.Run(r.Context(), plan)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, runResponse{
		Plan:            publicPlan(plan),
		Result:          result,
		Revalidated:     revalidated,
		Persisted:       persisted,
		DegradationFile: a.store.Path(),
	})
}

func (a *App) handleDegradations(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, errors.New("limit must be an integer"))
			return
		}
		limit = parsed
	}
	document := a.store.Document(limit)
	writeJSON(w, http.StatusOK, map[string]any{
		"path":     a.store.Path(),
		"document": document,
	})
}

func (a *App) handleDegradationFile(w http.ResponseWriter, r *http.Request) {
	raw, err := os.ReadFile(a.store.Path())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `inline; filename="capability-degradations.json"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (a *App) persistPlan(plan capability.Plan) (bool, error) {
	if !plan.Degraded() {
		return false, nil
	}
	record := store.Record{
		ID:                     plan.ID,
		RequestID:              plan.RequestID,
		RecordedAt:             time.Now().UTC(),
		ModelID:                plan.Model.ID,
		ModelName:              plan.Model.Name,
		Provider:               plan.Model.Provider,
		RegistryRevision:       plan.RegistryRevision,
		RequestedCapabilities:  append([]capability.Capability(nil), plan.RequestedCapabilities...),
		NegotiatedCapabilities: append([]capability.Capability(nil), plan.NegotiatedCapabilities...),
		MissingCapabilities:    append([]capability.Capability(nil), plan.MissingCapabilities...),
		DegradationChain:       append([]capability.DegradationStep(nil), plan.DegradationChain...),
		NegotiatedContext:      plan.NegotiatedContext,
		RequestedContext:       plan.RequestedContext,
		PromptTokens:           plan.Payload.PromptTokens,
		ContextTruncated:       plan.Payload.Truncated,
	}
	if err := a.store.Append(record); err != nil {
		return false, fmt.Errorf("persist degradation decision: %w", err)
	}
	return true, nil
}

func modelPanel(models []capability.Model) panelResponse {
	columns := make([]string, 0, len(capability.AllCapabilities()))
	for _, value := range capability.AllCapabilities() {
		columns = append(columns, value.Label())
	}
	rows := make([]panelRow, 0, len(models))
	for _, model := range models {
		cells := make([]panelCell, 0, len(columns))
		for _, value := range capability.AllCapabilities() {
			cell := panelCell{Capability: value, Label: value.Label()}
			if value == capability.ContextLength {
				cell.Mark = "✓"
				cell.Status = "supported"
				cell.Value = model.Capabilities.ContextLength
				cell.Display = formatInt(model.Capabilities.ContextLength)
				if model.Capabilities.ContextLength <= 0 {
					cell.Mark = "✗"
					cell.Status = "missing"
					cell.Display = "未声明"
				}
			} else if model.Capabilities.Supports(value) {
				cell.Mark = "✓"
				cell.Status = "supported"
				cell.Value = true
				cell.Display = "支持"
			} else {
				cell.Mark = "✗"
				cell.Status = "missing"
				cell.Value = false
				cell.Display = "缺失"
			}
			cells = append(cells, cell)
		}
		rows = append(rows, panelRow{
			ModelID: model.ID, Name: model.Name, Provider: model.Provider, Cells: cells,
		})
	}
	return panelResponse{
		Columns: columns,
		Rows:    rows,
		Legend:  []string{"✓ 已声明可用", "✗ 缺失", "— 本次请求未要求"},
	}
}

func publicPlan(plan capability.Plan) capability.Plan {
	copy := plan
	copy.Payload.Tools = append([]capability.Tool(nil), plan.Payload.Tools...)
	copy.Payload.Images = append([]capability.ImageInput(nil), plan.Payload.Images...)
	for index := range copy.Payload.Images {
		copy.Payload.Images[index].DataBase64 = ""
	}
	return copy
}

func formatInt(value int) string {
	raw := strconv.Itoa(value)
	for index := len(raw) - 3; index > 0; index -= 3 {
		raw = raw[:index] + "," + raw[index:]
	}
	return raw
}

func statusForNegotiationError(err error) int {
	if errors.Is(err, capability.ErrUnknownModel) {
		return http.StatusUnprocessableEntity
	}
	return http.StatusBadRequest
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]any{
		"error": err.Error(),
		"code":  strings.ReplaceAll(http.StatusText(status), " ", "_"),
	})
}
