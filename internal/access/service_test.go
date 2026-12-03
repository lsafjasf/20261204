package access_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"example.com/modelbudget/internal/access"
	"example.com/modelbudget/internal/budget"
	"example.com/modelbudget/internal/mockprovider"
	"example.com/modelbudget/internal/model"
	"example.com/modelbudget/internal/state"
)

func newService(t *testing.T) (*access.Service, *state.Store) {
	t.Helper()
	registry, err := model.DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	store, err := state.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	engine, err := budget.New(registry, store, budget.WithSafetyMargin(50))
	if err != nil {
		t.Fatal(err)
	}
	provider, err := mockprovider.New(registry)
	if err != nil {
		t.Fatal(err)
	}
	service, err := access.New(engine, store, provider)
	if err != nil {
		t.Fatal(err)
	}
	return service, store
}

func TestSendFittingRequest(t *testing.T) {
	service, store := newService(t)
	req := model.ChatRequest{
		Model:    "local/mock-tiny",
		Messages: []model.Message{{Role: "user", Content: "hello local mock"}},
	}
	result, err := service.Send(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Budget.Fits || result.Response.Usage.PromptTokens != result.Budget.Input.Total {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Response.Content == "" || result.Response.Usage.Source == "" {
		t.Fatalf("mock response missing: %+v", result.Response)
	}
	if len(store.Fragments()) != 0 {
		t.Fatal("fitting request persisted fragments")
	}
	if !hasSource(result.Budget.Sources, "overlimit_store", "persisted=0") {
		t.Fatalf("missing store source: %+v", result.Budget.Sources)
	}
}

func TestSendOverlimitPersistsBeforeError(t *testing.T) {
	service, store := newService(t)
	req := model.ChatRequest{
		Model:    "local/mock-tiny",
		Messages: []model.Message{{Role: "user", Content: strings.Repeat("overflow ", 2000)}},
	}
	result, err := service.Send(context.Background(), req)
	var over *access.OverLimitError
	if !errors.As(err, &over) {
		t.Fatalf("expected OverLimitError, got %T %v", err, err)
	}
	if result.Response.Content != "" {
		t.Fatalf("provider should not have been called: %+v", result.Response)
	}
	if over.StoredFragments == 0 {
		t.Fatal("no fragments persisted")
	}
	fragments := store.FragmentsForRequest(result.Budget.RequestID)
	if len(fragments) == 0 {
		t.Fatal("fragment not found by request id")
	}
	if fragments[0].Model != "local/mock-tiny" || fragments[0].Path != "messages[0].content" {
		t.Fatalf("bad fragment: %+v", fragments[0])
	}
	if !hasSource(result.Budget.Sources, "overlimit_store", "file:overlimit.json") {
		t.Fatalf("missing fragment store source: %+v", result.Budget.Sources)
	}
}

func TestEvaluateDoesNotSendAndReportsDefaultOutput(t *testing.T) {
	service, _ := newService(t)
	evaluation, err := service.Evaluate(model.ChatRequest{
		Model:    "local/mock-tiny",
		Messages: []model.Message{{Role: "user", Content: "budget only"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !evaluation.Report.Output.Defaulted || evaluation.Report.Output.Reserved != 256 {
		t.Fatalf("output budget = %+v", evaluation.Report.Output)
	}
	if evaluation.StoredFragments != 0 {
		t.Fatalf("stored fragments = %d", evaluation.StoredFragments)
	}
}

func hasSource(sources []budget.Source, field, detail string) bool {
	for _, source := range sources {
		if source.Field == field &&
			(strings.Contains(source.Detail, detail) || strings.Contains(source.Ref, detail)) {
			return true
		}
	}
	return false
}
