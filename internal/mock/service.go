package mock

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"docparse/internal/model"
)

const Source = "local-mock"

type FormatRequest struct {
	FileName       string   `json:"fileName"`
	Size           int64    `json:"size"`
	Head           []byte   `json:"head"`
	Tail           []byte   `json:"tail"`
	ArchiveEntries []string `json:"archiveEntries,omitempty"`
}

type FormatResponse struct {
	Format     string   `json:"format"`
	MediaType  string   `json:"mediaType"`
	Confidence float64  `json:"confidence"`
	Notes      []string `json:"notes"`
	Source     string   `json:"source"`
}

type CompatibilityRequest struct {
	Format         string          `json:"format"`
	Primary        model.ParserRef `json:"primary"`
	FailureStage   string          `json:"failureStage"`
	FailureMessage string          `json:"failureMessage"`
	DamageKinds    []string        `json:"damageKinds"`
}

type CompatibilityResponse struct {
	Parser    model.ParserRef `json:"parser"`
	Path      string          `json:"path"`
	Rationale string          `json:"rationale"`
	Source    string          `json:"source"`
}

type Server struct {
	URL string

	httpServer *http.Server
	listener   net.Listener
	closeOnce  sync.Once
}

func Start() (*Server, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen for local mock: %w", err)
	}
	httpServer := &http.Server{
		Handler:           Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	s := &Server{
		URL:        "http://" + listener.Addr().String(),
		httpServer: httpServer,
		listener:   listener,
	}
	go func() {
		_ = httpServer.Serve(listener)
	}()
	return s, nil
}

func (s *Server) Close(ctx context.Context) error {
	var err error
	s.closeOnce.Do(func() {
		err = s.httpServer.Shutdown(ctx)
	})
	return err
}

func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/format", handleFormat)
	mux.HandleFunc("POST /v1/compatibility", handleCompatibility)
	return mux
}

func handleFormat(w http.ResponseWriter, r *http.Request) {
	var req FormatRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, recognize(req))
}

func handleCompatibility(w http.ResponseWriter, r *http.Request) {
	var req CompatibilityRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, compatibility(req))
}

func recognize(req FormatRequest) FormatResponse {
	result := FormatResponse{
		Format:    model.FormatUnknown,
		MediaType: "application/octet-stream",
		Source:    Source,
	}
	ext := strings.ToLower(filepathExt(req.FileName))
	head := strings.ToLower(string(req.Head))
	trailer := strings.ToLower(string(req.Tail))
	hasWordDocument := false
	for _, name := range req.ArchiveEntries {
		if strings.EqualFold(name, "word/document.xml") {
			hasWordDocument = true
			break
		}
	}
	switch {
	case head[0:min(5, len(head))] == "%pdf-" || trailer[0:min(5, len(trailer))] == "%pdf-" || ext == ".pdf":
		return formatResult(model.FormatPDF, "application/pdf", 0.99, "pdf signature or extension")
	case hasWordDocument:
		return formatResult(model.FormatDOCX, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", 0.98, "OOXML package contains word/document.xml")
	case ext == ".docx":
		return formatResult(model.FormatDOCX, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", 0.88, "OOXML extension")
	case head[0:min(2, len(head))] == "pk" && ext == ".zip":
		return formatResult(model.FormatZIP, "application/zip", 0.91, "zip magic and extension")
	case ext == ".md" || ext == ".markdown":
		return formatResult(model.FormatMarkdown, "text/markdown", 0.94, "markdown extension")
	case ext == ".txt":
		return formatResult(model.FormatText, "text/plain", 0.93, "text extension")
	default:
		_ = result
		textLike := isTextLike(req.Head)
		if textLike {
			return formatResult(model.FormatText, "text/plain", 0.72, "UTF-8 text heuristic")
		}
		return result
	}
}

func compatibility(req CompatibilityRequest) CompatibilityResponse {
	var parser model.ParserRef
	switch req.Format {
	case model.FormatText, model.FormatMarkdown:
		parser = model.ParserRef{ID: "text-compat", Version: "1.3.0", Kind: model.ParserKindCompatibility}
	case model.FormatPDF:
		parser = model.ParserRef{ID: "pdf-compat", Version: "1.4.1", Kind: model.ParserKindCompatibility}
	case model.FormatDOCX, model.FormatZIP:
		parser = model.ParserRef{ID: "docx-compat", Version: "1.2.2", Kind: model.ParserKindCompatibility}
	default:
		return CompatibilityResponse{Path: "none", Source: Source, Rationale: "no compatibility parser is registered for unknown formats"}
	}
	return CompatibilityResponse{
		Parser:    parser,
		Path:      "compatibility",
		Rationale: fmt.Sprintf("local mock recommends %s after %s failure at %s", parser.ID, req.Primary.ID, req.FailureStage),
		Source:    Source,
	}
}

func formatResult(format, mediaType string, confidence float64, note string) FormatResponse {
	return FormatResponse{
		Format:     format,
		MediaType:  mediaType,
		Confidence: confidence,
		Notes:      []string{note},
		Source:     Source,
	}
}

func filepathExt(name string) string {
	index := strings.LastIndexByte(name, '.')
	if index < 0 {
		return ""
	}
	return name[index:]
}

func isTextLike(data []byte) bool {
	if len(data) == 0 {
		return true
	}
	control := 0
	for _, b := range data {
		if b == '\n' || b == '\r' || b == '\t' {
			continue
		}
		if b < 0x20 {
			control++
		}
	}
	return control*20 < len(data)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func decodeJSON(r *http.Request, target any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
