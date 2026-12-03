package conv

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Manager orchestrates the end-to-end scenario and artifact persistence.
type Manager struct {
	Mock  *MockSource
	Store *Store
	Now   func() time.Time
}

// NewManager wires a mock source directory and an output directory.
func NewManager(mockDir, outDir string) *Manager {
	return &Manager{
		Mock:  NewMockSource(mockDir),
		Store: NewStore(outDir),
		Now:   time.Now,
	}
}

// DemoResult summarizes a full demo run for the CLI and tests.
type DemoResult struct {
	OutDir       string
	Record       CompressionRecord
	LockedFile   LockedMessagesFile
	VersionsFile SummaryVersionsFile
	Incremental  SummaryVersion
	NewMessages  []Message
	PagePath     string
	DiffsPath    string
	LockedPath   string
	VersionsPath string
}

// LockMessage marks message id as user-locked in the in-memory transcript and
// returns the locked entry. Locked messages survive every compression path.
func LockMessage(messages []Message, id, source string, at time.Time) (LockedMessage, error) {
	for i := range messages {
		if messages[i].ID == id {
			messages[i].Locked = true
			return LockedMessage{Message: messages[i], LockedAt: at, LockSource: source}, nil
		}
	}
	return LockedMessage{}, fmt.Errorf("conv: message %s not found", id)
}

// RunDemo executes the scripted end-to-end scenario:
//  1. load all local mock fixtures;
//  2. persist fixture locks and simulate one more user lock (m06);
//  3. run budget-triggered compression (record #1);
//  4. persist diffs / locked / summary-version JSON;
//  5. append new mock messages and recompute only the incremental summary v2;
//  6. regenerate the self-contained diff page.
func (m *Manager) RunDemo() (*DemoResult, error) {
	now := m.Now()
	if err := m.Store.EnsureDir(); err != nil {
		return nil, err
	}

	msgFixture, err := m.Mock.LoadMessages()
	if err != nil {
		return nil, err
	}
	goalsFixture, err := m.Mock.LoadGoals()
	if err != nil {
		return nil, err
	}
	retention, err := m.Mock.LoadRetention()
	if err != nil {
		return nil, err
	}
	candidates, err := m.Mock.LoadCandidates()
	if err != nil {
		return nil, err
	}
	newFixture, err := m.Mock.LoadNewMessages()
	if err != nil {
		return nil, err
	}

	messages := append([]Message(nil), msgFixture.Messages...)

	lockedFile := LockedMessagesFile{UpdatedAt: now, Locked: []LockedMessage{}}
	for _, msg := range messages {
		if msg.Locked {
			lockedFile.Locked = append(lockedFile.Locked, LockedMessage{
				Message:    msg,
				LockedAt:   msg.CreatedAt,
				LockSource: "mock-fixture",
			})
		}
	}

	// Simulate a fresh user lock on an older message that the tail window
	// would otherwise trim; the compressor must keep it verbatim.
	extraLock, err := LockMessage(messages, "m06", "user-demo-lock", now)
	if err != nil {
		return nil, err
	}
	lockedFile.Locked = append(lockedFile.Locked, extraLock)
	lockedFile.Count = len(lockedFile.Locked)
	if err := m.Store.SaveLockedMessages(lockedFile); err != nil {
		return nil, err
	}

	record, err := Compress(CompressInput{
		Messages:    messages,
		Goals:       goalsFixture.Goals,
		Constraints: retention.Constraints,
		Candidates:  candidates.Candidates,
	}, CompressOptions{
		Seq:      1,
		RecordID: "CMP-001",
		Now:      now,
	})
	if err != nil {
		return nil, err
	}

	diffsFile := CompressionDiffFile{
		UpdatedAt: now,
		Count:     1,
		Records:   []CompressionRecord{record},
	}
	if err := m.Store.SaveCompressionDiffs(diffsFile); err != nil {
		return nil, err
	}

	versionsFile := SummaryVersionsFile{
		UpdatedAt: now,
		Count:     1,
		Versions:  []SummaryVersion{record.Summary},
	}
	if err := m.Store.SaveSummaryVersions(versionsFile); err != nil {
		return nil, err
	}

	// New messages arrive: only the summary is incrementally recomputed.
	nextNow := now.Add(2 * time.Minute)
	incremental, err := IncrementalUpdate(record.Summary, newFixture.Messages, nextNow)
	if err != nil {
		return nil, err
	}
	versionsFile.Versions = append(versionsFile.Versions, incremental)
	versionsFile.Count = len(versionsFile.Versions)
	versionsFile.UpdatedAt = nextNow
	if err := m.Store.SaveSummaryVersions(versionsFile); err != nil {
		return nil, err
	}

	pagePath, err := m.RenderPageFromArtifacts(now)
	if err != nil {
		return nil, err
	}

	return &DemoResult{
		OutDir:       m.Store.Dir,
		Record:       record,
		LockedFile:   lockedFile,
		VersionsFile: versionsFile,
		Incremental:  incremental,
		NewMessages:  newFixture.Messages,
		PagePath:     pagePath,
		DiffsPath:    m.Store.Path(FileCompressionDiffs),
		LockedPath:   m.Store.Path(FileLockedMessages),
		VersionsPath: m.Store.Path(FileSummaryVersions),
	}, nil
}

// RunCompress runs one compression over the mock conversation using only the
// fixture-declared locks and rewrites all JSON artifacts plus the page.
func (m *Manager) RunCompress() (CompressionRecord, error) {
	now := m.Now()
	msgFixture, err := m.Mock.LoadMessages()
	if err != nil {
		return CompressionRecord{}, err
	}
	goalsFixture, err := m.Mock.LoadGoals()
	if err != nil {
		return CompressionRecord{}, err
	}
	retention, err := m.Mock.LoadRetention()
	if err != nil {
		return CompressionRecord{}, err
	}
	candidates, err := m.Mock.LoadCandidates()
	if err != nil {
		return CompressionRecord{}, err
	}

	record, err := Compress(CompressInput{
		Messages:    msgFixture.Messages,
		Goals:       goalsFixture.Goals,
		Constraints: retention.Constraints,
		Candidates:  candidates.Candidates,
	}, CompressOptions{Seq: 1, RecordID: "CMP-001", Now: now})
	if err != nil {
		return CompressionRecord{}, err
	}

	lockedFile := LockedMessagesFile{UpdatedAt: now}
	for _, msg := range msgFixture.Messages {
		if msg.Locked {
			lockedFile.Locked = append(lockedFile.Locked, LockedMessage{
				Message: msg, LockedAt: msg.CreatedAt, LockSource: "mock-fixture",
			})
		}
	}
	lockedFile.Count = len(lockedFile.Locked)

	if err := m.Store.SaveLockedMessages(lockedFile); err != nil {
		return CompressionRecord{}, err
	}
	if err := m.Store.SaveCompressionDiffs(CompressionDiffFile{
		UpdatedAt: now, Count: 1, Records: []CompressionRecord{record},
	}); err != nil {
		return CompressionRecord{}, err
	}
	if err := m.Store.SaveSummaryVersions(SummaryVersionsFile{
		UpdatedAt: now, Count: 1, Versions: []SummaryVersion{record.Summary},
	}); err != nil {
		return CompressionRecord{}, err
	}
	if _, err := m.RenderPageFromArtifacts(now); err != nil {
		return CompressionRecord{}, err
	}
	return record, nil
}

// RenderPageFromArtifacts reloads the three JSON artifacts and (re)generates
// the self-contained diff HTML page.
func (m *Manager) RenderPageFromArtifacts(now time.Time) (string, error) {
	diffs, _, err := m.Store.LoadCompressionDiffs()
	if err != nil {
		return "", err
	}
	locked, _, err := m.Store.LoadLockedMessages()
	if err != nil {
		return "", err
	}
	versions, _, err := m.Store.LoadSummaryVersions()
	if err != nil {
		return "", err
	}
	page, err := RenderDiffPage(BuildPageData(diffs, locked, versions, now))
	if err != nil {
		return "", err
	}
	path := m.Store.Path(FileDiffPage)
	if err := m.Store.WriteHTML(FileDiffPage, page); err != nil {
		return "", err
	}
	return path, nil
}

// Serve serves the output directory over HTTP, redirecting "/" to the diff
// page. It uses only net/http from the Go 1.24 standard library.
func (m *Manager) Serve(addr string) error {
	if err := m.Store.EnsureDir(); err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/"+FileDiffPage, http.StatusFound)
			return
		}
		http.FileServer(http.Dir(m.Store.Dir)).ServeHTTP(w, r)
	})
	fmt.Fprintf(os.Stdout, "serving %s at http://%s/diff.html\n", m.Store.Dir, addr)
	return http.ListenAndServe(addr, mux)
}

// DefaultMockDir resolves the mock directory relative to the current working
// directory, falling back to the executable's directory tree.
func DefaultMockDir() string {
	if _, err := os.Stat(filepath.Join("mock", "messages.json")); err == nil {
		return "mock"
	}
	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), "..", "..", "mock")
		if _, err := os.Stat(filepath.Join(candidate, "messages.json")); err == nil {
			return candidate
		}
	}
	return "mock"
}
