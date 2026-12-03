// Package plan turns the difference ledger into an ordered rebuild plan.
package plan

import (
	"fmt"
	"sort"
	"time"

	"github.com/lsafjasf/20261204/indexhealth/internal/model"
)

// StepTemplate defines one stable plan step and the diff kinds it resolves.
type StepTemplate struct {
	ID     string
	Action string
	Title  string
	Target string
	Detail string
	CLI    string
	Kinds  []model.DiffKind
	Repair bool
}

// Templates is the canonical rebuild ordering: structural layout first,
// then content/permissions, then fragment cleanup, finally gate + switch.
var Templates = []StepTemplate{
	{
		ID: "P-01", Action: "reconcile_shards", Title: "核对并重建分片拓扑", Target: "index/manifest.json#shards",
		Detail: "按 corpus/topology.json 移除多余分片、补齐缺失分片，并重算 shard_count。",
		CLI:    "indexhealth repair --plan", Repair: true,
		Kinds: []model.DiffKind{model.KindShardCount},
	},
	{
		ID: "P-02", Action: "reconcile_documents", Title: "补齐缺失文档与片段成员", Target: "index/manifest.json#documents",
		Detail: "把语料中未入索引的文档写入清单，并按拓扑归入对应分片与片段，重写片段文件。",
		CLI:    "indexhealth repair --plan", Repair: true,
		Kinds: []model.DiffKind{model.KindDocCount, model.KindSegmentMembership},
	},
	{
		ID: "P-03", Action: "rehash_content", Title: "重算内容哈希并更新索引", Target: "index/manifest.json#documents[*].hash",
		Detail: "使用 crypto/sha256 按语料正文重算哈希，更新过期记录与片段校验和；mock 比对结论作为佐证。",
		CLI:    "indexhealth repair --plan", Repair: true,
		Kinds: []model.DiffKind{model.KindContentHash},
	},
	{
		ID: "P-04", Action: "sync_permissions", Title: "同步权限标签", Target: "index/manifest.json#documents[*].labels",
		Detail: "以语料权限标签为准，补齐缺失标签并移除失效标签。",
		CLI:    "indexhealth repair --plan", Repair: true,
		Kinds: []model.DiffKind{model.KindPermissionLabel},
	},
	{
		ID: "P-05", Action: "restore_segments", Title: "重建缺失片段文件", Target: "index/segments/*.seg.json",
		Detail: "依据拓扑成员与清单哈希重新生成被引用但缺失的片段文件。",
		CLI:    "indexhealth repair --plan", Repair: true,
		Kinds: []model.DiffKind{model.KindMissingSegment},
	},
	{
		ID: "P-06", Action: "remove_orphans", Title: "清理孤儿片段", Target: "index/segments/*",
		Detail: "删除磁盘存在但未被任何分片引用的孤儿片段文件。",
		CLI:    "indexhealth repair --plan", Repair: true,
		Kinds: []model.DiffKind{model.KindOrphanSegment},
	},
	{
		ID: "P-07", Action: "validate_gate", Title: "执行切换前三元校验", Target: "gate: doc_count + segment_count + content_hash",
		Detail: "重新对比文档数、片段（片段文件）数与内容哈希，并确认本地 mock 比对全部 equal。",
		CLI:    "indexhealth validate", Repair: false,
		Kinds: nil,
	},
	{
		ID: "P-08", Action: "switch_active", Title: "原子切换活动索引", Target: "state/active.json",
		Detail: "闸门全部通过后，以临时文件+rename 原子更新活动指针并写入切换回执；任一不通过则拒绝切换。",
		CLI:    "indexhealth switch", Repair: false,
		Kinds: nil,
	},
}

// KindOrder gives the execution rank used by bulk repair.
func KindOrder(k model.DiffKind) int {
	for i, t := range Templates {
		for _, kind := range t.Kinds {
			if kind == k {
				return i
			}
		}
	}
	return len(Templates)
}

// Build constructs the plan from the ledger. Steps whose mapped diffs are
// all fixed are marked done; templates with no related diff are omitted
// except the final gate/switch steps.
func Build(ledger *model.DifferencesFile, gateOK, switched bool) *model.RebuildPlan {
	now := time.Now().UTC()
	plan := &model.RebuildPlan{
		PlanID:      "PLAN-" + now.Format("20060102-150405"),
		GeneratedAt: now,
		Root:        ledger.Root,
	}
	openCount := 0
	for _, d := range ledger.Diffs {
		if d.Status == model.DiffOpen {
			openCount++
		}
	}
	plan.TotalDiffs = len(ledger.Diffs)
	plan.OpenDiffs = openCount
	if openCount == 0 {
		plan.Reason = "健康检查未发现差异，无需重建；可直接执行切换前校验。"
	} else {
		plan.Reason = fmt.Sprintf("健康检查发现 %d 项未修复差异，按下列顺序逐项修复并复核。", openCount)
	}

	seq := 0
	for _, tpl := range Templates {
		if tpl.Action == "validate_gate" || tpl.Action == "switch_active" {
			if len(plan.Steps) == 0 && tpl.Action == "validate_gate" {
				// No repair steps exist yet; still show the gate step.
			}
			seq++
			step := model.PlanStep{
				Seq: seq, ID: tpl.ID, Action: tpl.Action, Title: tpl.Title, Target: tpl.Target,
				Detail: tpl.Detail, CLI: tpl.CLI, Status: model.DiffOpen,
			}
			if tpl.Action == "validate_gate" && gateOK {
				step.Status = model.DiffFixed
			}
			if tpl.Action == "switch_active" && switched {
				step.Status = model.DiffFixed
			}
			if tpl.Action == "switch_active" && gateOK && !switched {
				step.Detail += " 闸门已通过，执行 `indexhealth switch` 即可切换。"
			}
			plan.Steps = append(plan.Steps, step)
			continue
		}

		mapped := make([]model.Diff, 0)
		for _, d := range ledger.Diffs {
			for _, k := range tpl.Kinds {
				if d.Kind == k {
					mapped = append(mapped, d)
					break
				}
			}
		}
		if len(mapped) == 0 {
			continue
		}
		seq++
		step := model.PlanStep{
			Seq: seq, ID: tpl.ID, Action: tpl.Action, Title: tpl.Title, Target: tpl.Target,
			Detail: tpl.Detail, CLI: tpl.CLI, Status: model.DiffOpen,
		}
		allFixed := true
		for _, d := range mapped {
			step.DiffKeys = append(step.DiffKeys, d.Key)
			step.DiffIDs = append(step.DiffIDs, d.ID)
			if d.Status != model.DiffFixed {
				allFixed = false
			}
		}
		if allFixed {
			step.Status = model.DiffFixed
		}
		if len(step.DiffIDs) > 0 {
			step.Detail += " 逐项修复: `indexhealth repair --diff " + step.DiffIDs[0] + "`"
			if len(step.DiffIDs) > 1 {
				step.Detail += " 等 " + fmt.Sprint(len(step.DiffIDs)) + " 项"
			}
		}
		plan.Steps = append(plan.Steps, step)
	}

	sort.SliceStable(plan.Steps, func(i, j int) bool { return plan.Steps[i].Seq < plan.Steps[j].Seq })
	return plan
}
