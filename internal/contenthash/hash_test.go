package contenthash

import (
	"testing"

	"github.com/lsafjasf/20261204/indexhealth/internal/model"
)

func TestSHA256Vectors(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
		{"abc", "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
	}
	for _, tc := range cases {
		if got := String(tc.in); got != tc.want {
			t.Errorf("String(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
	if String("索引健康检查") != SHA256Hex([]byte("索引健康检查")) {
		t.Fatal("String must equal SHA256Hex over UTF-8 bytes")
	}
}

func TestSegmentChecksumStableAndSensitive(t *testing.T) {
	docs := map[string]model.IndexDocument{
		"doc-1": {Hash: "hash-a"},
		"doc-2": {Hash: "hash-b"},
	}
	first := SegmentChecksum([]string{"doc-2", "doc-1"}, docs)
	second := SegmentChecksum([]string{"doc-1", "doc-2"}, docs)
	if first != second {
		t.Fatalf("checksum must be order independent: %s vs %s", first, second)
	}
	changed := map[string]model.IndexDocument{
		"doc-1": {Hash: "hash-changed"},
		"doc-2": {Hash: "hash-b"},
	}
	if SegmentChecksum([]string{"doc-1", "doc-2"}, changed) == first {
		t.Fatal("checksum must change when a document hash changes")
	}
	if len(first) != 64 {
		t.Fatalf("expected sha256 hex length 64, got %d", len(first))
	}
}
