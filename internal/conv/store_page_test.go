package conv_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lsafjasf/20261204/longconv/internal/conv"
)

func TestStoreJSONRoundTripAndPage(t *testing.T) {
	out := t.TempDir()
	store := conv.NewStore(out)

	record := runMockCompression(t, "m06")
	fx := loadMockFixtures(t)
	v2, err := conv.IncrementalUpdate(record.Summary, fx.NewMessages, fixedNow.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	lockedFile := conv.LockedMessagesFile{UpdatedAt: fixedNow, Count: 2, Locked: []conv.LockedMessage{
		{Message: mustMessage(t, fx.Messages, "m01"), LockedAt: fixedNow, LockSource: "mock-fixture"},
		{Message: mustMessage(t, fx.Messages, "m06"), LockedAt: fixedNow, LockSource: "user-demo-lock"},
	}}
	diffsFile := conv.CompressionDiffFile{UpdatedAt: fixedNow, Count: 1, Records: []conv.CompressionRecord{record}}
	versionsFile := conv.SummaryVersionsFile{UpdatedAt: fixedNow, Count: 2, Versions: []conv.SummaryVersion{record.Summary, v2}}

	if err := store.SaveLockedMessages(lockedFile); err != nil {
		t.Fatalf("save locked: %v", err)
	}
	if err := store.SaveCompressionDiffs(diffsFile); err != nil {
		t.Fatalf("save diffs: %v", err)
	}
	if err := store.SaveSummaryVersions(versionsFile); err != nil {
		t.Fatalf("save versions: %v", err)
	}

	for _, name := range []string{conv.FileLockedMessages, conv.FileCompressionDiffs, conv.FileSummaryVersions} {
		info, err := os.Stat(filepath.Join(out, name))
		if err != nil {
			t.Errorf("artifact %s missing: %v", name, err)
			continue
		}
		if info.Mode().Perm() != 0o644 {
			t.Errorf("%s perm = %o, want 0644", name, info.Mode().Perm())
		}
	}
	if entries, _ := os.ReadDir(out); len(entries) != 3 {
		t.Errorf("expected exactly 3 JSON artifacts, got %d entries: %v", len(entries), entries)
	}

	loadedDiffs, ok, err := store.LoadCompressionDiffs()
	if err != nil || !ok {
		t.Fatalf("reload diffs ok=%v err=%v", ok, err)
	}
	if loadedDiffs.Count != 1 || loadedDiffs.Records[0].ID != record.ID {
		t.Fatal("diffs round-trip mismatch")
	}
	loadedLocked, ok, err := store.LoadLockedMessages()
	if err != nil || !ok || loadedLocked.Count != 2 {
		t.Fatalf("locked round-trip ok=%v err=%v", ok, err)
	}
	loadedVersions, ok, err := store.LoadSummaryVersions()
	if err != nil || !ok || loadedVersions.Count != 2 || loadedVersions.Versions[1].Version != 2 {
		t.Fatalf("versions round-trip ok=%v err=%v", ok, err)
	}

	page, err := conv.RenderDiffPage(conv.BuildPageData(loadedDiffs, loadedLocked, loadedVersions, fixedNow))
	if err != nil {
		t.Fatalf("render page: %v", err)
	}
	html := string(page)
	for _, want := range []string{
		"长对话压缩 · 前后差异页",
		`class="row op-delete"`,
		`class="row op-insert"`,
		"CMP-TEST",
		"SUM-C2",
		"HC-05",
		"m06",
		"摘要 v2 全文",
		"用户锁定消息",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("diff page missing %q", want)
		}
	}
	for _, banned := range []string{"<script", `src="http`, `href="http`, "cdn.jsdelivr", "unpkg.com"} {
		if strings.Contains(strings.ToLower(html), strings.ToLower(banned)) {
			t.Errorf("diff page must be self-contained, found external reference %q", banned)
		}
	}
}

func TestLoadMissingArtifactsReturnsFalse(t *testing.T) {
	store := conv.NewStore(t.TempDir())
	var f conv.CompressionDiffFile
	ok, err := store.ReadJSON(conv.FileCompressionDiffs, &f)
	if err != nil {
		t.Fatalf("missing file should not error: %v", err)
	}
	if ok {
		t.Error("missing artifact should report ok=false")
	}
}

func mustMessage(t *testing.T, msgs []conv.Message, id string) conv.Message {
	t.Helper()
	for _, m := range msgs {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("message %s not found", id)
	return conv.Message{}
}
