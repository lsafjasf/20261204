package router

import (
	"testing"

	"knowledgegate/internal/catalog"
)

func testCatalog() *catalog.Catalog {
	return catalog.New([]catalog.Index{
		{ID: "b2", Topic: "billing", Version: "2.1", Status: catalog.StatusOnline},
		{ID: "b1", Topic: "billing", Version: "1.4", Status: catalog.StatusOnline},
		{ID: "n3", Topic: "network", Version: "3.0", Status: catalog.StatusOnline},
	})
}

func TestRouteSingleTopic(t *testing.T) {
	r := New(testCatalog(), map[string][]string{
		"billing": {"账单", "invoice"},
		"network": {"网络"},
	})
	rec := r.Route("q1", "账单怎么扣费", "")
	if rec.Fuzzy || rec.Parallel {
		t.Fatal("single-topic question must not be fuzzy")
	}
	if len(rec.Selections) != 1 || rec.Selections[0].Topic != "billing" {
		t.Fatalf("unexpected selections: %+v", rec.Selections)
	}
	if !rec.Selections[0].Conflicted {
		t.Fatal("billing has two online indexes, conflict expected")
	}
}

func TestRouteFuzzyFansOutToAllTopics(t *testing.T) {
	r := New(testCatalog(), map[string][]string{
		"billing": {"账单"},
		"network": {"网络"},
	})
	rec := r.Route("q2", "系统有点奇怪", "")
	if !rec.Fuzzy || !rec.Parallel {
		t.Fatal("unmatched question must be treated as fuzzy and parallel")
	}
	if len(rec.Selections) != 2 {
		t.Fatalf("expected fan-out across 2 topics, got %d", len(rec.Selections))
	}
	if len(RoutableIndexes(rec)) != 3 {
		t.Fatalf("expected all 3 online indexes routed, got %v", RoutableIndexes(rec))
	}
}

func TestRouteMultiTopicFuzzy(t *testing.T) {
	r := New(testCatalog(), map[string][]string{
		"billing": {"账单"},
		"network": {"网络"},
	})
	rec := r.Route("q3", "账单和网络都有问题 v2", "")
	if !rec.Fuzzy || len(rec.Selections) != 2 {
		t.Fatalf("multi-topic question must fan out: %+v", rec)
	}
}

func TestParseVersion(t *testing.T) {
	if got := parseVersion("查询 v2.1 账单"); got != "2.1" {
		t.Fatalf("unexpected version: %q", got)
	}
	if got := parseVersion("没有版本"); got != "" {
		t.Fatalf("expected empty version, got %q", got)
	}
}
