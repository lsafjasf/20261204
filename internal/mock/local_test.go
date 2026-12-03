package mock

import (
	"context"
	"testing"

	"qcrouter/internal/domain"
)

func TestLocalProviderDeterministic(t *testing.T) {
	p := NewLocalProvider()
	sample := domain.Sample{ID: "req-1", Difficulty: "hard", TokensIn: 1000, TokensOut: 500}
	models, err := p.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	first, err := p.Evaluate(context.Background(), models[0], sample)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		got, err := p.Evaluate(context.Background(), models[0], sample)
		if err != nil {
			t.Fatal(err)
		}
		if got != first {
			t.Fatalf("mock 结果不确定：第 %d 次得到 %+v，期望 %+v", i, got, first)
		}
	}
	if first.MockSource != p.Source() {
		t.Fatalf("mock 来源标注错误：%s", first.MockSource)
	}
	if first.CostUsd <= 0 || first.LatencyMs <= 0 {
		t.Fatalf("费用与延迟应为正数：%+v", first)
	}
}

func TestHTTPProviderRoundTrip(t *testing.T) {
	local := NewLocalProvider()
	server := newTestServer(NewHTTPHandler(local))
	defer server.Close()

	provider := NewHTTPProvider(server.URL)
	models, err := provider.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sample := domain.Sample{ID: "req-9", Difficulty: "medium", TokensIn: 800, TokensOut: 300}
	got, err := provider.Evaluate(context.Background(), models[1], sample)
	if err != nil {
		t.Fatal(err)
	}
	want, err := local.Evaluate(context.Background(), models[1], sample)
	if err != nil {
		t.Fatal(err)
	}
	if got.Passed != want.Passed || got.LatencyMs != want.LatencyMs || got.CostUsd != want.CostUsd {
		t.Fatalf("HTTP mock 与本地 mock 结果不一致：got %+v want %+v", got, want)
	}
	if got.MockSource != provider.Source() {
		t.Fatalf("HTTP mock 来源应为 %s，得到 %s", provider.Source(), got.MockSource)
	}
}
