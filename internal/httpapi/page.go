package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"example.com/modelbudget/internal/budget"
	"example.com/modelbudget/internal/model"
)

type modelOption struct {
	model.Info
	Selected bool
}

type pageForm struct {
	Model           string
	System          string
	Prompt          string
	MaxOutputTokens int
}

type pageResult struct {
	Report          budget.Report
	StoredFragments int
}

type pageData struct {
	Models []modelOption
	Form   pageForm
	Result *pageResult
	Error  string
}

func (s *Server) handleBudgetPage(w http.ResponseWriter, r *http.Request) {
	selected := r.URL.Query().Get("model")
	if selected == "" {
		selected = "openai/gpt-4o-mini"
	}
	data := pageData{
		Models: s.modelOptions(selected),
		Form:   pageForm{Model: selected},
	}
	_ = budgetTemplate.Execute(w, data)
}

func (s *Server) handleBudgetForm(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	if err := r.ParseForm(); err != nil {
		s.renderBudgetError(w, pageForm{}, "cannot parse form: "+err.Error(), http.StatusBadRequest)
		return
	}
	form := pageForm{
		Model:  strings.TrimSpace(r.PostFormValue("model")),
		System: r.PostFormValue("system"),
		Prompt: r.PostFormValue("prompt"),
	}
	maxOutput, err := strconv.Atoi(strings.TrimSpace(r.PostFormValue("max_output_tokens")))
	if err != nil {
		s.renderBudgetError(w, form, "max_output_tokens must be an integer", http.StatusBadRequest)
		return
	}
	form.MaxOutputTokens = maxOutput
	if strings.TrimSpace(form.Prompt) == "" {
		s.renderBudgetError(w, form, "prompt is required for the page preview", http.StatusBadRequest)
		return
	}

	req := model.ChatRequest{
		Model:           form.Model,
		System:          form.System,
		Messages:        []model.Message{{Role: "user", Content: form.Prompt}},
		MaxOutputTokens: form.MaxOutputTokens,
	}
	evaluation, err := s.service.Evaluate(req)
	if err != nil {
		s.renderBudgetError(w, form, err.Error(), httpStatusFor(err))
		return
	}
	data := pageData{
		Models: s.modelOptions(form.Model),
		Form:   form,
		Result: &pageResult{Report: evaluation.Report, StoredFragments: evaluation.StoredFragments},
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = budgetTemplate.Execute(w, data)
}

func (s *Server) renderBudgetError(w http.ResponseWriter, form pageForm, message string, status int) {
	data := pageData{
		Models: s.modelOptions(form.Model),
		Form:   form,
		Error:  message,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = budgetTemplate.Execute(w, data)
}

func (s *Server) modelOptions(selected string) []modelOption {
	infos := s.service.Registry().Models()
	out := make([]modelOption, 0, len(infos))
	for _, info := range infos {
		out = append(out, modelOption{Info: info, Selected: info.ID == selected})
	}
	return out
}

func httpStatusFor(err error) int {
	switch err.(type) {
	case *budget.OutputLimitError, *model.UnknownModelError, *model.ValidationError:
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}
