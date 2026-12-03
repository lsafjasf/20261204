package experiment

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	ErrSessionNotFound = errors.New("session not found")
	ErrVersionNotFound = errors.New("version not found")
)

type VersionOverview struct {
	ID          string    `json:"id"`
	CreatedAt   time.Time `json:"created_at"`
	Note        string    `json:"note"`
	Current     bool      `json:"current"`
	ResultCount int       `json:"result_count"`
	ACount      int       `json:"a_count"`
	BCount      int       `json:"b_count"`
}

type Readback struct {
	Version  ExperimentVersion `json:"version"`
	Report   VersionReport     `json:"report"`
	Results  []Result          `json:"results"`
	Versions []VersionOverview `json:"versions"`
}

type Store struct {
	mu    sync.RWMutex
	path  string
	state State
	now   func() time.Time
}

func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("data path is required")
	}
	s := &Store{
		path: path,
		now:  time.Now,
	}
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		s.state = newState(s.now())
		if err := s.persist(s.state); err != nil {
			return nil, err
		}
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read experiment data: %w", err)
	}
	if err := json.Unmarshal(content, &s.state); err != nil {
		return nil, fmt.Errorf("decode experiment data: %w", err)
	}
	if err := validateState(&s.state); err != nil {
		return nil, fmt.Errorf("invalid experiment data: %w", err)
	}
	return s, nil
}

func newState(now time.Time) State {
	version := defaultVersion(now)
	return State{
		SchemaVersion:  SchemaVersion,
		CreatedAt:      now,
		UpdatedAt:      now,
		CurrentVersion: version.ID,
		Versions:       []ExperimentVersion{version},
		Sessions:       make(map[string]Session),
		Results:        make([]Result, 0),
	}
}

func defaultVersion(now time.Time) ExperimentVersion {
	return ExperimentVersion{
		ID:        "v1",
		CreatedAt: now,
		Note:      "初始对照：混合检索 vs 关键词检索",
		TrafficSplit: map[string]int{
			VariantA: DefaultTrafficPercent,
			VariantB: 100 - DefaultTrafficPercent,
		},
		Configs: map[string]RetrievalConfig{
			VariantA: {
				Name:        "hybrid-v1",
				Strategy:    "hybrid",
				TopK:        DefaultTopK,
				Description: "向量语义与关键词混合召回",
			},
			VariantB: {
				Name:        "lexical-v1",
				Strategy:    "lexical",
				TopK:        DefaultTopK,
				Description: "纯关键词倒排召回",
			},
		},
	}
}

func validateState(state *State) error {
	if state.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported schema version %d", state.SchemaVersion)
	}
	if len(state.Versions) == 0 {
		return errors.New("no experiment versions")
	}
	if state.Sessions == nil {
		state.Sessions = make(map[string]Session)
	}
	if state.Results == nil {
		state.Results = make([]Result, 0)
	}
	if state.CurrentVersion == "" {
		state.CurrentVersion = state.Versions[len(state.Versions)-1].ID
	}
	return nil
}

func (s *Store) persist(state State) error {
	state.UpdatedAt = s.now()
	content, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode experiment data: %w", err)
	}
	content = append(content, '\n')
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(s.path), ".experiments-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary experiment file: %w", err)
	}
	tempName := file.Name()
	defer os.Remove(tempName)
	if _, err := file.Write(content); err != nil {
		file.Close()
		return fmt.Errorf("write experiment data: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync experiment data: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close experiment data: %w", err)
	}
	if err := os.Rename(tempName, s.path); err != nil {
		return fmt.Errorf("replace experiment data: %w", err)
	}
	return nil
}

func (s *Store) persistLocked() error {
	s.state.UpdatedAt = s.now()
	if err := s.persist(s.state); err != nil {
		return err
	}
	return nil
}

func randomID(prefix string) (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate id: %w", err)
	}
	return prefix + hex.EncodeToString(raw[:]), nil
}

func assignmentBucket(userID string) int {
	sum := sha256.Sum256([]byte(strings.TrimSpace(userID)))
	value := uint32(sum[0])<<24 | uint32(sum[1])<<16 | uint32(sum[2])<<8 | uint32(sum[3])
	return int(value % 100)
}

func assignedVariant(bucket, percentA int) string {
	if bucket < percentA {
		return VariantA
	}
	return VariantB
}

func (s *Store) GetOrCreateSession(sessionID, userID string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if sessionID != "" {
		if existing, ok := s.state.Sessions[sessionID]; ok {
			return existing, nil
		}
	}

	id, err := randomID("sess_")
	if err != nil {
		return Session{}, err
	}
	if sessionID == "" {
		sessionID = id
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		userID = "user_" + strings.TrimPrefix(id, "sess_")
	}

	version, err := s.currentVersionLocked()
	if err != nil {
		return Session{}, err
	}
	percentA := version.TrafficSplit[VariantA]
	if percentA <= 0 || percentA >= 100 {
		percentA = DefaultTrafficPercent
	}
	bucket := assignmentBucket(userID)
	session := Session{
		ID:               sessionID,
		UserID:           userID,
		Variant:          assignedVariant(bucket, percentA),
		AssignmentBucket: bucket,
		CreatedAt:        s.now(),
	}
	s.state.Sessions[sessionID] = session
	if err := s.persistLocked(); err != nil {
		delete(s.state.Sessions, sessionID)
		return Session{}, err
	}
	return session, nil
}

func (s *Store) CreateVersion(note string, configA, configB RetrievalConfig, percentA int) (ExperimentVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if percentA <= 0 || percentA >= 100 {
		return ExperimentVersion{}, errors.New("traffic percent for A must be between 1 and 99")
	}
	if err := validateConfig(&configA); err != nil {
		return ExperimentVersion{}, fmt.Errorf("config A: %w", err)
	}
	if err := validateConfig(&configB); err != nil {
		return ExperimentVersion{}, fmt.Errorf("config B: %w", err)
	}
	note = strings.TrimSpace(note)
	if len([]rune(note)) > MaxNoteRunes {
		return ExperimentVersion{}, fmt.Errorf("note exceeds %d characters", MaxNoteRunes)
	}

	id := nextVersionID(s.state.Versions)
	if configA.Name == "" {
		configA.Name = configA.Strategy + "-" + id
	}
	if configB.Name == "" {
		configB.Name = configB.Strategy + "-" + id
	}
	version := ExperimentVersion{
		ID:        id,
		CreatedAt: s.now(),
		Note:      note,
		TrafficSplit: map[string]int{
			VariantA: percentA,
			VariantB: 100 - percentA,
		},
		Configs: map[string]RetrievalConfig{
			VariantA: configA,
			VariantB: configB,
		},
	}
	previousVersion := s.state.CurrentVersion
	s.state.Versions = append(s.state.Versions, version)
	s.state.CurrentVersion = version.ID
	if err := s.persistLocked(); err != nil {
		s.state.Versions = s.state.Versions[:len(s.state.Versions)-1]
		s.state.CurrentVersion = previousVersion
		return ExperimentVersion{}, err
	}
	return version, nil
}

func validateConfig(config *RetrievalConfig) error {
	config.Strategy = strings.ToLower(strings.TrimSpace(config.Strategy))
	if config.Strategy != "hybrid" && config.Strategy != "lexical" {
		return errors.New("strategy must be hybrid or lexical")
	}
	if config.TopK == 0 {
		config.TopK = DefaultTopK
	}
	if config.TopK < 1 || config.TopK > 20 {
		return errors.New("top_k must be between 1 and 20")
	}
	config.Name = strings.TrimSpace(config.Name)
	if len([]rune(config.Name)) > 80 {
		return errors.New("config name exceeds 80 characters")
	}
	config.Description = strings.TrimSpace(config.Description)
	if len([]rune(config.Description)) > 300 {
		return errors.New("config description exceeds 300 characters")
	}
	return nil
}

func nextVersionID(versions []ExperimentVersion) string {
	for i := len(versions) + 1; ; i++ {
		candidate := fmt.Sprintf("v%d", i)
		found := false
		for _, version := range versions {
			if version.ID == candidate {
				found = true
				break
			}
		}
		if !found {
			return candidate
		}
	}
}

func (s *Store) currentVersionLocked() (ExperimentVersion, error) {
	for _, version := range s.state.Versions {
		if version.ID == s.state.CurrentVersion {
			return version, nil
		}
	}
	return ExperimentVersion{}, ErrVersionNotFound
}

func (s *Store) CurrentVersion() (ExperimentVersion, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.currentVersionLocked()
}

func (s *Store) Ask(sessionID, question string) (Result, VersionReport, ExperimentVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, ok := s.state.Sessions[sessionID]
	if !ok {
		return Result{}, VersionReport{}, ExperimentVersion{}, ErrSessionNotFound
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return Result{}, VersionReport{}, ExperimentVersion{}, errors.New("question is required")
	}
	if len([]rune(question)) > MaxQuestionRunes {
		return Result{}, VersionReport{}, ExperimentVersion{}, fmt.Errorf("question exceeds %d characters", MaxQuestionRunes)
	}
	version, err := s.currentVersionLocked()
	if err != nil {
		return Result{}, VersionReport{}, ExperimentVersion{}, err
	}
	config, ok := version.Configs[session.Variant]
	if !ok {
		return Result{}, VersionReport{}, ExperimentVersion{}, fmt.Errorf("missing config for variant %s", session.Variant)
	}
	result, err := mockAnswer(s.now(), session, version, config, question)
	if err != nil {
		return Result{}, VersionReport{}, ExperimentVersion{}, err
	}
	s.state.Results = append(s.state.Results, result)
	if err := s.persistLocked(); err != nil {
		s.state.Results = s.state.Results[:len(s.state.Results)-1]
		return Result{}, VersionReport{}, ExperimentVersion{}, err
	}
	report := buildReport(version, s.state.Results)
	return result, report, version, nil
}

func (s *Store) Readback(versionID string, limit int) (Readback, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	version, err := s.versionLocked(versionID)
	if err != nil {
		return Readback{}, err
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	results := make([]Result, 0, limit)
	for i := len(s.state.Results) - 1; i >= 0 && len(results) < limit; i-- {
		result := s.state.Results[i]
		if result.VersionID == version.ID {
			results = append(results, result)
		}
	}
	return Readback{
		Version:  version,
		Report:   buildReport(version, s.state.Results),
		Results:  results,
		Versions: s.versionOverviewsLocked(),
	}, nil
}

func (s *Store) versionLocked(versionID string) (ExperimentVersion, error) {
	if strings.TrimSpace(versionID) == "" {
		return s.currentVersionLocked()
	}
	for _, version := range s.state.Versions {
		if version.ID == versionID {
			return version, nil
		}
	}
	return ExperimentVersion{}, ErrVersionNotFound
}

func (s *Store) versionOverviewsLocked() []VersionOverview {
	overviews := make([]VersionOverview, 0, len(s.state.Versions))
	for _, version := range s.state.Versions {
		overview := VersionOverview{
			ID:        version.ID,
			CreatedAt: version.CreatedAt,
			Note:      version.Note,
			Current:   version.ID == s.state.CurrentVersion,
		}
		for _, result := range s.state.Results {
			if result.VersionID != version.ID {
				continue
			}
			overview.ResultCount++
			if result.Variant == VariantA {
				overview.ACount++
			} else if result.Variant == VariantB {
				overview.BCount++
			}
		}
		overviews = append(overviews, overview)
	}
	return overviews
}

func (s *Store) ExportJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	content, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode export: %w", err)
	}
	return append(content, '\n'), nil
}

func (s *Store) DataPath() string {
	return s.path
}
