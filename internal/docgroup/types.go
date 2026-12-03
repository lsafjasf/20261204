// Package docgroup merges retrieval hits from multiple knowledge indexes into
// stable document groups. Hits that are exact copies, translations or different
// versions of the same document collapse into one group, while version
// differences and every originating index source remain visible. Erroneous
// merges can be split again and the original sources restored.
//
// The package only depends on the Go 1.24 standard library.
package docgroup

import "context"

// Document is a single retrieval hit returned by one knowledge index.
type Document struct {
	// DocID identifies the document inside its index.
	DocID string `json:"docId"`
	// LineageID links different versions of the same document.
	LineageID string `json:"lineageId,omitempty"`
	// TranslationGroupID links the same content in different languages.
	TranslationGroupID string `json:"translationGroupId,omitempty"`
	// ContentHash identifies byte-identical content across indexes.
	ContentHash string `json:"contentHash,omitempty"`
	Version     string `json:"version,omitempty"`
	Lang        string `json:"lang"`
	Title       string `json:"title"`
	// IndexSource is the knowledge index that produced this hit.
	IndexSource string  `json:"indexSource"`
	Score       float64 `json:"score"`
	Location    string  `json:"location,omitempty"`
}

// MemberKey is the stable identity of one concrete retrieval hit.
func (d Document) MemberKey() string {
	return d.IndexSource + "/" + d.DocID + "/" + d.Version + "/" + d.Lang
}

// GroupMember is a retrieval hit as exposed inside a document group.
type GroupMember struct {
	Key         string `json:"key"`
	DocID       string `json:"docId"`
	Title       string `json:"title"`
	Version     string `json:"version"`
	Lang        string `json:"lang"`
	IndexSource string `json:"indexSource"`
	ContentHash string `json:"contentHash,omitempty"`
	// Role is original, copy, translation or version.
	Role     string  `json:"role"`
	Score    float64 `json:"score"`
	Location string  `json:"location,omitempty"`
}

// VersionInfo keeps every distinct version visible after deduplication.
type VersionInfo struct {
	Version      string   `json:"version"`
	Languages    []string `json:"languages"`
	IndexSources []string `json:"indexSources"`
	MemberKeys   []string `json:"memberKeys"`
}

// Evidence is the key supporting evidence chosen for a document group.
type Evidence struct {
	EvidenceID string  `json:"evidenceId"`
	DocID      string  `json:"docId"`
	Snippet    string  `json:"snippet"`
	Score      float64 `json:"score"`
	Provider   string  `json:"provider"`
}

// DocumentGroup is a stable group of copy/translation/version hits.
type DocumentGroup struct {
	GroupID   string `json:"groupId"`
	LineageID string `json:"lineageId,omitempty"`
	Title     string `json:"title"`
	// Titles retains every distinct title seen in the group.
	Titles []string `json:"titles"`
	// Languages are the distinct languages, sorted.
	Languages []string `json:"languages"`
	// Versions are distinct versions, newest first.
	Versions     []VersionInfo `json:"versions"`
	IndexSources []string      `json:"indexSources"`
	Members      []GroupMember `json:"members"`
	MemberCount  int           `json:"memberCount"`
	// HasVersionDiff is true when the group spans more than one version.
	HasVersionDiff bool      `json:"hasVersionDiff"`
	KeyEvidence    *Evidence `json:"keyEvidence,omitempty"`
}

// EvidenceProvider supplies key evidence for a group from a local mock.
type EvidenceProvider interface {
	EvidenceFor(ctx context.Context, group *DocumentGroup) (*Evidence, error)
}

// DocumentSource supplies retrieval hits (in production backed by a local mock).
type DocumentSource interface {
	LoadDocuments(ctx context.Context) ([]Document, error)
}
