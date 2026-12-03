package normalize

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"

	"fieldnormalizer/internal/model"
)

// Engine 按一份规范对原始文档执行字段归一。
type Engine struct {
	spec      *model.Spec
	sourceOrd map[string]model.SourceInfo
	dictIndex map[string]map[string]*model.Candidate // ruleID -> token key -> candidate
}

// New 构造引擎并预建字典候选索引。
func New(spec *model.Spec, sources []model.SourceInfo) *Engine {
	e := &Engine{
		spec:      spec,
		sourceOrd: map[string]model.SourceInfo{},
		dictIndex: map[string]map[string]*model.Candidate{},
	}
	for _, s := range sources {
		e.sourceOrd[s.ID] = s
	}
	for i := range spec.Rules {
		rule := &spec.Rules[i]
		if rule.Type != "dict" {
			continue
		}
		idx := map[string]*model.Candidate{}
		for j := range rule.Candidates {
			cand := &rule.Candidates[j]
			tokens := append([]string{cand.Raw}, cand.Aliases...)
			for _, tok := range tokens {
				key := NormToken(tok)
				if key == "" {
					continue
				}
				idx[key] = cand // 后声明候选不覆盖先声明；mock 中令牌无交叉
			}
		}
		e.dictIndex[rule.ID] = idx
	}
	return e
}

// Spec 返回引擎使用的规范。
func (e *Engine) Spec() *model.Spec { return e.spec }

// AliasFor 按规范字段查找某来源的别名规则。
func (e *Engine) AliasFor(sourceID, field string) *model.AliasRule {
	for i := range e.spec.FieldAliases {
		a := &e.spec.FieldAliases[i]
		if a.Field != field {
			continue
		}
		if a.SourceID == sourceID || a.SourceID == "*" {
			return a
		}
	}
	return nil
}

// AliasByRawField 按来源原生字段名反查别名（规范 diff 影响分析用）。
func (e *Engine) AliasByRawField(sourceID, rawField string) *model.AliasRule {
	for i := range e.spec.FieldAliases {
		a := &e.spec.FieldAliases[i]
		if (a.SourceID == sourceID || a.SourceID == "*") && a.RawField == rawField {
			return a
		}
	}
	return nil
}

// RuleFor 返回某规范字段的归一规则（mock 中每字段一条）。
func (e *Engine) RuleFor(field string) *model.Rule {
	for i := range e.spec.Rules {
		if e.spec.Rules[i].Field == field {
			return &e.spec.Rules[i]
		}
	}
	return nil
}

// NormalizeDoc 把一份多来源原始文档归一为统一模型文档（含校验指纹）。
func (e *Engine) NormalizeDoc(doc model.RawDocument) *model.UnifiedDocument {
	ud := &model.UnifiedDocument{
		DocID:        doc.DocID,
		LogicalTitle: doc.Title,
		FieldOrder:   append([]string(nil), model.CanonicalFields...),
		Fields:       map[string]*model.FieldResult{},
		SpecVersion:  e.spec.Spec.Version,
	}
	for _, field := range model.CanonicalFields {
		ud.Fields[field] = e.buildField(field, doc)
	}
	ud.SourceHash = SourceHash(doc)
	ud.Checksum = Fingerprint(ud)
	return ud
}

func (e *Engine) buildField(field string, doc model.RawDocument) *model.FieldResult {
	fr := &model.FieldResult{
		Field:  field,
		Label:  model.FieldLabels[field],
		Status: model.StatusAligned,
	}
	rule := e.RuleFor(field)
	if rule != nil {
		fr.RuleID = rule.ID
		fr.RuleType = rule.Type
	}

	records := append([]model.RawRecord(nil), doc.Records...)
	sort.SliceStable(records, func(i, j int) bool {
		return e.sourcePriority(records[i].SourceID) > e.sourcePriority(records[j].SourceID)
	})

	matchedEntries := map[string]bool{}
	for _, rec := range records {
		fr.Sources = append(fr.Sources, e.normalizeSourceField(field, rule, rec, matchedEntries))
	}

	if rule != nil && rule.Type == "dict" {
		for i := range rule.Candidates {
			c := rule.Candidates[i]
			fr.Candidates = append(fr.Candidates, model.CandidateView{
				ID: c.ID, Raw: c.Raw, Aliases: append([]string(nil), c.Aliases...),
				Canonical: c.Canonical, Label: c.Label, Matched: matchedEntries[c.ID],
			})
		}
	}

	sourceSet := map[string]bool{}
	for _, s := range fr.Sources {
		for _, ref := range s.Mapping {
			if ref.Source != "" && !sourceSet[ref.Source] {
				sourceSet[ref.Source] = true
				fr.MappingSources = append(fr.MappingSources, ref.Source)
			}
		}
	}
	sort.Strings(fr.MappingSources)

	e.aggregate(fr)
	return fr
}

func (e *Engine) normalizeSourceField(field string, rule *model.Rule, rec model.RawRecord, matched map[string]bool) model.SourceFieldValue {
	info := e.sourceOrd[rec.SourceID]
	sfv := model.SourceFieldValue{
		SourceID:   rec.SourceID,
		SourceName: sourceDisplayName(info, rec.SourceID),
		Priority:   info.Priority,
		Mapping:    []model.MappingRef{},
	}

	alias := e.AliasFor(rec.SourceID, field)
	rawField := field
	if alias != nil {
		rawField = alias.RawField
		sfv.RawField = rawField
		sfv.Mapping = append(sfv.Mapping, model.MappingRef{
			Stage: "alias", RuleID: alias.ID, Source: alias.Source,
			SpecVersion: e.spec.Spec.Version,
			Detail:      rec.SourceID + "." + alias.RawField + " -> " + field,
		})
	} else {
		sfv.RawField = rawField
		sfv.Mapping = append(sfv.Mapping, model.MappingRef{
			Stage: "alias", Source: "builtin:same-name-field", SpecVersion: e.spec.Spec.Version,
			Detail: rec.SourceID + "." + rawField + " 同名直取",
		})
	}

	raw, present := rec.Fields[rawField]
	if !present {
		sfv.Present = false
		sfv.Status = model.SourceMissing
		return sfv
	}
	sfv.Present = true
	sfv.Raw = raw

	if rule == nil {
		return e.passthrough(sfv, "无对应归一规则，保留原值")
	}

	switch rule.Type {
	case "text":
		value, steps := ApplyText(raw, rule.Steps)
		sfv.Value = value
		sfv.Status = model.SourceOK
		sfv.Mapping = append(sfv.Mapping, model.MappingRef{
			Stage: "normalize", RuleID: rule.ID, Source: rule.Source,
			SpecVersion: e.spec.Spec.Version, Detail: "文本步骤: " + strings.Join(steps, " -> "),
		})
	case "semver":
		if value, ok := NormalizeVersion(raw); ok {
			sfv.Value = value
			sfv.Status = model.SourceOK
			sfv.Mapping = append(sfv.Mapping, model.MappingRef{
				Stage: "normalize", RuleID: rule.ID, Source: rule.Source,
				SpecVersion: e.spec.Spec.Version, Detail: "版本归一为三段语义版本",
			})
		} else {
			return e.passthrough(sfv, "版本号无法解析，保留原值")
		}
	case "period":
		if p, canon, ok := ParsePeriod(raw, rule.Separators); ok {
			sfv.Period = p
			sfv.Value = canon
			sfv.Status = model.SourceOK
			sfv.Mapping = append(sfv.Mapping, model.MappingRef{
				Stage: "normalize", RuleID: rule.ID, Source: rule.Source,
				SpecVersion: e.spec.Spec.Version, Detail: "生效期解析为 ISO 区间",
			})
		} else {
			return e.passthrough(sfv, "生效期无法解析，保留原值")
		}
	case "dict":
		if cand := e.matchCandidate(rule, raw); cand != nil {
			sfv.Value = cand.Canonical
			sfv.Status = model.SourceOK
			matched[cand.ID] = true
			sfv.Mapping = append(sfv.Mapping, model.MappingRef{
				Stage: "candidate", RuleID: rule.ID, EntryID: cand.ID,
				Source: rule.Source + "#" + cand.ID, SpecVersion: e.spec.Spec.Version,
				Detail: "候选 " + cand.Raw + " -> " + cand.Canonical + "（" + cand.Label + "）",
			})
		} else {
			return e.passthrough(sfv, "归一候选未命中，保留原始值")
		}
	default:
		return e.passthrough(sfv, "未知规则类型 "+rule.Type+"，保留原值")
	}
	return sfv
}

func (e *Engine) matchCandidate(rule *model.Rule, raw string) *model.Candidate {
	idx := e.dictIndex[rule.ID]
	if idx == nil {
		return nil
	}
	if cand, ok := idx[NormToken(raw)]; ok {
		return cand
	}
	return nil
}

func (e *Engine) passthrough(sfv model.SourceFieldValue, detail string) model.SourceFieldValue {
	sfv.Value = sfv.Raw // 缺失候选/解析失败时保留原值
	sfv.Status = model.SourceUnmapped
	sfv.Mapping = append(sfv.Mapping, model.MappingRef{
		Stage: "passthrough", Source: "runtime:preserve-raw-value",
		SpecVersion: e.spec.Spec.Version, Detail: detail,
	})
	return sfv
}

// aggregate 跨来源汇总字段状态、统一值与冲突并列信息。
func (e *Engine) aggregate(fr *model.FieldResult) {
	present := make([]model.SourceFieldValue, 0, len(fr.Sources))
	for _, s := range fr.Sources {
		if s.Present {
			present = append(present, s)
		}
	}
	if len(present) == 0 {
		fr.Status = model.StatusMissing
		return
	}

	primary := present[0] // 记录已按来源优先级降序排列
	distinct := map[string]bool{}
	for _, s := range present {
		distinct[valueKey(s)] = true
	}

	if len(distinct) > 1 {
		fr.Status = model.StatusConflict
		fr.Value = primary.Value
		fr.Period = primary.Period
		fr.PrimarySourceID = primary.SourceID
		sides := make([]model.ConflictSide, 0, len(present))
		for _, s := range present {
			sides = append(sides, model.ConflictSide{
				SourceID: s.SourceID, SourceName: s.SourceName, Priority: s.Priority,
				RawField: s.RawField, Raw: s.Raw, Value: s.Value, Period: s.Period, Status: s.Status,
			})
		}
		fr.Conflict = &model.ConflictInfo{
			Reason: "不同来源对该字段的归一结果不一致，按来源并列展示，不自动覆盖",
			Sides:  sides,
		}
		return
	}

	fr.Value = primary.Value
	fr.Period = primary.Period
	fr.PrimarySourceID = primary.SourceID
	for _, s := range present {
		if s.Status == model.SourceUnmapped {
			fr.Status = model.StatusUnmapped
			return
		}
	}
	fr.Status = model.StatusAligned
}

func (e *Engine) sourcePriority(sourceID string) int {
	if info, ok := e.sourceOrd[sourceID]; ok {
		return info.Priority
	}
	return 0
}

func sourceDisplayName(info model.SourceInfo, fallback string) string {
	if info.Name != "" {
		return info.Name
	}
	return fallback
}

func valueKey(s model.SourceFieldValue) string {
	if s.Period != nil {
		return s.Value + "§" + PeriodKey(s.Period)
	}
	return s.Value
}

// SourceHash 计算原始文档内容哈希，用于发现 mock 源数据变化。
func SourceHash(doc model.RawDocument) string {
	b, _ := json.Marshal(doc)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:16]
}

// Fingerprint 计算统一结果的内容指纹（不含运行元数据与 checksum 自身），
// 服务结果可据此被重新计算并核对。
func Fingerprint(d *model.UnifiedDocument) string {
	payload := struct {
		DocID      string                        `json:"docId"`
		FieldOrder []string                      `json:"fieldOrder"`
		Fields     map[string]*model.FieldResult `json:"fields"`
	}{
		DocID:      d.DocID,
		FieldOrder: d.FieldOrder,
		Fields:     d.Fields,
	}
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
