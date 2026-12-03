package server

import (
	"net/http"

	"knowledge-freshness/internal/model"
)

type mockFailRequest struct {
	Times   int    `json:"times"`
	Message string `json:"message"`
}

// handleMockFail injects transient upstream failures into the local mock.
func (s *Server) handleMockFail(w http.ResponseWriter, r *http.Request) {
	sourceID := r.PathValue("id")
	var req mockFailRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.Times <= 0 {
		req.Times = 1
	}
	s.remote.FailNext(sourceID, req.Times, req.Message)
	writeJSON(w, http.StatusOK, map[string]string{
		"source_id": sourceID,
		"status":    "failure_injected",
	})
}

// handleMockRecover clears injected failures so the next sync succeeds and
// only new/changed documents are backfilled.
func (s *Server) handleMockRecover(w http.ResponseWriter, r *http.Request) {
	sourceID := r.PathValue("id")
	s.remote.ClearFailure(sourceID)
	writeJSON(w, http.StatusOK, map[string]string{
		"source_id": sourceID,
		"status":    "recovered",
	})
}

// handleMockUpsert adds or changes a remote document in the mock source.
func (s *Server) handleMockUpsert(w http.ResponseWriter, r *http.Request) {
	sourceID := r.PathValue("id")
	var req model.Document
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.ID == "" {
		writeError(w, http.StatusBadRequest, errEmpty("document id is required"))
		return
	}
	now := s.manager.Now()
	doc := req
	doc.SourceID = sourceID
	doc.Hash = model.HashContent(doc.Content)
	if doc.UpdatedAt.IsZero() {
		doc.UpdatedAt = now
	}
	s.remote.UpsertDoc(sourceID, doc)
	writeJSON(w, http.StatusOK, doc)
}

// handleMockDelete removes a remote document, simulating an upstream delete.
func (s *Server) handleMockDelete(w http.ResponseWriter, r *http.Request) {
	sourceID := r.PathValue("id")
	docID := r.PathValue("docId")
	s.remote.RemoveDoc(sourceID, docID)
	writeJSON(w, http.StatusOK, map[string]string{
		"source_id": sourceID,
		"doc_id":    docID,
		"status":    "removed_remotely",
	})
}

type simpleError string

func (e simpleError) Error() string { return string(e) }

func errEmpty(message string) error { return simpleError(message) }
