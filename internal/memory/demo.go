package memory

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
)

// DemoResult summarizes the scripted end-to-end scenario.
type DemoResult struct {
	DataDir       string
	Run1ID        string
	Run2ID        string
	ExportFile    string
	ExportID      string
	ConflictCount int
	ImportReport  *ImportReport
	Run2          *MigrationRun
}

// RunDemo executes the full export/migrate/import/rollback scenario against
// dataDir using the bundled local-mock snapshot. It is the CLI demo and a
// executable specification of the task requirements.
func RunDemo(dataDir string, out io.Writer) (*DemoResult, error) {
	logf := func(format string, args ...any) {
		fmt.Fprintf(out, format+"\n", args...)
	}
	svc, err := NewService(dataDir, "memoryctl-demo")
	if err != nil {
		return nil, err
	}
	res := &DemoResult{DataDir: dataDir}

	snap, err := svc.Legacy().Load()
	if err != nil {
		return nil, err
	}
	logf("== 1. 接入本地 mock 旧会话记忆样例并冻结原快照 ==")
	logf("   快照 %s（来源=%s，版本=%s）：%d 个旧会话 / %d 条 v1 样例",
		snap.SnapshotID, snap.Source, snap.Version, len(snap.Sessions), len(snap.Memories))
	for _, sess := range snap.Sessions {
		logf("   - %s %s（%s）", sess.SessionID, sess.Title, sess.UserID)
	}

	if err := SeedPilotScenario(svc); err != nil {
		return nil, err
	}
	logf("")
	logf("== 2. 模拟新结构试点期已有数据（制造字段冲突与删除墓碑） ==")
	logf("   已写入：LEG-002 作用域不一致、LEG-003 内容/有效期不一致；LEG-008 已被用户清除（墓碑）")

	preview, err := svc.PlanMigration()
	if err != nil {
		return nil, err
	}
	logf("")
	logf("== 3. 迁移预览（不写盘） ==")
	logf("   总数=%d 可新增=%d 无变化=%d 冲突记忆=%d 冲突字段=%d 跳过已删除=%d",
		preview.Total, preview.Insert, preview.Unchanged, preview.ConflictMemories,
		preview.ConflictFields, preview.SkippedDeleted)
	for _, it := range preview.Items {
		switch it.Action {
		case "conflict":
			labels := ""
			for _, d := range it.Diffs {
				labels += d.Label + "/" + d.Field + " "
			}
			logf("   [conflict] %s -> %s %s", it.LegacyID, it.MemoryID, labels)
		case "skipped_deleted":
			logf("   [skipped_deleted] %s -> %s", it.LegacyID, it.MemoryID)
		case "insert":
			logf("   [insert] %s -> %s", it.LegacyID, it.MemoryID)
		}
	}

	run1, err := svc.RunMigration()
	if err != nil {
		return nil, err
	}
	res.Run1ID = run1.ID
	res.ConflictCount = run1.ConflictFieldCount
	logf("")
	logf("== 4. 执行 v1 -> v2 迁移（快照/回滚/冲突按版本落 JSON） ==")
	logf("   运行 %s 状态=%s 新增=%d 冲突字段=%d 跳过删除=%d",
		run1.ID, run1.Status, run1.Inserted, run1.ConflictFieldCount, len(run1.SkippedDeleted))
	logf("   原快照归档   %s", run1.SnapshotFile)
	logf("   冲突档案     %s", run1.ConflictArchiveFile)
	logf("   回滚快照     %s", run1.RollbackSnapshotFile)
	for _, c := range run1.Conflicts {
		logf("   [待审] %s %s 字段=%s 现值=%s 候选=%s",
			c.ID, c.MemoryID, c.Field, mustJSON(c.CurrentValue), mustJSON(c.CandidateValue))
	}

	logf("")
	logf("== 5. 冲突字段进入待审并逐项裁决 ==")
	for _, c := range run1.Conflicts {
		var decision, note string
		var value any
		switch {
		case c.MemoryID == "mem_legacy_leg_002" && c.Field == "scope":
			decision, note = "current", "演示：保留新结构会话作用域"
		case c.MemoryID == "mem_legacy_leg_003" && c.Field == "content":
			decision, note = "candidate", "演示：采用旧快照原文"
		case c.MemoryID == "mem_legacy_leg_003" && c.Field == "valid_until":
			decision, note, value = "custom", "演示：人工延长有效期", "2028-01-01T00:00:00Z"
		default:
			decision, note = "current", "演示：默认保留现值"
		}
		if _, err := svc.ResolveConflict(run1.ID, c.ID, decision, value, note); err != nil {
			return nil, err
		}
		logf("   裁决 %s/%s -> %s（%s）", c.MemoryID, c.Field, decision, note)
	}

	pkg, exportFile, err := svc.Export()
	if err != nil {
		return nil, err
	}
	res.ExportID = pkg.ExportID
	res.ExportFile = exportFile
	logf("")
	logf("== 6. 导出长期记忆包（保留作用域/有效期/来源引用） ==")
	logf("   导出包 %s：记忆 %d 条、墓碑 %d 条、校验和 %s…",
		exportFile, len(pkg.Memories), len(pkg.Tombstones), pkg.Checksum[:16])

	tomb, err := svc.DeleteMemory("mem_legacy_leg_004", "演示：用户清除该记忆", "demo-cli")
	if err != nil {
		return nil, err
	}
	logf("")
	logf("== 7. 删除一条记忆后重新导入旧包：已清除内容不得恢复 ==")
	logf("   已删除 %s（%s）并写入墓碑 %s", tomb.MemoryID, tomb.Reason, tomb.DeletedAt)

	run2, err := svc.RunMigration()
	if err != nil {
		return nil, err
	}
	res.Run2ID = run2.ID
	res.Run2 = run2
	logf("")
	logf("== 8. 第二次迁移（制造待审冲突与删除跳过）并演示回滚 ==")
	logf("   第二次运行 %s：冲突字段=%d 跳过删除=%d", run2.ID, run2.ConflictFieldCount, len(run2.SkippedDeleted))
	for _, c := range run2.Conflicts {
		logf("   [待审] %s %s 字段=%s", c.ID, c.MemoryID, c.Field)
	}
	rolled, err := svc.RollbackRun(run2.ID)
	if err != nil {
		return nil, err
	}
	logf("   已回滚 %s -> 状态=%s；恢复记忆=%d 墓碑=%d；快照=%s",
		rolled.ID, rolled.Status, rolled.Rollback.RestoredMemories,
		rolled.Rollback.RestoredTombstones, rolled.Rollback.SnapshotFile)

	report, err := svc.ImportPackage(pkg)
	if err != nil {
		return nil, err
	}
	res.ImportReport = report
	logf("")
	logf("== 9. 重新导入步骤 6 的导出包 ==")
	for _, sk := range report.SkippedDeleted {
		logf("   [拦截] %s 导入结果=skipped_deleted（%s at %s）", sk.MemoryID, sk.Reason, sk.TombstoneAt)
	}
	logf("   导入报告：新增=%d 更新=%d 无变化=%d 拦截已删除=%d 无效=%d 校验和OK=%v",
		report.Added, report.Updated, report.Unchanged, len(report.SkippedDeleted),
		len(report.Invalid), report.ChecksumOK)

	st := svc.Store().StateSnapshot()
	logf("")
	logf("场景结论：导出/迁移/导入完整保留作用域、有效期与来源引用；冲突字段全部留档待审；")
	logf("删除墓碑阻止旧包恢复；回滚快照按 v2 版本 JSON 留档并可一键恢复。")
	logf("最终状态：记忆 %d 条、墓碑 %d 条；数据目录 %s", len(st.Memories), len(st.Tombstones), dataDir)
	logf("")
	logf("控制台：记忆库 http://127.0.0.1:18080/  迁移台 http://127.0.0.1:18080/migrate")
	logf("归档目录 %s", filepath.Join(dataDir, "archive"))
	return res, nil
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}
