package httpapi

import (
	"net/http"

	"example.com/modelbudget/internal/state"
)

type tokenizerView struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Source  string `json:"source"`
}

func (s *Server) handleModels(w http.ResponseWriter, _ *http.Request) {
	tokenizers := s.service.Registry().Tokenizers()
	views := make([]tokenizerView, 0, len(tokenizers))
	for _, tok := range tokenizers {
		profile := tok.Profile()
		views = append(views, tokenizerView{
			ID: tok.ID(), Version: tok.Version(), Source: profile.Source,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source":     "model catalog + versioned tokenizers",
		"models":     s.service.Registry().Models(),
		"tokenizers": views,
	})
}

func (s *Server) handleFragments(w http.ResponseWriter, r *http.Request) {
	requestID := r.URL.Query().Get("request_id")
	var fragments []state.Fragment
	if requestID == "" {
		fragments = s.service.Store().Fragments()
	} else {
		fragments = s.service.Store().FragmentsForRequest(requestID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source":     "file:" + state.OverlimitFilename,
		"request_id": requestID,
		"count":      len(fragments),
		"fragments":  fragments,
	})
}

func (s *Server) handleCache(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"source":             "file:" + state.CacheFilename,
		"stats":              s.service.Store().Stats(),
		"tokenizer_versions": s.service.Store().CacheVersions(),
		"files": map[string]string{
			"overlimit": state.OverlimitFilename,
			"cache":     state.CacheFilename,
		},
	})
}

func (s *Server) handleTokenSamples(w http.ResponseWriter, _ *http.Request) {
	samples, err := s.service.Samples()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError{
			Error: "failed to generate mock token samples", Code: "mock_failed",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source":  "mockprovider:local",
		"samples": samples,
	})
}
