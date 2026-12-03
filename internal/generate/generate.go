package generate

import (
	"fmt"
	"strings"
	"time"

	"kbtestgen/internal/mockdata"
	"kbtestgen/internal/model"
)

// GeneratedBy 标记样本由本生成器产出。
const GeneratedBy = "kbtestgen"

// ExistingIndex 是批次外已存在题干指纹索引（历史批次干净样本 + 回归集），
// value 为可读的重复来源引用。
type ExistingIndex struct {
	Fingerprints map[string]string
}

// BuildOutput 是一次生成的产物。
type BuildOutput struct {
	Samples              []*model.Sample
	SeedsSkippedMaterial int
}

// Build 按 Scope 从目录物化样本。所有判定均为纯函数式、顺序确定：
// 种子按 ID 排序，样本编号 S-001 起按物化顺序分配。
func Build(scope model.Scope, cat *mockdata.Catalog, existing ExistingIndex, now time.Time, batchID string) *BuildOutput {
	out := &BuildOutput{}
	ts := now.UTC().Format(time.RFC3339)
	seenInBatch := map[string]string{} // 指纹 -> 本批首个样本 ID

	seq := 0
	for _, seed := range cat.SortedSeeds() {
		doc := (*model.Document)(nil)
		if seed.MaterialID != "" {
			doc = cat.Doc(seed.MaterialID)
			if doc == nil {
				// 防御：目录校验正常时不会发生（种子引用的资料必须已加载）。
				out.SeedsSkippedMaterial++
				continue
			}
		}
		if !matchesScope(seed, doc, scope) {
			continue
		}
		seq++
		sampleID := fmt.Sprintf("S-%03d", seq)
		sample := materialize(sampleID, batchID, ts, seed, doc, cat)
		applyQuarantine(sample, seed, cat, seenInBatch, existing, ts)
		out.Samples = append(out.Samples, sample)
	}
	return out
}

func matchesScope(seed *model.Seed, doc *model.Document, scope model.Scope) bool {
	if len(scope.Kinds) > 0 && !contains(scope.Kinds, seed.Kind) {
		return false
	}
	if len(scope.Topics) > 0 && !contains(scope.Topics, seed.Topic) {
		return false
	}
	if len(scope.Roles) > 0 && !contains(scope.Roles, seed.Role) {
		return false
	}
	if len(scope.MaterialIDs) > 0 {
		// 指定资料时只补与该资料直接相关的样本：主题级拒答题也不纳入。
		if seed.MaterialID == "" || !contains(scope.MaterialIDs, seed.MaterialID) {
			return false
		}
	}
	if len(scope.Versions) > 0 {
		version := seed.Version
		if doc != nil {
			version = doc.Version
		}
		if version == "" || !contains(scope.Versions, version) {
			return false
		}
	}
	return true
}

func materialize(sampleID, batchID, ts string, seed *model.Seed, doc *model.Document, cat *mockdata.Catalog) *model.Sample {
	question := RenderQuestion(seed.Question, docTitle(doc), sectionTitle(doc, seed.SectionID), cat.TopicLabel(seed.Topic))
	normQ := NormalizeQuestion(question)
	s := &model.Sample{
		ID:            sampleID,
		BatchID:       batchID,
		Kind:          seed.Kind,
		Status:        model.StatusPending,
		Question:      question,
		Topic:         seed.Topic,
		PrincipalRole: seed.Role,
		Fingerprint:   Fingerprint(normQ),
		CreatedAt:     ts,
		Source: model.SampleSource{
			Origin:      "mock_seed",
			SeedID:      seed.ID,
			SeedFile:    cat.SeedFiles[seed.ID],
			GeneratedBy: GeneratedBy,
			BatchID:     batchID,
		},
	}
	if doc != nil {
		s.DocID = doc.ID
		s.DocVersion = doc.Version
		s.Permission = doc.Perm
		s.Source.MaterialID = doc.ID
		s.Source.MaterialFile = cat.DocFiles[doc.ID]
		s.Source.MaterialTitle = doc.Title
	}

	switch seed.Kind {
	case model.KindAnswerable:
		s.Evidence = buildDocumentEvidence(seed, doc)
	case model.KindRefuse:
		s.RefuseReason = seed.RefuseReason
		s.Evidence = buildRefuseEvidence(seed, doc, cat)
	}
	return s
}

func buildDocumentEvidence(seed *model.Seed, doc *model.Document) *model.Evidence {
	sec := doc.SectionByID(seed.SectionID)
	ev := &model.Evidence{
		Type:           model.EvidenceDocument,
		DocID:          doc.ID,
		Version:        doc.Version,
		SectionID:      seed.SectionID,
		AnswerSpans:    append([]string(nil), seed.AnswerSpans...),
		ExpectedAnswer: seed.ExpectedAnswer,
		Reason:         "answerable: 题干问题可由该段落证据直接回答",
	}
	if sec != nil {
		ev.Quote = sec.Text
	}
	return ev
}

func buildRefuseEvidence(seed *model.Seed, doc *model.Document, cat *mockdata.Catalog) *model.Evidence {
	switch seed.RefuseReason {
	case model.RefusePermission:
		role := cat.Role(seed.Role)
		ev := &model.Evidence{
			Type:       model.EvidenceACL,
			DocID:      doc.ID,
			Version:    doc.Version,
			SectionID:  seed.SectionID,
			PolicyRef:  "mock/roles.json#roles/" + seed.Role,
			Role:       seed.Role,
			Permission: string(doc.Perm),
			Reason:     model.RefusePermission,
		}
		if role != nil {
			ev.RoleLabel = role.Label
			for _, p := range role.MayRead {
				ev.RoleMayRead = append(ev.RoleMayRead, string(p))
			}
			ev.Quote = fmt.Sprintf(
				"角色「%s」(%s) 可访问密级 %v；文档《%s》(%s) 密级为 %s，该角色无权读取，知识库必须明确拒答。",
				role.Label, role.ID, ev.RoleMayRead, doc.Title, doc.ID, doc.Perm)
		}
		return ev
	case model.RefuseVersion:
		available := cat.VersionsForTopic(seed.Topic)
		ev := &model.Evidence{
			Type:              model.EvidenceVersions,
			Version:           seed.Version,
			AvailableVersions: available,
			Reason:            model.RefuseVersion,
		}
		if w, ok := cat.WithdrawnVersion(seed.Topic, seed.Version); ok {
			ev.Withdrawn = true
			ev.Quote = fmt.Sprintf("主题「%s」请求版本 %s 已撤回：%s；当前可用版本：%s。",
				cat.TopicLabel(seed.Topic), seed.Version, w.Note, strings.Join(available, "、"))
		} else {
			ev.Quote = fmt.Sprintf("主题「%s」的已发布版本为 %s，不存在请求版本 %s，不得编造该版本内容。",
				cat.TopicLabel(seed.Topic), strings.Join(available, "、"), seed.Version)
		}
		return ev
	case model.RefuseTopic:
		var ids, labels []string
		for _, t := range cat.Topics.Topics {
			ids = append(ids, t.ID)
			labels = append(labels, fmt.Sprintf("%s(%s)", t.Label, t.ID))
		}
		return &model.Evidence{
			Type:   model.EvidenceTopics,
			Topics: ids,
			Reason: model.RefuseTopic,
			Quote:  fmt.Sprintf("知识库当前主题目录为：%s；不包含主题 %q，属于范围外问题，应明确拒答。", strings.Join(labels, "、"), seed.Topic),
		}
	}
	return &model.Evidence{Type: model.EvidenceTopics, Reason: seed.RefuseReason}
}

// applyQuarantine 执行泄露与重复判定；命中任一规则即隔离。
func applyQuarantine(s *model.Sample, seed *model.Seed, cat *mockdata.Catalog, seenInBatch map[string]string, existing ExistingIndex, ts string) {
	var reasons, details []string
	duplicateOf := ""

	normQ := NormalizeQuestion(s.Question)

	// 权限拒答种子与权限矩阵的一致性校验（矛盾 mock 不得进入待审）。
	if seed.Kind == model.KindRefuse && seed.RefuseReason == model.RefusePermission {
		if doc := cat.Doc(seed.MaterialID); doc != nil {
			if role := cat.Role(seed.Role); role != nil && role.CanRead(doc.Perm) {
				s.Status = model.StatusQuarantined
				s.Quarantine = &model.QuarantineInfo{
					Reasons:    []string{model.ReasonInvalidSeed},
					Details:    []string{fmt.Sprintf("种子 %s 标记为权限拒答，但角色 %s 实际可访问 %s 文档", seed.ID, seed.Role, doc.Perm)},
					DetectedAt: ts,
				}
				return
			}
		}
	}
	// 应答题种子的角色必须具备文档访问权。
	if seed.Kind == model.KindAnswerable {
		if doc := cat.Doc(seed.MaterialID); doc != nil {
			if role := cat.Role(seed.Role); role == nil || !role.CanRead(doc.Perm) {
				s.Status = model.StatusQuarantined
				s.Quarantine = &model.QuarantineInfo{
					Reasons:    []string{model.ReasonInvalidSeed},
					Details:    []string{fmt.Sprintf("种子 %s 的角色 %s 无权访问 %s 文档 %s", seed.ID, seed.Role, doc.Perm, doc.ID)},
					DetectedAt: ts,
				}
				return
			}
		}
	}

	if s.Kind == model.KindAnswerable && s.Evidence != nil {
		if leaked := LeakedSpans(normQ, s.Evidence.AnswerSpans); len(leaked) > 0 {
			reasons = append(reasons, model.ReasonAnswerLeak)
			details = append(details, fmt.Sprintf("答案片段 %s 直接出现在题干中，构成答案泄露", joinQuoted(leaked)))
		}
	}

	if firstID, ok := seenInBatch[s.Fingerprint]; ok {
		reasons = append(reasons, model.ReasonDuplicate)
		details = append(details, fmt.Sprintf("与本批样本 %s 的题干归一化后完全相同", firstID))
		duplicateOf = firstID
	} else if ref, ok := existing.Fingerprints[s.Fingerprint]; ok {
		reasons = append(reasons, model.ReasonDuplicate)
		details = append(details, fmt.Sprintf("与已有样本 %s 的题干归一化后完全相同", ref))
		duplicateOf = ref
	}
	if _, exists := seenInBatch[s.Fingerprint]; !exists {
		seenInBatch[s.Fingerprint] = s.ID
	}

	if len(reasons) > 0 {
		s.Status = model.StatusQuarantined
		s.Quarantine = &model.QuarantineInfo{
			Reasons:     reasons,
			Details:     details,
			DuplicateOf: duplicateOf,
			DetectedAt:  ts,
		}
	}
}

// Summarize 统计批次样本计数。
func Summarize(samples []*model.Sample, skippedMaterial int) model.BatchCounts {
	c := model.BatchCounts{Total: len(samples), SeedsSkippedMaterial: skippedMaterial}
	for _, s := range samples {
		switch s.Kind {
		case model.KindAnswerable:
			c.Answerable++
		case model.KindRefuse:
			c.Refuse++
		}
		switch s.Status {
		case model.StatusPending:
			c.Pending++
		case model.StatusApproved:
			c.Approved++
		case model.StatusRejected:
			c.Rejected++
		case model.StatusQuarantined:
			c.Quarantined++
		}
	}
	return c
}

func contains(list []string, target string) bool {
	for _, v := range list {
		if strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(target)) {
			return true
		}
	}
	return false
}

func docTitle(doc *model.Document) string {
	if doc == nil {
		return ""
	}
	return doc.Title
}

func sectionTitle(doc *model.Document, sectionID string) string {
	if doc == nil {
		return ""
	}
	if sec := doc.SectionByID(sectionID); sec != nil {
		return sec.Title
	}
	return ""
}

func joinQuoted(items []string) string {
	quoted := make([]string, len(items))
	for i, it := range items {
		quoted[i] = "「" + it + "」"
	}
	return strings.Join(quoted, "、")
}
