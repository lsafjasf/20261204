package budget_test

import (
	"errors"
	"strings"
	"testing"

	"example.com/modelbudget/internal/budget"
	"example.com/modelbudget/internal/model"
	"example.com/modelbudget/internal/state"
	"example.com/modelbudget/internal/tokenizer"
)

func testRegistry(t *testing.T) *model.Registry {
	t.Helper()
	tok, err := tokenizer.New(tokenizer.Profile{
		ID: "unit-segment", Version: "v1", Source: "unit-test profile",
		LatinChunk: 4, CJKPerToken: 1, DigitGroup: 3, WhitespaceChunk: 4,
		PunctChunk: 1, EmojiTokens: 2, MessageOverhead: 4, RoleTokens: 1, RequestOverhead: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	registry, err := model.NewRegistry([]model.Info{
		{
			ID: "local/tiny", Provider: "local", TokenizerID: "unit-segment",
			ContextWindow: 400, DefaultOutputTokens: 32, MaxOutputTokens: 64,
			WindowSource: "unit test catalog",
		},
		{
			ID: "local/roomy", Provider: "local", TokenizerID: "unit-segment",
			ContextWindow: 4000, DefaultOutputTokens: 32, MaxOutputTokens: 64,
			WindowSource: "unit test catalog",
		},
	}, []*tokenizer.Tokenizer{tok})
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

func smallRequest(modelID, text string) model.ChatRequest {
	return model.ChatRequest{
		Model:    modelID,
		Messages: []model.Message{{Role: "user", Content: text}},
	}
}

func TestEvaluateFittingRequestHasProvenance(t *testing.T) {
	engine, err := budget.New(testRegistry(t), nil, budget.WithSafetyMargin(20))
	if err != nil {
		t.Fatal(err)
	}
	report, err := engine.Evaluate(smallRequest("local/tiny", "hello budget"))
	if err != nil {
		t.Fatal(err)
	}
	if !report.Fits || report.Remaining <= 0 || report.OverLimit != 0 {
		t.Fatalf("expected fitting report: %+v", report)
	}
	if report.Model.ID != "local/tiny" || report.ContextWindow != 400 {
		t.Fatalf("wrong resolved model: %+v", report.Model)
	}
	if report.Tokenizer.ID != "unit-segment" || report.Tokenizer.Version != "v1" {
		t.Fatalf("wrong tokenizer provenance: %+v", report.Tokenizer)
	}
	if report.Output.Reserved != 32 || !report.Output.Defaulted {
		t.Fatalf("default output not applied: %+v", report.Output)
	}
	if report.RequestID == "" {
		t.Fatal("request id is empty")
	}
	if !hasSource(report.Sources, "context_window", "unit test catalog") {
		t.Fatalf("missing context source: %+v", report.Sources)
	}
	if !hasSource(report.Sources, "tokenizer", "unit-test profile") {
		t.Fatalf("missing tokenizer source: %+v", report.Sources)
	}
}

func TestEvaluateUsesRequestedModelWindow(t *testing.T) {
	engine, err := budget.New(testRegistry(t), nil, budget.WithSafetyMargin(20))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("abcde ", 150)
	tiny, err := engine.Evaluate(smallRequest("local/tiny", text))
	if err != nil {
		t.Fatal(err)
	}
	roomy, err := engine.Evaluate(smallRequest("local/roomy", text))
	if err != nil {
		t.Fatal(err)
	}
	if tiny.Fits || !roomy.Fits {
		t.Fatalf("same request must use actual model window: tiny=%+v roomy=%+v", tiny.Fits, roomy.Fits)
	}
}

func TestOutputLimitIsRequestError(t *testing.T) {
	engine, err := budget.New(testRegistry(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	req := smallRequest("local/tiny", "hi")
	req.MaxOutputTokens = 65
	_, err = engine.Evaluate(req)
	var limit *budget.OutputLimitError
	if !errors.As(err, &limit) {
		t.Fatalf("expected OutputLimitError, got %T %v", err, err)
	}
}

func TestOverlimitProducesFragments(t *testing.T) {
	engine, err := budget.New(testRegistry(t), nil, budget.WithSafetyMargin(20))
	if err != nil {
		t.Fatal(err)
	}
	report, err := engine.Evaluate(smallRequest("local/tiny", strings.Repeat("overflow ", 300)))
	if err != nil {
		t.Fatal(err)
	}
	if report.Fits || report.OverLimit <= 0 {
		t.Fatalf("expected over limit: %+v", report)
	}
	if len(report.Fragments) != 1 {
		t.Fatalf("fragments = %+v", report.Fragments)
	}
	fragment := report.Fragments[0]
	if fragment.Path != "messages[0].content" || fragment.Tokens <= 0 || fragment.Text == "" {
		t.Fatalf("bad fragment: %+v", fragment)
	}
	if len(fragment.Preview) == 0 || fragment.SHA256 == "" {
		t.Fatalf("fragment provenance missing: %+v", fragment)
	}
}

func TestEvaluateUsesVersionedCache(t *testing.T) {
	dir := t.TempDir()
	store, err := state.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := budget.New(testRegistry(t), store, budget.WithSafetyMargin(20))
	if err != nil {
		t.Fatal(err)
	}
	req := smallRequest("local/tiny", "cache me")
	first, err := engine.Evaluate(req)
	if err != nil {
		t.Fatal(err)
	}
	second, err := engine.Evaluate(req)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Cache.Enabled || first.Cache.Hits != 0 || first.Cache.Misses == 0 {
		t.Fatalf("first cache stats = %+v", first.Cache)
	}
	if second.Cache.Hits == 0 {
		t.Fatalf("second cache stats = %+v", second.Cache)
	}
	if versions := store.CacheVersions(); versions["local/tiny"] != "unit-segment@v1" {
		t.Fatalf("cache versions = %+v", versions)
	}
}

func hasSource(sources []budget.Source, field, detail string) bool {
	for _, source := range sources {
		if source.Field == field && strings.Contains(source.Detail, detail) {
			return true
		}
	}
	return false
}
