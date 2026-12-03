package store

import (
	"errors"
	"io/fs"
	"os"

	"factcheck/internal/model"
)

const (
	stateFile    = "state.json"
	eventFile    = "events.log"
	citationFile = "citations.json"
	tmpSuffix    = ".tmp"
)

// Store 把所有核查数据限制在单个工作目录内。
// 使用 Go 1.24 的 os.Root，路径逃逸（../）会直接返回错误。
type Store struct {
	root *os.Root
	dir  string
}

// Open 打开（必要时创建）工作目录。
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Store{root: root, dir: dir}, nil
}

// Dir 返回工作目录绝对路径。
func (s *Store) Dir() string { return s.dir }

// Close 释放根句柄。
func (s *Store) Close() error { return s.root.Close() }

// LoadState 读取核查状态；文件不存在时返回空状态。
func (s *Store) LoadState() (*model.State, error) {
	data, err := s.readFile(stateFile)
	if errors.Is(err, fs.ErrNotExist) {
		return &model.State{Claims: []*model.Claim{}}, nil
	}
	if err != nil {
		return nil, err
	}
	st := &model.State{}
	if err := unmarshal(data, st); err != nil {
		return nil, err
	}
	if st.Claims == nil {
		st.Claims = []*model.Claim{}
	}
	return st, nil
}

// SaveState 原子写入核查状态（支持等级与人工确认时间的唯一维护入口）。
func (s *Store) SaveState(st *model.State) error {
	data, err := marshalIndent(st)
	if err != nil {
		return err
	}
	return s.writeAtomic(stateFile, data)
}

// LoadCitations 读取当前引用片段集；不存在时返回空切片。
func (s *Store) LoadCitations() ([]model.Snippet, error) {
	data, err := s.readFile(citationFile)
	if errors.Is(err, fs.ErrNotExist) {
		return []model.Snippet{}, nil
	}
	if err != nil {
		return nil, err
	}
	var snippets []model.Snippet
	if err := unmarshal(data, &snippets); err != nil {
		return nil, err
	}
	return snippets, nil
}

// SaveCitations 原子写入引用片段集。
func (s *Store) SaveCitations(snippets []model.Snippet) error {
	data, err := marshalIndent(snippets)
	if err != nil {
		return err
	}
	return s.writeAtomic(citationFile, data)
}

// AppendEvent 向仅追加事件日志写入一条事件。
func (s *Store) AppendEvent(ev model.Event) error {
	line, err := marshalLine(ev)
	if err != nil {
		return err
	}
	f, err := s.root.OpenFile(eventFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(line); err != nil {
		return err
	}
	return f.Close()
}

// ReadEvents 读回全部事件，供核查页回放。
func (s *Store) ReadEvents() ([]model.Event, error) {
	data, err := s.readFile(eventFile)
	if errors.Is(err, fs.ErrNotExist) {
		return []model.Event{}, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeLines(data)
}
