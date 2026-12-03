package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// ErrNotFound 表示记录不存在。
var ErrNotFound = errors.New("记录不存在")

func writeJSONAtomic(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readJSONFile(path string, dst any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}

// JSONFile 是基于单个 JSON 数组文件的通用记录存储，
// 追加时读出全量、原子覆盖，适合本地 mock 场景。
type JSONFile[T any] struct {
	path string
}

func NewJSONFile[T any](path string) *JSONFile[T] {
	return &JSONFile[T]{path: path}
}

func (f *JSONFile[T]) Append(rec T) error {
	var records []T
	if err := readJSONFile(f.path, &records); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	records = append(records, rec)
	return writeJSONAtomic(f.path, records)
}

func (f *JSONFile[T]) Update(id string, rec T, getID func(T) string) error {
	var records []T
	if err := readJSONFile(f.path, &records); err != nil {
		return err
	}
	for i := range records {
		if getID(records[i]) == id {
			records[i] = rec
			return writeJSONAtomic(f.path, records)
		}
	}
	return ErrNotFound
}

func (f *JSONFile[T]) List() ([]T, error) {
	var records []T
	if err := readJSONFile(f.path, &records); err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	return records, nil
}
