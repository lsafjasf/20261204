package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"agentcheckpoint"
)

func main() {
	baseDir := "demo-output"
	if len(os.Args) > 1 {
		baseDir = os.Args[1]
	}

	cp := checkpoint.Checkpoint{
		ID:            "cp-demo",
		SchemaVersion: checkpoint.CurrentSchemaVersion,
		CreatedAt:     time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC),
		Steps: []checkpoint.Step{
			{ID: "s1", Kind: "read", Tool: "fs.read", ReadOnly: true, Input: "notes.md"},
			{ID: "s2", Kind: "search", Tool: "rg", ReadOnly: true, Input: "TODO"},
			{ID: "s3", Kind: "write", Tool: "fs.write", ReadOnly: false, Input: "out.log"},
		},
		ToolResults: []checkpoint.ToolResult{
			{StepID: "s1", Output: "meeting notes"},
			{StepID: "s2", Output: "3 matches"},
			{StepID: "s3", Output: "written"},
		},
		Todos: []checkpoint.Todo{
			{ID: "t1", Title: "inspect notes", Done: true},
			{ID: "t2", Title: "draft summary", Done: false},
		},
	}

	now := time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)
	manager := checkpoint.Manager{
		Provider:   checkpoint.LocalMock{Now: func() time.Time { return now }},
		Summarizer: checkpoint.LocalMock{Now: func() time.Time { return now }},
		Archive:    checkpoint.Archive{Dir: filepath.Join(baseDir, "archive"), Now: func() time.Time { return now }},
		Now:        func() time.Time { return now },
	}

	fmt.Println("== 1. 正常压缩 ==")
	success := manager.Process(cp)
	printJSON(success)

	fmt.Println("== 2. mock 失败：保留原始检查点 ==")
	failing := manager
	failing.Provider = checkpoint.LocalMock{FailEvidence: true}
	printJSON(failing.Process(cp))

	fmt.Println("== 3. 版本不兼容：归档原始检查点 ==")
	badVersion := cp
	badVersion.ID = "cp-demo-bad-version"
	badVersion.SchemaVersion = 99
	printJSON(manager.Process(badVersion))

	fmt.Println("== 4. 恢复：只重放只读步骤，恢复页由结果提供 ==")
	if success.Compressed == nil {
		fmt.Println("no compressed checkpoint to restore")
		os.Exit(1)
	}
	page, err := checkpoint.Restore(*success.Compressed, &checkpoint.DryRunReplayer{})
	if err != nil {
		fmt.Printf("restore error: %v\n", err)
		os.Exit(1)
	}
	printJSON(page)
}

func printJSON(value any) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		fmt.Printf("json error: %v\n", err)
		return
	}
	fmt.Println(string(data))
}
