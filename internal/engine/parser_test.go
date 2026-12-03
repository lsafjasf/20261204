package engine

import (
	"errors"
	"strings"
	"testing"
)

func TestParseQuery(t *testing.T) {
	tests := []struct {
		name    string
		query   string
		wantErr bool
		terms   []string
		phrases []string
	}{
		{name: "terms", query: "退款 AND 流程", terms: []string{"退款", "流程"}},
		{name: "quoted phrase with spaces", query: `退款 "审批 时限"`, terms: []string{"退款"}, phrases: []string{"审批 时限"}},
		{name: "empty", query: "", wantErr: true},
		{name: "unterminated quote", query: `退款 "流程`, wantErr: true},
		{name: "dangling operator", query: "退款 AND", wantErr: true},
		{name: "leading operator", query: "AND 退款", wantErr: true},
		{name: "unmatched parenthesis", query: "退款 (流程", wantErr: true},
		{name: "operator only", query: "NOT", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := ParseQuery(test.query)
			if test.wantErr {
				if err == nil {
					t.Fatal("expected parse error")
				}
				var parseErr *QueryParseError
				if !errors.As(err, &parseErr) {
					t.Fatalf("error type = %T, want *QueryParseError", err)
				}
				if parseErr.Hint == "" {
					t.Error("parse error has no actionable hint")
				}
				return
			}
			if err != nil {
				t.Fatalf("parse query: %v", err)
			}
			if strings.Join(result.Terms, "|") != strings.Join(test.terms, "|") {
				t.Errorf("terms = %v, want %v", result.Terms, test.terms)
			}
			if strings.Join(result.Phrases, "|") != strings.Join(test.phrases, "|") {
				t.Errorf("phrases = %v, want %v", result.Phrases, test.phrases)
			}
		})
	}
}
