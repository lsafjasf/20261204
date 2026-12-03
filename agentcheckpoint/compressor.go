package checkpoint

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
)

// Compress 使用 Go 标准库（encoding/json + compress/gzip）压缩历史数据。
func Compress(cp Checkpoint) ([]byte, error) {
	bundle := compressedBundle{
		Steps:       cp.Steps,
		ToolResults: cp.ToolResults,
		Todos:       cp.Todos,
	}
	raw, err := json.Marshal(bundle)
	if err != nil {
		return nil, fmt.Errorf("marshal checkpoint bundle: %w", err)
	}

	var buf bytes.Buffer
	writer := gzip.NewWriter(&buf)
	if _, err := writer.Write(raw); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("gzip write: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("gzip close: %w", err)
	}
	return buf.Bytes(), nil
}

// Decompress 还原压缩载荷，同样仅依赖标准库。
func Decompress(payload []byte) (steps []Step, results []ToolResult, todos []Todo, err error) {
	reader, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("gzip open: %w", err)
	}
	defer reader.Close()

	raw, err := io.ReadAll(reader)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("gzip read: %w", err)
	}
	if err := reader.Close(); err != nil {
		return nil, nil, nil, fmt.Errorf("gzip reader close: %w", err)
	}

	var bundle compressedBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return nil, nil, nil, fmt.Errorf("unmarshal checkpoint bundle: %w", err)
	}
	return bundle.Steps, bundle.ToolResults, bundle.Todos, nil
}
