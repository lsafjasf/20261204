package revoke

import (
	"fmt"
	"os"
	"path/filepath"
)

// BlobStore 是本地 mock 附件内容后端：字节落盘在 data/blobs/<attachmentID>.blob，
// 延迟清理时真正删除文件，使“阻止访问”与“延迟清理”都可被观察和测试。
type BlobStore struct {
	dir string
}

// NewBlobStore 在 dataDir/blobs 下创建 mock 块存储。
func NewBlobStore(dataDir string) (*BlobStore, error) {
	dir := filepath.Join(dataDir, "blobs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create blob dir %q: %w", dir, err)
	}
	return &BlobStore{dir: dir}, nil
}

// Dir 返回块目录。
func (b *BlobStore) Dir() string { return b.dir }

// Path 返回某附件的块文件路径。
func (b *BlobStore) Path(attachmentID string) string {
	return filepath.Join(b.dir, attachmentID+".blob")
}

// Put 写入附件 mock 内容并返回 mock URI。
func (b *BlobStore) Put(attachmentID string, content []byte) (string, error) {
	path := b.Path(attachmentID)
	tmp, err := os.CreateTemp(b.dir, ".blob-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create blob temp: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("write blob: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("sync blob: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close blob: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return "", fmt.Errorf("rename blob: %w", err)
	}
	return "mock-blob://attachments/" + attachmentID, nil
}

// Get 读取附件内容；文件不存在返回 os.ErrNotExist 包装。
func (b *BlobStore) Get(attachmentID string) ([]byte, error) {
	raw, err := os.ReadFile(b.Path(attachmentID))
	if err != nil {
		return nil, fmt.Errorf("read blob %s: %w", attachmentID, err)
	}
	return raw, nil
}

// Delete 删除附件块；文件已不存在视为成功（幂等清理）。
func (b *BlobStore) Delete(attachmentID string) error {
	err := os.Remove(b.Path(attachmentID))
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("delete blob %s: %w", attachmentID, err)
	}
	return nil
}

// Exists 报告块文件是否仍在。
func (b *BlobStore) Exists(attachmentID string) bool {
	_, err := os.Stat(b.Path(attachmentID))
	return err == nil
}
