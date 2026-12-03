// Package store 负责控制面的 JSON/JSONL 文件留存：
// 批次结果（含期望证据与样本来源）、人工批准后的回归集、
// 隔离记录与只追加的审计事件、导入资料与种子覆盖。
package store

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"kbtestgen/internal/model"
)

// Store 以 dataDir 为根管理全部留存文件。
type Store struct {
	root string
	mu   sync.Mutex // 串行化 JSONL 追加与回归集 upsert
}

// Open 创建数据目录结构并返回 Store。
func Open(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		root = "data"
	}
	dirs := []string{
		root,
		filepath.Join(root, "batches"),
		filepath.Join(root, "regression"),
		filepath.Join(root, "quarantine"),
		filepath.Join(root, "history"),
		filepath.Join(root, "materials"),
		filepath.Join(root, "mock-seeds"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, fmt.Errorf("创建数据目录 %s: %w", d, err)
		}
	}
	return &Store{root: root}, nil
}

// Root 返回数据根目录。
func (s *Store) Root() string { return s.root }

// BatchPath 返回批次 JSON 的绝对/相对路径。
func (s *Store) BatchPath(batchID string) string {
	return filepath.Join(s.root, "batches", "batch-"+batchID+".json")
}

// RegressionPath 返回回归集 JSON 路径。
func (s *Store) RegressionPath() string {
	return filepath.Join(s.root, "regression", "regression.json")
}

// QuarantineLogPath 返回隔离 JSONL 路径。
func (s *Store) QuarantineLogPath() string {
	return filepath.Join(s.root, "quarantine", "quarantine.jsonl")
}

// HistoryLogPath 返回审计事件 JSONL 路径。
func (s *Store) HistoryLogPath() string {
	return filepath.Join(s.root, "history", "events.jsonl")
}

// MaterialsDir 返回导入资料目录。
func (s *Store) MaterialsDir() string { return filepath.Join(s.root, "materials") }

// SeedOverlayDir 返回导入种子覆盖目录。
func (s *Store) SeedOverlayDir() string { return filepath.Join(s.root, "mock-seeds") }

// SaveBatch 原子写入批次结果 JSON。
func (s *Store) SaveBatch(b *model.Batch) error {
	if b == nil || b.ID == "" {
		return errors.New("批次缺少 id")
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.BatchPath(b.ID), data)
}

// LoadBatch 读取批次；不存在返回 os.ErrNotExist 包装。
func (s *Store) LoadBatch(batchID string) (*model.Batch, error) {
	raw, err := os.ReadFile(s.BatchPath(batchID))
	if err != nil {
		return nil, err
	}
	var b model.Batch
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, fmt.Errorf("解析批次 %s: %w", batchID, err)
	}
	return &b, nil
}

// ListBatchIDs 按文件名（含时间戳的批次 ID）排序列出全部批次。
func (s *Store) ListBatchIDs() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(s.root, "batches"))
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "batch-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		ids = append(ids, strings.TrimSuffix(strings.TrimPrefix(name, "batch-"), ".json"))
	}
	sort.Strings(ids)
	return ids, nil
}

// SaveRegression 原子写入回归集。
func (s *Store) SaveRegression(r *model.RegressionSet) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.RegressionPath(), data)
}

// LoadRegression 读取回归集；文件不存在时返回空集合。
func (s *Store) LoadRegression() (*model.RegressionSet, error) {
	raw, err := os.ReadFile(s.RegressionPath())
	if errors.Is(err, os.ErrNotExist) {
		return &model.RegressionSet{Samples: []*model.Sample{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var r model.RegressionSet
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("解析回归集: %w", err)
	}
	if r.Samples == nil {
		r.Samples = []*model.Sample{}
	}
	return &r, nil
}

// AppendQuarantine 追加一条隔离记录到 JSONL。
func (s *Store) AppendQuarantine(rec *model.QuarantineRecord) error {
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return appendJSONL(s.QuarantineLogPath(), line)
}

// ListQuarantine 读取全部隔离记录。
func (s *Store) ListQuarantine() ([]model.QuarantineRecord, error) {
	var out []model.QuarantineRecord
	if err := readJSONL(s.QuarantineLogPath(), func(line []byte) error {
		var rec model.QuarantineRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			return err
		}
		out = append(out, rec)
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// AppendEvent 追加一条审计事件，序号按现有行数单调递增。
func (s *Store) AppendEvent(ev *model.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ev.Seq = s.countJSONLLines(s.HistoryLogPath()) + 1
	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return appendJSONL(s.HistoryLogPath(), line)
}

// ListEvents 读取全部审计事件。
func (s *Store) ListEvents() ([]model.Event, error) {
	var out []model.Event
	if err := readJSONL(s.HistoryLogPath(), func(line []byte) error {
		var ev model.Event
		if err := json.Unmarshal(line, &ev); err != nil {
			return err
		}
		out = append(out, ev)
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveMaterialRaw 保存导入资料原始 JSON，返回写入路径。
func (s *Store) SaveMaterialRaw(fileName string, raw []byte) (string, error) {
	path := filepath.Join(s.MaterialsDir(), sanitizeFileName(fileName))
	if err := writeFileAtomic(path, raw); err != nil {
		return "", err
	}
	return path, nil
}

// SaveSeedOverlay 保存资料包附带的问题种子覆盖文件。
func (s *Store) SaveSeedOverlay(docID string, seeds []*model.Seed) (string, error) {
	sf := model.SeedsFile{Seeds: seeds}
	data, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return "", err
	}
	path := filepath.Join(s.SeedOverlayDir(), sanitizeFileName(docID+".seeds"))
	if err := writeFileAtomic(path, data); err != nil {
		return "", err
	}
	return path, nil
}

func (s *Store) countJSONLLines(path string) int64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	var n int64
	for sc.Scan() {
		if len(bytesTrimSpace(sc.Bytes())) > 0 {
			n++
		}
	}
	return n
}

func appendJSONL(path string, line []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return err
	}
	return nil
}

func readJSONL(path string, emit func([]byte) error) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		line := bytesTrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		if err := emit(append([]byte(nil), line...)); err != nil {
			return err
		}
	}
	return sc.Err()
}

func bytesTrimSpace(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

// writeFileAtomic 同目录临时文件 + rename，保证 JSON 写入原子性。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func sanitizeFileName(name string) string {
	name = filepath.Base(name)
	name = strings.ReplaceAll(name, "..", "_")
	name = strings.ReplaceAll(name, "/", "_")
	if name == "" || name == "." {
		return "material.json"
	}
	if !strings.HasSuffix(name, ".json") {
		name += ".json"
	}
	return name
}
