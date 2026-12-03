package main

import (
	"flag"
	"testing"
)

func TestParseFlagsInterspersed(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	dataDir := fs.String("data", "default-data", "")
	asJSON := fs.Bool("json", false, "")

	// 位置参数在前、flag 在后，且字符串 flag 的值正确消费。
	err := parseFlagsInterspersed(fs, []string{
		"mock/incoming/x.json", "--data", "/tmp/xyz", "--json",
	})
	if err != nil {
		t.Fatal(err)
	}
	if *dataDir != "/tmp/xyz" {
		t.Fatalf("data = %q", *dataDir)
	}
	if !*asJSON {
		t.Fatal("bool flag --json 应被解析")
	}
	if args := fs.Args(); len(args) != 1 || args[0] != "mock/incoming/x.json" {
		t.Fatalf("位置参数保留错误: %v", args)
	}
}

func TestSplitCommaAcceptsChineseComma(t *testing.T) {
	got := splitComma("billing，onboarding, security")
	want := []string{"billing", "onboarding", "security"}
	if len(got) != len(want) {
		t.Fatalf("splitComma = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("splitComma[%d] = %q, want %q (full=%v)", i, got[i], want[i], got)
		}
	}
}
