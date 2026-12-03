package stream

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// jsonFile 是一个由 JSON 文件维护的小存储，整文件读写，带互斥锁。
type jsonFile[T any] struct {
	mu   sync.Mutex
	path string
	data map[string]T
}

func openJSONFile[T any](path string) (*jsonFile[T], error) {
	f := &jsonFile[T]{path: path, data: map[string]T{}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &f.data); err != nil {
			return nil, fmt.Errorf("解析 %s 失败: %w", path, err)
		}
	}
	return f, nil
}

func (f *jsonFile[T]) flushLocked() error {
	if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(f.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := f.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, f.path)
}

func (f *jsonFile[T]) set(key string, v T) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data[key] = v
	return f.flushLocked()
}

func (f *jsonFile[T]) get(key string) (T, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.data[key]
	return v, ok
}

func (f *jsonFile[T]) delete(key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.data, key)
	return f.flushLocked()
}

func (f *jsonFile[T]) list() []T {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]T, 0, len(f.data))
	for _, v := range f.data {
		out = append(out, v)
	}
	return out
}

// ReorderStore 维护乱序片段：key 为调用 ID，值为按 seq 索引的片段表。
type ReorderStore struct {
	files *jsonFile[map[int]Fragment]
}

func OpenReorderStore(path string) (*ReorderStore, error) {
	f, err := openJSONFile[map[int]Fragment](path)
	if err != nil {
		return nil, err
	}
	return &ReorderStore{files: f}, nil
}

// Put 暂存一个乱序片段；同 seq 重复写入视为重复片段，返回 false。
func (s *ReorderStore) Put(frag Fragment) (bool, error) {
	bucket, _ := s.files.get(frag.CallID)
	if bucket == nil {
		bucket = map[int]Fragment{}
	}
	if _, dup := bucket[frag.Seq]; dup {
		return false, nil
	}
	bucket[frag.Seq] = frag
	return true, s.files.set(frag.CallID, bucket)
}

// Take 取出并删除某调用的指定 seq 片段（用于缺口补齐后回放）。
func (s *ReorderStore) Take(callID string, seq int) (Fragment, bool, error) {
	bucket, ok := s.files.get(callID)
	if !ok {
		return Fragment{}, false, nil
	}
	frag, ok := bucket[seq]
	if !ok {
		return Fragment{}, false, nil
	}
	delete(bucket, seq)
	var err error
	if len(bucket) == 0 {
		err = s.files.delete(callID)
	} else {
		err = s.files.set(callID, bucket)
	}
	return frag, true, err
}

// Drop 清空某调用的全部乱序暂存（隔离或取消时调用）。
func (s *ReorderStore) Drop(callID string) error {
	return s.files.delete(callID)
}

// IsolatedCall 是进入隔离队列的半截调用快照。
type IsolatedCall struct {
	Record   Record     `json:"record"`
	Received []Fragment `json:"received"`
	Reason   string     `json:"reason"`
}

// IsolationQueue 由 JSON 文件维护的半截调用隔离队列。
type IsolationQueue struct {
	files *jsonFile[IsolatedCall]
}

func OpenIsolationQueue(path string) (*IsolationQueue, error) {
	f, err := openJSONFile[IsolatedCall](path)
	if err != nil {
		return nil, err
	}
	return &IsolationQueue{files: f}, nil
}

func (q *IsolationQueue) Add(call IsolatedCall) error {
	return q.files.set(call.Record.CallID, call)
}

func (q *IsolationQueue) Remove(callID string) error {
	return q.files.delete(callID)
}

func (q *IsolationQueue) List() []IsolatedCall {
	return q.files.list()
}
