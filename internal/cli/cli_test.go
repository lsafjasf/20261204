package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lsafjasf/20261204/longconv/internal/cli"
	"github.com/lsafjasf/20261204/longconv/internal/conv"
)

func repoMockDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join("..", "..", "mock")
	if _, err := os.Stat(filepath.Join(dir, "messages.json")); err != nil {
		t.Fatalf("mock dir not found at %s: %v", dir, err)
	}
	return dir
}

func TestRunDemoEndToEnd(t *testing.T) {
	out := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := cli.Run([]string{"demo", "-mock", repoMockDir(t), "-out", out}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("demo exit code=%d\nstderr:\n%s\nstdout:\n%s", code, stderr.String(), stdout.String())
	}

	for _, name := range []string{
		conv.FileCompressionDiffs, conv.FileLockedMessages, conv.FileSummaryVersions, conv.FileDiffPage,
	} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Errorf("expected artifact %s: %v", name, err)
		}
	}

	store := conv.NewStore(out)
	diffs, ok, err := store.LoadCompressionDiffs()
	if err != nil || !ok || len(diffs.Records) != 1 {
		t.Fatalf("diffs artifact invalid: ok=%v err=%v", ok, err)
	}
	record := diffs.Records[0]
	if !containsString(record.LockedKeptIDs, "m01") || !containsString(record.LockedKeptIDs, "m06") {
		t.Errorf("demo locks not both kept: %v", record.LockedKeptIDs)
	}
	if record.Summary.CandidateID != "SUM-C2" {
		t.Errorf("candidate = %q, want SUM-C2", record.Summary.CandidateID)
	}

	versions, ok, err := store.LoadSummaryVersions()
	if err != nil || !ok || len(versions.Versions) != 2 {
		t.Fatalf("versions artifact invalid: ok=%v err=%v", ok, err)
	}
	v2 := versions.Versions[1]
	if !v2.Incremental || v2.RecomputedScope != conv.ScopeDelta || v2.Version != 2 {
		t.Fatalf("second version must be incremental delta v2: %+v", v2)
	}
	if strings.Join(v2.AddedMessageIDs, ",") != "m24,m25,m26" {
		t.Errorf("v2 added ids = %v", v2.AddedMessageIDs)
	}

	page, err := os.ReadFile(filepath.Join(out, conv.FileDiffPage))
	if err != nil {
		t.Fatal(err)
	}
	html := string(page)
	if !strings.Contains(html, `class="row op-delete"`) || !strings.Contains(html, "增量补充 v2") {
		t.Error("diff page missing diff rows or incremental summary text")
	}

	if !strings.Contains(stdout.String(), "差异页面:") || !strings.Contains(stdout.String(), "summary_versions.json") {
		t.Errorf("stdout should list artifact paths:\n%s", stdout.String())
	}
}

func TestRunPageRegenerationAndUnknownCommand(t *testing.T) {
	out := t.TempDir()
	mock := repoMockDir(t)
	var out1, err1 bytes.Buffer
	if code := cli.Run([]string{"compress", "-mock", mock, "-out", out}, &out1, &err1); code != 0 {
		t.Fatalf("compress code=%d stderr=%s", code, err1.String())
	}
	if _, err := os.Stat(filepath.Join(out, conv.FileDiffPage)); err != nil {
		t.Fatalf("compress should write page: %v", err)
	}

	var stdout, stderr bytes.Buffer
	if code := cli.Run([]string{"page", "-out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("page code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), conv.FileDiffPage) {
		t.Errorf("page command output should mention %s: %s", conv.FileDiffPage, stdout.String())
	}

	var badOut, badErr bytes.Buffer
	if code := cli.Run([]string{"bogus"}, &badOut, &badErr); code != 2 {
		t.Errorf("unknown command exit = %d, want 2", code)
	}
}

func containsString(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}
