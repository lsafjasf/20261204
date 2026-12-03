// Package health runs the index health reconciliation: document count,
// shard count, content hash, permission labels and orphan fragments.
// Hash math uses the Go 1.24 standard library; content comparison verdicts
// are fetched from the local mock service.
package health

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lsafjasf/20261204/indexhealth/internal/contenthash"
	"github.com/lsafjasf/20261204/indexhealth/internal/mock"
	"github.com/lsafjasf/20261204/indexhealth/internal/model"
	"github.com/lsafjasf/20261204/indexhealth/internal/store"
)

// Checker reconciles corpus truth against the live index.
type Checker struct {
	Store *store.Store
	Mock  *mock.Client
}

// New creates a Checker.
func New(st *store.Store, mc *mock.Client) *Checker {
	return &Checker{Store: st, Mock: mc}
}

// KindTitle maps a diff kind to its Chinese health-check category.
func KindTitle(k model.DiffKind) string {
	switch k {
	case model.KindDocCount:
		return "文档数"
	case model.KindShardCount:
		return "分片数"
	case model.KindContentHash:
		return "内容哈希"
	case model.KindPermissionLabel:
		return "权限标签"
	case model.KindOrphanSegment:
		return "孤儿片段"
	case model.KindMissingSegment:
		return "缺失片段文件"
	case model.KindSegmentMembership:
		return "片段成员"
	default:
		return string(k)
	}
}

// FixAction maps a diff kind to its repair action name.
func FixAction(k model.DiffKind) string {
	switch k {
	case model.KindDocCount:
		return "reconcile_documents"
	case model.KindShardCount:
		return "reconcile_shards"
	case model.KindContentHash:
		return "rehash_document"
	case model.KindPermissionLabel:
		return "sync_permission_labels"
	case model.KindOrphanSegment:
		return "remove_orphan_segment"
	case model.KindMissingSegment:
		return "restore_segment"
	case model.KindSegmentMembership:
		return "rebuild_segment_membership"
	default:
		return "fix"
	}
}

var kindRank = map[model.DiffKind]int{
	model.KindDocCount:          0,
	model.KindShardCount:        1,
	model.KindContentHash:       2,
	model.KindPermissionLabel:   3,
	model.KindSegmentMembership: 4,
	model.KindMissingSegment:    5,
	model.KindOrphanSegment:     6,
}

// Run executes all checks and returns the snapshot report. Diffs carry no
// ledger id yet; the service layer assigns stable D-ids.
func (c *Checker) Run(ctx context.Context) (*model.HealthReport, error) {
	docs, err := c.Store.LoadDocuments()
	if err != nil {
		return nil, err
	}
	topo, err := c.Store.LoadTopology()
	if err != nil {
		return nil, err
	}
	man, err := c.Store.LoadManifest()
	if err != nil {
		return nil, err
	}
	active, _ := c.Store.LoadActive()

	compareInputs := make([]mock.CompareDoc, 0, len(docs))
	for _, doc := range docs {
		hash := ""
		if idx, ok := man.Documents[doc.ID]; ok {
			hash = idx.Hash
		}
		compareInputs = append(compareInputs, mock.CompareDoc{ID: doc.ID, Hash: hash})
	}
	comparisons, err := c.Mock.Compare(ctx, compareInputs)
	if err != nil {
		return nil, err
	}
	mockByDoc := make(map[string]model.MockComparison, len(comparisons))
	for _, cmp := range comparisons {
		mockByDoc[cmp.DocID] = cmp
	}

	findings := c.checkDocs(docs, man)
	findings = append(findings, c.checkShards(topo, man)...)
	findings = append(findings, c.checkHashes(docs, man, mockByDoc)...)
	findings = append(findings, c.checkLabels(docs, man)...)
	findings = append(findings, c.checkSegments(topo, man)...)

	sort.SliceStable(findings, func(i, j int) bool {
		ri, rj := kindRank[findings[i].Kind], kindRank[findings[j].Kind]
		if ri != rj {
			return ri < rj
		}
		return findings[i].Key < findings[j].Key
	})

	now := time.Now().UTC()
	diffs := make([]model.Diff, 0, len(findings))
	for _, f := range findings {
		f.Status = model.DiffOpen
		f.DetectedAt = now
		diffs = append(diffs, f)
	}

	report := &model.HealthReport{
		GeneratedAt: now,
		Root:        c.Store.Root,
		OverallOK:   len(diffs) == 0,
		Summary: model.DiffSummary{
			Total:  len(diffs),
			Open:   len(diffs),
			ByKind: map[string]int{},
		},
		Checks:      c.buildCheckRows(docs, topo, man, diffs),
		MockStatus:  "ok",
		MockURL:     c.Mock.BaseURL,
		Comparisons: comparisons,
		Diffs:       diffs,
		Gate:        c.EvaluateGate(docs, topo, man, comparisons),
		Active:      active,
	}
	for _, d := range diffs {
		report.Summary.ByKind[string(d.Kind)]++
	}
	return report, nil
}

func newDiff(kind model.DiffKind, scope, expected, actual, message string, severity string) model.Diff {
	return model.Diff{
		Key:       string(kind) + ":" + scope,
		Kind:      kind,
		Category:  KindTitle(kind),
		Severity:  severity,
		Scope:     scope,
		Expected:  expected,
		Actual:    actual,
		Message:   message,
		FixAction: FixAction(kind),
	}
}

func (c *Checker) checkDocs(docs []model.Document, man *model.Manifest) []model.Diff {
	var out []model.Diff
	corpusIDs := make(map[string]struct{}, len(docs))
	for _, doc := range docs {
		corpusIDs[doc.ID] = struct{}{}
	}
	missing := []string{}
	for _, doc := range docs {
		if _, ok := man.Documents[doc.ID]; !ok {
			missing = append(missing, doc.ID)
		}
	}
	extra := []string{}
	for id := range man.Documents {
		if _, ok := corpusIDs[id]; !ok {
			extra = append(extra, id)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(docs) != len(man.Documents) || man.DocCount != len(man.Documents) {
		msg := fmt.Sprintf("语料文档数 %d，索引文档数 %d", len(docs), len(man.Documents))
		if len(missing) > 0 {
			msg += "；未入索引: " + strings.Join(missing, ", ")
		}
		if len(extra) > 0 {
			msg += "；索引多余文档: " + strings.Join(extra, ", ")
		}
		if man.DocCount != len(man.Documents) {
			msg += fmt.Sprintf("；manifest.doc_count=%d 与实际记录数 %d 不一致", man.DocCount, len(man.Documents))
		}
		out = append(out, newDiff(model.KindDocCount, "index",
			strconv.Itoa(len(docs)), strconv.Itoa(len(man.Documents)), msg, model.SeverityError))
	}
	return out
}

func (c *Checker) checkShards(topo *model.Topology, man *model.Manifest) []model.Diff {
	topoShards := store.TopoShardIndex(topo)
	manShards := make(map[string]model.Shard, len(man.Shards))
	for _, shard := range man.Shards {
		manShards[shard.ID] = shard
	}
	missing := []string{}
	for _, shard := range topo.Shards {
		if _, ok := manShards[shard.ID]; !ok {
			missing = append(missing, shard.ID)
		}
	}
	extra := []string{}
	for _, shard := range man.Shards {
		if _, ok := topoShards[shard.ID]; !ok {
			extra = append(extra, shard.ID)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if topo.ShardCount != len(man.Shards) || len(missing) > 0 || len(extra) > 0 || man.ShardCount != len(man.Shards) {
		expectedIDs := make([]string, 0, len(topo.Shards))
		for _, shard := range topo.Shards {
			expectedIDs = append(expectedIDs, shard.ID)
		}
		actualIDs := make([]string, 0, len(man.Shards))
		for _, shard := range man.Shards {
			actualIDs = append(actualIDs, shard.ID)
		}
		sort.Strings(actualIDs)
		msg := fmt.Sprintf("期望 %d 个分片 [%s]，实际 %d 个分片 [%s]",
			topo.ShardCount, strings.Join(expectedIDs, ", "), len(man.Shards), strings.Join(actualIDs, ", "))
		if len(missing) > 0 {
			msg += "；缺少: " + strings.Join(missing, ", ")
		}
		if len(extra) > 0 {
			msg += "；多余: " + strings.Join(extra, ", ")
		}
		out := newDiff(model.KindShardCount, "index",
			strconv.Itoa(topo.ShardCount), strconv.Itoa(len(man.Shards)), msg, model.SeverityError)
		return []model.Diff{out}
	}
	return nil
}

func (c *Checker) checkHashes(docs []model.Document, man *model.Manifest, mockByDoc map[string]model.MockComparison) []model.Diff {
	var out []model.Diff
	for _, doc := range docs {
		expected := contenthash.String(doc.Content)
		idx, indexed := man.Documents[doc.ID]
		cmp := mockByDoc[doc.ID]
		if indexed && idx.Hash != expected {
			msg := fmt.Sprintf("文档 %s 内容哈希不一致：语料 %s…，索引 %s…",
				doc.ID, contenthash.Short(expected), contenthash.Short(idx.Hash))
			if cmp.Verdict != "" && cmp.Verdict != "equal" {
				msg += fmt.Sprintf("；本地 mock 比对结论=%s（%s）", cmp.Verdict, cmp.Note)
			}
			out = append(out, newDiff(model.KindContentHash, "doc:"+doc.ID,
				expected, idx.Hash, msg, model.SeverityError))
			continue
		}
		if indexed && cmp.Verdict != "" && cmp.Verdict != "equal" && idx.Hash == expected {
			out = append(out, newDiff(model.KindContentHash, "doc:"+doc.ID,
				cmp.ExpectedHash, cmp.ObservedHash,
				fmt.Sprintf("本地 mock 判定 %s，但本地哈希一致：%s", cmp.Verdict, cmp.Note),
				model.SeverityWarning))
		}
	}
	return out
}

func (c *Checker) checkLabels(docs []model.Document, man *model.Manifest) []model.Diff {
	var out []model.Diff
	for _, doc := range docs {
		idx, ok := man.Documents[doc.ID]
		if !ok {
			continue
		}
		missing, extra := labelSetDiff(doc.Labels, idx.Labels)
		if len(missing) == 0 && len(extra) == 0 {
			continue
		}
		msg := fmt.Sprintf("文档 %s 权限标签不一致", doc.ID)
		if len(missing) > 0 {
			msg += "；缺少标签 [" + strings.Join(missing, ", ") + "]"
		}
		if len(extra) > 0 {
			msg += "；多余标签 [" + strings.Join(extra, ", ") + "]"
		}
		out = append(out, newDiff(model.KindPermissionLabel, "doc:"+doc.ID,
			strings.Join(sortedCopy(doc.Labels), ","), strings.Join(sortedCopy(idx.Labels), ","),
			msg, model.SeverityError))
	}
	return out
}

func (c *Checker) checkSegments(topo *model.Topology, man *model.Manifest) []model.Diff {
	var out []model.Diff
	diskIDs, err := c.Store.ListSegmentIDs()
	if err != nil {
		out = append(out, newDiff(model.KindMissingSegment, "segments-dir",
			"可读 segments 目录", err.Error(), "无法读取片段目录", model.SeverityError))
		return out
	}
	diskSet := make(map[string]struct{}, len(diskIDs))
	for _, id := range diskIDs {
		diskSet[id] = struct{}{}
	}
	referenced := store.ReferencedSegmentIDs(man)
	refSet := make(map[string]struct{}, len(referenced))
	for _, id := range referenced {
		refSet[id] = struct{}{}
	}

	// Orphan fragments: on disk but not referenced by any manifest shard.
	for _, id := range diskIDs {
		if _, used := refSet[id]; !used {
			out = append(out, newDiff(model.KindOrphanSegment, "segment:"+id,
				"片段应被某个分片引用", "磁盘存在但清单无引用",
				fmt.Sprintf("孤儿片段文件 index/segments/%s.seg.json 未被任何分片引用", id),
				model.SeverityWarning))
		}
	}

	topoSegs, topoShardOf := store.TopoSegmentIndex(topo)
	manSegShard := map[string]string{}
	for _, shard := range man.Shards {
		for _, id := range shard.SegmentIDs {
			manSegShard[id] = shard.ID
		}
	}

	// Missing fragment files: referenced by manifest but absent on disk.
	for _, id := range referenced {
		if _, onDisk := diskSet[id]; !onDisk {
			out = append(out, newDiff(model.KindMissingSegment, "segment:"+id,
				"index/segments/"+id+".seg.json 存在", "片段文件缺失",
				fmt.Sprintf("清单引用片段 %s（分片 %s），但片段文件不存在", id, manSegShard[id]),
				model.SeverityError))
			continue
		}
		seg, err := c.Store.LoadSegment(id)
		if err != nil {
			out = append(out, newDiff(model.KindMissingSegment, "segment:"+id,
				"片段文件可解析", err.Error(),
				fmt.Sprintf("片段 %s 文件无法读取", id), model.SeverityError))
			continue
		}
		// Membership reconciliation against topology.
		topoSeg, expectedLayout := topoSegs[id]
		if !expectedLayout {
			continue
		}
		missing, extra := labelSetDiff(topoSeg.DocIDs, seg.DocIDs)
		if len(missing) > 0 || len(extra) > 0 {
			msg := fmt.Sprintf("片段 %s 成员与拓扑不一致", id)
			if len(missing) > 0 {
				msg += "；缺少文档 [" + strings.Join(missing, ", ") + "]"
			}
			if len(extra) > 0 {
				msg += "；多余文档 [" + strings.Join(extra, ", ") + "]"
			}
			out = append(out, newDiff(model.KindSegmentMembership, "segment:"+id,
				strings.Join(sortedCopy(topoSeg.DocIDs), ","),
				strings.Join(sortedCopy(seg.DocIDs), ","), msg, model.SeverityError))
		}
		if wantShard, ok := topoShardOf[id]; ok {
			if gotShard := manSegShard[id]; gotShard != "" && gotShard != wantShard {
				out = append(out, newDiff(model.KindSegmentMembership, "segment:"+id,
					"归属分片 "+wantShard, "归属分片 "+gotShard,
					fmt.Sprintf("片段 %s 归属分片与拓扑不符", id), model.SeverityError))
			}
		}
	}
	return out
}

func (c *Checker) buildCheckRows(docs []model.Document, topo *model.Topology, man *model.Manifest, diffs []model.Diff) []model.CheckResult {
	countByKind := map[model.DiffKind]int{}
	for _, d := range diffs {
		countByKind[d.Kind]++
	}
	readableSegs := 0
	for _, id := range store.ReferencedSegmentIDs(man) {
		if _, err := c.Store.LoadSegment(id); err == nil {
			readableSegs++
		}
	}
	return []model.CheckResult{
		{Name: string(model.KindDocCount), Title: "文档数", OK: countByKind[model.KindDocCount] == 0,
			Expected: strconv.Itoa(len(docs)), Actual: strconv.Itoa(len(man.Documents)),
			Details: fmt.Sprintf("manifest.doc_count=%d", man.DocCount)},
		{Name: string(model.KindShardCount), Title: "分片数", OK: countByKind[model.KindShardCount] == 0,
			Expected: strconv.Itoa(topo.ShardCount), Actual: strconv.Itoa(len(man.Shards)),
			Details: fmt.Sprintf("topology.segment_count=%d", topo.SegmentCount)},
		{Name: string(model.KindContentHash), Title: "内容哈希", OK: countByKind[model.KindContentHash] == 0,
			Expected: fmt.Sprintf("%d 篇哈希一致", len(docs)), Actual: fmt.Sprintf("%d 处哈希差异", countByKind[model.KindContentHash])},
		{Name: string(model.KindPermissionLabel), Title: "权限标签", OK: countByKind[model.KindPermissionLabel] == 0,
			Expected: "每篇文档标签与语料一致", Actual: fmt.Sprintf("%d 篇标签不一致", countByKind[model.KindPermissionLabel])},
		{Name: string(model.KindOrphanSegment), Title: "孤儿片段", OK: countByKind[model.KindOrphanSegment] == 0,
			Expected: "0 个未引用片段", Actual: fmt.Sprintf("%d 个孤儿片段", countByKind[model.KindOrphanSegment])},
		{Name: "segment_integrity", Title: "片段文件与成员", OK: countByKind[model.KindMissingSegment] == 0 && countByKind[model.KindSegmentMembership] == 0,
			Expected: fmt.Sprintf("%d 个拓扑片段文件齐全且成员一致", topo.SegmentCount),
			Actual:   fmt.Sprintf("%d 个引用片段可读；%d 缺失、%d 成员差异", readableSegs, countByKind[model.KindMissingSegment], countByKind[model.KindSegmentMembership])},
	}
}

// EvaluateGate implements the pre-switch gate: document count, segment
// (fragment) count and content hash must all match before switching.
func (c *Checker) EvaluateGate(docs []model.Document, topo *model.Topology, man *model.Manifest, comparisons []model.MockComparison) *model.GateResult {
	gate := &model.GateResult{CheckedAt: time.Now().UTC(), MockOK: true}

	docOK := len(docs) == len(man.Documents)
	gate.Items = append(gate.Items, model.GateItem{
		Name: "doc_count", Title: "文档数", OK: docOK,
		Expected: strconv.Itoa(len(docs)), Actual: strconv.Itoa(len(man.Documents)),
		Message: gateMessage(docOK, "文档数一致", fmt.Sprintf("文档数不一致：语料 %d / 索引 %d", len(docs), len(man.Documents))),
	})

	readable := []string{}
	missing := []string{}
	for _, id := range store.ReferencedSegmentIDs(man) {
		if _, err := c.Store.LoadSegment(id); err == nil {
			readable = append(readable, id)
		} else {
			missing = append(missing, id)
		}
	}
	segOK := len(readable) == topo.SegmentCount
	segMsg := "片段数一致"
	if !segOK {
		segMsg = fmt.Sprintf("片段数不一致：期望 %d 个可读片段，实际 %d 个；缺失文件 %s", topo.SegmentCount, len(readable), strings.Join(missing, ", "))
	}
	gate.Items = append(gate.Items, model.GateItem{
		Name: "segment_count", Title: "片段数", OK: segOK,
		Expected: strconv.Itoa(topo.SegmentCount), Actual: strconv.Itoa(len(readable)), Message: segMsg,
	})

	mockByDoc := map[string]model.MockComparison{}
	for _, cmp := range comparisons {
		mockByDoc[cmp.DocID] = cmp
		if cmp.Verdict != "equal" {
			gate.MockOK = false
		}
	}
	problemsByDoc := map[string][]string{}
	for _, doc := range docs {
		idx, ok := man.Documents[doc.ID]
		if !ok {
			problemsByDoc[doc.ID] = append(problemsByDoc[doc.ID], "索引未入索引")
			continue
		} else if idx.Hash != contenthash.String(doc.Content) {
			problemsByDoc[doc.ID] = append(problemsByDoc[doc.ID], "本地SHA256不一致")
		}
		if cmp, ok := mockByDoc[doc.ID]; ok && cmp.Verdict != "equal" {
			problemsByDoc[doc.ID] = append(problemsByDoc[doc.ID], "mock:"+cmp.Verdict)
		}
	}
	issueDocs := make([]string, 0, len(problemsByDoc))
	for id, reasons := range problemsByDoc {
		sort.Strings(reasons)
		issueDocs = append(issueDocs, id+"("+strings.Join(reasons, ",")+")")
	}
	sort.Strings(issueDocs)
	hashOK := len(problemsByDoc) == 0 && gate.MockOK && len(comparisons) == len(docs)
	hashMsg := "内容哈希全部一致，mock 比对全部 equal"
	if len(issueDocs) > 0 {
		hashMsg = "内容哈希/比对差异: " + strings.Join(issueDocs, ", ")
	} else if !gate.MockOK {
		hashMsg = "本地 mock 存在非 equal 比对结论"
	}
	gate.Items = append(gate.Items, model.GateItem{
		Name: "content_hash", Title: "内容哈希", OK: hashOK,
		Expected: fmt.Sprintf("%d 篇全部匹配", len(docs)), Actual: fmt.Sprintf("%d 篇有问题", len(problemsByDoc)), Message: hashMsg,
	})

	gate.OK = docOK && segOK && hashOK
	return gate
}

func gateMessage(ok bool, okMsg, badMsg string) string {
	if ok {
		return okMsg
	}
	return badMsg
}

// labelSetDiff returns labels present in expected but missing in actual,
// and labels present in actual but absent from expected (order independent).
func labelSetDiff(expected, actual []string) (missing, extra []string) {
	want := make(map[string]struct{}, len(expected))
	for _, l := range expected {
		want[l] = struct{}{}
	}
	got := make(map[string]struct{}, len(actual))
	for _, l := range actual {
		got[l] = struct{}{}
		if _, ok := want[l]; !ok {
			extra = append(extra, l)
		}
	}
	for _, l := range expected {
		if _, ok := got[l]; !ok {
			missing = append(missing, l)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	return missing, extra
}

func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}
