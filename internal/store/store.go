// Package store 负责服务结果、映射历史与缺失/冲突报告的 JSON 文件留存。
package store

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"fieldnormalizer/internal/model"
)

const (
	stateFile      = "state/results.json"
	missingReport  = "reports/missing.json"
	conflictReport = "reports/conflicts.json"
	eventsLog      = "history/mapping_events.jsonl"
	runsLog        = "history/runs.jsonl"
)

// Store 管理 dataDir 下的全部 JSON/JSONL 持久化文件。
type Store struct {
	dir string
	mu  sync.Mutex

	state    *model.State
	eventSeq int64
}

// New 打开（或初始化）数据目录并载入已有状态与事件序号。
func New(dataDir string) (*Store, error) {
	s := &Store{dir: dataDir, state: &model.State{
		Specs:     map[string]*model.Spec{},
		Documents: map[string]*model.UnifiedDocument{},
	}}
	for _, sub := range []string{"state", "reports", "history"} {
		if err := os.MkdirAll(filepath.Join(dataDir, sub), 0o755); err != nil {
			return nil, fmt.Errorf("创建数据目录 %s 失败: %w", sub, err)
		}
	}
	if err := s.loadState(); err != nil {
		return nil, err
	}
	if n, err := countLines(filepath.Join(dataDir, eventsLog)); err == nil {
		s.eventSeq = n
	}
	return s, nil
}

// Dir 返回数据目录。
func (s *Store) Dir() string { return s.dir }

// Path 返回数据目录内相对路径对应的绝对路径。
func (s *Store) Path(rel string) string { return filepath.Join(s.dir, rel) }

// State 返回当前状态指针（调用方应在 Service 锁内使用）。
func (s *Store) State() *model.State { return s.state }

func (s *Store) loadState() error {
	raw, err := os.ReadFile(filepath.Join(s.dir, stateFile))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("读取状态文件失败: %w", err)
	}
	var st model.State
	if err := json.Unmarshal(raw, &st); err != nil {
		return fmt.Errorf("解析状态文件失败: %w", err)
	}
	if st.Specs == nil {
		st.Specs = map[string]*model.Spec{}
	}
	if st.Documents == nil {
		st.Documents = map[string]*model.UnifiedDocument{}
	}
	s.state = &st
	return nil
}

// SaveState 原子写入当前服务结果状态。
func (s *Store) SaveState() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSONAtomic(filepath.Join(s.dir, stateFile), s.state)
}

// WriteReports 覆盖写入最新缺失/冲突报告 JSON（历史映射另存于 JSONL，不被覆盖）。
func (s *Store) WriteReports(missing *model.MissingReport, conflicts *model.ConflictReport) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := writeJSONAtomic(filepath.Join(s.dir, missingReport), missing); err != nil {
		return err
	}
	return writeJSONAtomic(filepath.Join(s.dir, conflictReport), conflicts)
}

// AppendEvents 把映射决策作为不可变事件追加到 JSONL，并分配单调序号。
func (s *Store) AppendEvents(events []model.MappingEvent) error {
	if len(events) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.OpenFile(filepath.Join(s.dir, eventsLog), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("打开映射历史日志失败: %w", err)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for i := range events {
		s.eventSeq++
		events[i].Seq = s.eventSeq
		if err := enc.Encode(events[i]); err != nil {
			return fmt.Errorf("追加映射事件失败: %w", err)
		}
	}
	return nil
}

// AppendRun 追加一次运行摘要到 runs.jsonl。
func (s *Store) AppendRun(run model.RunSummary) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.OpenFile(filepath.Join(s.dir, runsLog), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("打开运行日志失败: %w", err)
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(run)
}

// ReadEvents 读取全部映射历史事件（可选按文档过滤）。
func (s *Store) ReadEvents(docID string) ([]model.MappingEvent, error) {
	f, err := os.Open(filepath.Join(s.dir, eventsLog))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []model.MappingEvent
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev model.MappingEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			return nil, fmt.Errorf("解析历史事件失败: %w", err)
		}
		if docID == "" || ev.DocID == docID {
			out = append(out, ev)
		}
	}
	return out, scanner.Err()
}

// ReadRuns 读取全部运行摘要。
func (s *Store) ReadRuns() ([]model.RunSummary, error) {
	f, err := os.Open(filepath.Join(s.dir, runsLog))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []model.RunSummary
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var run model.RunSummary
		if err := json.Unmarshal(line, &run); err != nil {
			return nil, fmt.Errorf("解析运行日志失败: %w", err)
		}
		out = append(out, run)
	}
	return out, scanner.Err()
}

// ReadMissingReport 读取留存的缺失报告 JSON 文件。
func (s *Store) ReadMissingReport() (*model.MissingReport, error) {
	var rep model.MissingReport
	if err := readJSON(filepath.Join(s.dir, missingReport), &rep); err != nil {
		return nil, err
	}
	return &rep, nil
}

// ReadConflictReport 读取留存的冲突报告 JSON 文件。
func (s *Store) ReadConflictReport() (*model.ConflictReport, error) {
	var rep model.ConflictReport
	if err := readJSON(filepath.Join(s.dir, conflictReport), &rep); err != nil {
		return nil, err
	}
	return &rep, nil
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func writeJSONAtomic(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("替换 %s 失败: %w", path, err)
	}
	return nil
}

func countLines(path string) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var n int64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		if len(scanner.Bytes()) > 0 {
			n++
		}
	}
	return n, scanner.Err()
}
