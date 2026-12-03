package server

import (
	"encoding/json"
	"fmt"
	"net/http"

	"capabilityrouter/internal/capability"
	"capabilityrouter/internal/provider"
)

func (a *App) streamRun(w http.ResponseWriter, r *http.Request, plan capability.Plan, persisted, revalidated bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("streaming is not supported by this HTTP server"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	writeSSE(w, flusher, map[string]any{
		"type":             "meta",
		"plan":             publicPlan(plan),
		"persisted":        persisted,
		"revalidated":      revalidated,
		"degradation_file": a.store.Path(),
	})

	emit := func(event provider.StreamEvent) error {
		if event.Text == "" {
			return nil
		}
		return writeSSE(w, flusher, map[string]any{
			"type": "delta",
			"text": event.Text,
		})
	}
	result, err := a.engine.Stream(r.Context(), plan, emit)
	if err != nil {
		_ = writeSSE(w, flusher, map[string]any{
			"type":  "error",
			"error": err.Error(),
		})
		return
	}
	_ = writeSSE(w, flusher, map[string]any{
		"type":   "done",
		"result": result,
	})
}

func writeSSE(w http.ResponseWriter, flusher http.Flusher, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", raw); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}
