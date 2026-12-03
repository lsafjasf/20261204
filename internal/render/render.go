package render

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"os"

	"factcheck/internal/ingest"
	"factcheck/internal/model"
)

//go:embed templates/*.html
var templateFS embed.FS

// ClaimView 是核查页上的单条主张视图。
type ClaimView struct {
	ID             string
	Text           string
	Verdict        string
	VerdictLabel   string
	Reason         string
	Source         string
	SourceLabel    string
	AlignmentIDs   []string
	HumanConfirmed bool
	ConfirmedAt    string
	Stale          bool
	Fingerprint    string
	UpdatedAt      string
	Highlight      template.HTML
}

// SnippetView 是核查页上的引用片段视图。
type SnippetView struct {
	ID      string
	Source  string
	Text    string
	Version int
}

// PageData 是模板的完整输入，回放数据以 JSON 内嵌，页面自包含。
type PageData struct {
	Title        string
	AnswerHTML   template.HTML
	Claims       []ClaimView
	Snippets     []SnippetView
	Events       []model.Event
	ReplayJSON   template.JS
	GeneratedAt  string
	ReplayOK     bool
	ReplayDetail string
}

// BuildPage 渲染自包含核查页 HTML。
func BuildPage(st *model.State, snippets []model.Snippet, events []model.Event, answerBody string, generatedAt string, replayOK bool, replayDetail string) ([]byte, error) {
	snippetIndex := ingest.SnippetByID(snippets)
	views := make([]ClaimView, 0, len(st.Claims))
	for _, c := range st.Claims {
		aligned := make([]model.Snippet, 0, len(c.AlignmentIDs))
		for _, id := range c.AlignmentIDs {
			if sn, ok := snippetIndex[id]; ok {
				aligned = append(aligned, sn)
			}
		}
		views = append(views, ClaimView{
			ID:             c.ID,
			Text:           c.Text,
			Verdict:        string(c.Verdict),
			VerdictLabel:   model.VerdictLabel(c.Verdict),
			Reason:         c.Reason,
			Source:         c.Source,
			SourceLabel:    sourceLabel(c.Source),
			AlignmentIDs:   c.AlignmentIDs,
			HumanConfirmed: c.HumanConfirmed,
			ConfirmedAt:    c.ConfirmedAt,
			Stale:          c.Stale,
			Fingerprint:    c.Fingerprint,
			UpdatedAt:      c.UpdatedAt,
			Highlight:      highlightSnippets(c.Text, aligned),
		})
	}
	snippetViews := make([]SnippetView, 0, len(snippets))
	for _, sn := range snippets {
		snippetViews = append(snippetViews, SnippetView{
			ID:      sn.ID,
			Source:  sn.Source,
			Text:    sn.Text,
			Version: sn.Version,
		})
	}
	replayPayload, err := json.Marshal(events)
	if err != nil {
		return nil, err
	}
	data := PageData{
		Title:        "事实核查页",
		AnswerHTML:   template.HTML(renderAnswer(answerBody)),
		Claims:       views,
		Snippets:     snippetViews,
		Events:       events,
		ReplayJSON:   template.JS(replayPayload),
		GeneratedAt:  generatedAt,
		ReplayOK:     replayOK,
		ReplayDetail: replayDetail,
	}
	tpl := template.Must(template.New("page.html").ParseFS(templateFS, "templates/page.html"))
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WritePage 把核查页写到指定文件。
func WritePage(path string, content []byte) error {
	return os.WriteFile(path, content, 0o644)
}

// Serve 在本地 HTTP 端口提供核查页预览。
func Serve(addr string, content []byte) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, string(content))
	})
	return http.ListenAndServe(addr, mux)
}

func sourceLabel(source string) string {
	switch source {
	case "human":
		return "人工确认"
	case "mock":
		return "本地 mock"
	case "model":
		return "模型"
	default:
		return source
	}
}
