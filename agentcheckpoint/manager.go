package checkpoint

import (
	"fmt"
	"time"
)

// Outcome 描述一次压缩处理的结果。
type Outcome struct {
	Status           string                `json:"status"`
	Compressed       *CompressedCheckpoint `json:"compressed,omitempty"`
	SummaryPath      string                `json:"summary_path,omitempty"`
	CompressedPath   string                `json:"compressed_path,omitempty"`
	OriginalPath     string                `json:"original_path,omitempty"`
	IncompatiblePath string                `json:"incompatible_path,omitempty"`
	Error            string                `json:"error,omitempty"`
}

// Manager 编排检查点压缩、mock 调用与归档。
type Manager struct {
	Provider EvidenceProvider
	Summarizer
	Archive Archive
	Now     func() time.Time
}

func (m Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// Process 执行完整压缩流程。
// 版本不兼容或压缩失败时，原始检查点会被保留并归档为 JSON。
func (m Manager) Process(cp Checkpoint) Outcome {
	if err := CheckVersion(cp.SchemaVersion); err != nil {
		path, archiveErr := m.Archive.SaveIncompatible(cp, err)
		out := Outcome{
			Status: "incompatible",
			Error:  err.Error(),
		}
		if archiveErr == nil {
			out.IncompatiblePath = path
			out.OriginalPath = path
		} else {
			out.Error = fmt.Sprintf("%s; archive failed: %v", err, archiveErr)
		}
		return out
	}

	evidence, err := m.Provider.NextStepEvidence(cp)
	if err != nil {
		return m.retainOriginal(cp, "evidence_provider_failure", err)
	}
	summary, err := m.Summarizer.Summarize(cp, evidence)
	if err != nil {
		return m.retainOriginal(cp, "summary_failure", err)
	}

	payload, err := Compress(cp)
	if err != nil {
		return m.retainOriginal(cp, "compression_failure", err)
	}

	compressed := CompressedCheckpoint{
		ID:            cp.ID,
		SchemaVersion: cp.SchemaVersion,
		CreatedAt:     cp.CreatedAt,
		CompressedAt:  m.now(),
		Payload:       payload,
		Evidence:      evidence,
		Summary:       summary,
	}

	summaryPath, err := m.Archive.SaveSummary(summary)
	if err != nil {
		return m.retainOriginal(cp, "summary_archive_failure", err)
	}
	compressedPath, err := m.Archive.SaveCompressed(compressed)
	if err != nil {
		return m.retainOriginal(cp, "compressed_archive_failure", err)
	}

	return Outcome{
		Status:         "compressed",
		Compressed:     &compressed,
		SummaryPath:    summaryPath,
		CompressedPath: compressedPath,
	}
}

func (m Manager) retainOriginal(cp Checkpoint, reason string, cause error) Outcome {
	path, archiveErr := m.Archive.SaveOriginal(cp, reason)
	out := Outcome{Status: "retained_original", OriginalPath: path}
	if archiveErr != nil {
		out.Error = fmt.Sprintf("%v; archive failed: %v", cause, archiveErr)
		return out
	}
	out.Error = fmt.Sprintf("%s: %v", reason, cause)
	return out
}
