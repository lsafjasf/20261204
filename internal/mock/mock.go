package mock

import (
	"encoding/json"
	"net/http"
	"strings"

	"normgate/internal/samples"
)

// Handler serves the embedded compatibility samples as fake provider
// endpoints. Routes:
//
//	GET /mock/{provider}                 -> first sample of the provider
//	GET /mock/{provider}/{sampleID}      -> the named sample
//	GET /mock/manifest                   -> the sample catalog
type Handler struct {
	manifest *samples.Manifest
	mux      *http.ServeMux
}

// NewHandler builds the mock handler from an embedded manifest.
func NewHandler(manifest *samples.Manifest) *Handler {
	handler := &Handler{manifest: manifest, mux: http.NewServeMux()}
	handler.routes()
	return handler
}

func (h *Handler) routes() {
	h.mux.HandleFunc("GET /mock/manifest", h.serveManifest)
	h.mux.HandleFunc("GET /mock/{provider...}", h.serveSample)
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	h.mux.ServeHTTP(writer, request)
}

func (h *Handler) serveManifest(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, h.manifest)
}

func (h *Handler) serveSample(writer http.ResponseWriter, request *http.Request) {
	provider := request.PathValue("provider")
	sampleID := ""
	if slash := strings.Index(provider, "/"); slash >= 0 {
		sampleID = provider[slash+1:]
		provider = provider[:slash]
	}

	for _, sample := range h.manifest.Samples {
		if sample.Provider != provider {
			continue
		}
		if sampleID != "" && sample.ID != sampleID {
			continue
		}
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Set("X-Mock-Sample-Id", sample.ID)
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write(sample.Payload)
		return
	}
	writeJSON(writer, http.StatusNotFound, map[string]string{"error": "sample not found"})
}

func writeJSON(writer http.ResponseWriter, status int, payload any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	encoded, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_, _ = writer.Write(encoded)
}
