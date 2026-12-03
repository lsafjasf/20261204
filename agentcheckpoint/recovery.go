package checkpoint

import "fmt"

// ReplayedStep 记录一个被重放（或被跳过）的步骤。
type ReplayedStep struct {
	StepID string `json:"step_id"`
	Tool   string `json:"tool"`
	Action string `json:"action"`
	Reason string `json:"reason,omitempty"`
}

// RecoveryResult 即“恢复页”，由恢复流程的结果直接提供。
type RecoveryResult struct {
	CheckpointID   string         `json:"checkpoint_id"`
	RestoredAt     string         `json:"restored_at"`
	Replayed       []ReplayedStep `json:"replayed"`
	Skipped        []ReplayedStep `json:"skipped"`
	RecoveredTodos []Todo         `json:"recovered_todos"`
	Evidence       []Evidence     `json:"evidence"`
}

// Replayer 抽象只读步骤重放器；默认实现只模拟无副作用的读取。
type Replayer interface {
	ReplayReadOnly(step Step, result ToolResult) error
}

// DryRunReplayer 是本地模拟重放器：不执行任何有副作用的操作。
type DryRunReplayer struct {
	Calls []string
}

func (d *DryRunReplayer) ReplayReadOnly(step Step, _ ToolResult) error {
	if !step.ReadOnly {
		return fmt.Errorf("step %s is not read-only", step.ID)
	}
	d.Calls = append(d.Calls, step.ID)
	return nil
}

// Restore 解压检查点并仅重放只读步骤；有副作用的步骤只跳过不重放。
func Restore(cc CompressedCheckpoint, replayer Replayer) (RecoveryResult, error) {
	if err := CheckVersion(cc.SchemaVersion); err != nil {
		return RecoveryResult{}, err
	}

	steps, results, todos, err := Decompress(cc.Payload)
	if err != nil {
		return RecoveryResult{}, fmt.Errorf("restore decompress: %w", err)
	}

	resultByStep := make(map[string]ToolResult, len(results))
	for _, result := range results {
		resultByStep[result.StepID] = result
	}

	page := RecoveryResult{
		CheckpointID:   cc.ID,
		RestoredAt:     cc.CompressedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
		RecoveredTodos: todos,
		Evidence:       cc.Evidence,
	}

	for _, step := range steps {
		if !step.ReadOnly {
			page.Skipped = append(page.Skipped, ReplayedStep{
				StepID: step.ID,
				Tool:   step.Tool,
				Action: "skip",
				Reason: "side-effecting step is not replayed after restore",
			})
			continue
		}
		if err := replayer.ReplayReadOnly(step, resultByStep[step.ID]); err != nil {
			return RecoveryResult{}, fmt.Errorf("replay step %s: %w", step.ID, err)
		}
		page.Replayed = append(page.Replayed, ReplayedStep{
			StepID: step.ID,
			Tool:   step.Tool,
			Action: "replayed",
		})
	}
	return page, nil
}
