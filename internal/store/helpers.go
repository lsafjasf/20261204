package store

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"factcheck/internal/model"
)

func (s *Store) readFile(name string) ([]byte, error) {
	f, err := s.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// writeAtomic 先写临时文件再 rename，保证 JSON 文件不会出现半写状态。
func (s *Store) writeAtomic(name string, data []byte) error {
	tmp := name + tmpSuffix
	f, err := s.root.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	// os.Root.Rename 直到 Go 1.25 才提供；Go 1.24 下用绝对路径原子替换。
	// name/tmp 均为包内固定文件名，不接受外部路径输入。
	return os.Rename(filepath.Join(s.dir, tmp), filepath.Join(s.dir, name))
}

func marshalIndent(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func unmarshal(data []byte, v any) error {
	return json.Unmarshal(data, v)
}

func marshalLine(ev any) ([]byte, error) {
	data, err := json.Marshal(ev)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func decodeLines(data []byte) ([]model.Event, error) {
	events := []model.Event{}
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var ev model.Event
		if err := dec.Decode(&ev); err != nil {
			return nil, err
		}
		events = append(events, ev)
	}
	return events, nil
}
