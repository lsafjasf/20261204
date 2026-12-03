package normalize

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"

	"fieldnormalizer/internal/model"
)

// Impact 描述两份规范之间影响归一结果的变化。
type Impact struct {
	ChangedAliasIDs []string
	ChangedRuleIDs  []string
	TokenChanges    []model.TokenChange

	changedAliasSet map[string]bool
	changedRuleSet  map[string]bool
	changedTokenKey map[string]bool
}

// DiffSpecs 比较新旧规范，产出别名/规则/候选令牌三个粒度的变化。
// 字典规则的候选变化按“字段+令牌”单独追踪，使单个候选修订只影响真正使用该令牌的文档。
func DiffSpecs(oldSpec, newSpec *model.Spec) Impact {
	im := Impact{
		changedAliasSet: map[string]bool{},
		changedRuleSet:  map[string]bool{},
		changedTokenKey: map[string]bool{},
	}
	if oldSpec == nil {
		oldSpec = &model.Spec{}
	}
	im.diffAliases(oldSpec, newSpec)
	im.diffRules(oldSpec, newSpec)
	im.diffTokens(oldSpec, newSpec)
	return im
}

func (im *Impact) diffAliases(oldSpec, newSpec *model.Spec) {
	oldByID := map[string]model.AliasRule{}
	for _, a := range oldSpec.FieldAliases {
		oldByID[a.ID] = a
	}
	newByID := map[string]model.AliasRule{}
	for _, a := range newSpec.FieldAliases {
		newByID[a.ID] = a
	}
	for id, na := range newByID {
		oa, ok := oldByID[id]
		if !ok || aliasSignature(oa) != aliasSignature(na) {
			im.ChangedAliasIDs = append(im.ChangedAliasIDs, id)
			im.changedAliasSet[id] = true
		}
	}
	for id := range oldByID {
		if _, ok := newByID[id]; !ok {
			im.ChangedAliasIDs = append(im.ChangedAliasIDs, id)
			im.changedAliasSet[id] = true
		}
	}
	sort.Strings(im.ChangedAliasIDs)
}

func aliasSignature(a model.AliasRule) string {
	return strings.Join([]string{a.SourceID, a.RawField, a.Field}, "|")
}

func (im *Impact) diffRules(oldSpec, newSpec *model.Spec) {
	oldByID := map[string]model.Rule{}
	for _, r := range oldSpec.Rules {
		oldByID[r.ID] = r
	}
	for _, nr := range newSpec.Rules {
		or, ok := oldByID[nr.ID]
		if !ok || ruleSignature(or) != ruleSignature(nr) {
			im.ChangedRuleIDs = append(im.ChangedRuleIDs, nr.ID)
			im.changedRuleSet[nr.ID] = true
		}
	}
	for id := range oldByID {
		if _, ok := ruleByID(newSpec, id); !ok {
			im.ChangedRuleIDs = append(im.ChangedRuleIDs, id)
			im.changedRuleSet[id] = true
		}
	}
	sort.Strings(im.ChangedRuleIDs)
}

// ruleSignature 只覆盖规则的行为性配置；字典候选由 token diff 精细追踪，
// 规则来源指针/说明文字等元数据变化不单独触发文档重算。
func ruleSignature(r model.Rule) string {
	cp := r
	cp.Candidates = nil
	cp.Source = ""
	cp.Note = ""
	b, _ := json.Marshal(cp)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type tokenEntry struct {
	entryID   string
	canonical string
}

func tokenIndex(spec *model.Spec) map[string]tokenEntry {
	idx := map[string]tokenEntry{}
	for _, rule := range spec.Rules {
		if rule.Type != "dict" {
			continue
		}
		for _, cand := range rule.Candidates {
			for _, tok := range append([]string{cand.Raw}, cand.Aliases...) {
				key := tokenKey(rule.Field, tok)
				if key == "" {
					continue
				}
				idx[key] = tokenEntry{entryID: cand.ID, canonical: cand.Canonical}
			}
		}
	}
	return idx
}

func tokenKey(field, token string) string {
	n := NormToken(token)
	if n == "" {
		return ""
	}
	return field + "\x00" + n
}

func (im *Impact) diffTokens(oldSpec, newSpec *model.Spec) {
	oldIdx := tokenIndex(oldSpec)
	newIdx := tokenIndex(newSpec)
	keys := map[string]bool{}
	for k := range oldIdx {
		keys[k] = true
	}
	for k := range newIdx {
		keys[k] = true
	}
	for key := range keys {
		field, token, _ := strings.Cut(key, "\x00")
		old, okOld := oldIdx[key]
		neu, okNew := newIdx[key]
		switch {
		case okNew && !okOld:
			im.TokenChanges = append(im.TokenChanges, model.TokenChange{
				Field: field, Token: token, EntryID: neu.entryID, Change: "added",
				NewCanonical: neu.canonical,
			})
			im.changedTokenKey[key] = true
		case okOld && !okNew:
			im.TokenChanges = append(im.TokenChanges, model.TokenChange{
				Field: field, Token: token, EntryID: old.entryID, Change: "removed",
				OldCanonical: old.canonical,
			})
			im.changedTokenKey[key] = true
		case old.canonical != neu.canonical || old.entryID != neu.entryID:
			im.TokenChanges = append(im.TokenChanges, model.TokenChange{
				Field: field, Token: token, EntryID: neu.entryID, Change: "changed",
				OldCanonical: old.canonical, NewCanonical: neu.canonical,
			})
			im.changedTokenKey[key] = true
		}
	}
	sort.Slice(im.TokenChanges, func(i, j int) bool {
		if im.TokenChanges[i].Field != im.TokenChanges[j].Field {
			return im.TokenChanges[i].Field < im.TokenChanges[j].Field
		}
		return im.TokenChanges[i].Token < im.TokenChanges[j].Token
	})
}

// AffectedDocIDs 依据规范变化与新规范别名，找出引用了变化映射的文档。
func (im Impact) AffectedDocIDs(docs []model.RawDocument, newSpec *model.Spec) map[string]bool {
	e := New(newSpec, nil)
	affected := map[string]bool{}
	for _, doc := range docs {
		for _, rec := range doc.Records {
			for rawField, rawVal := range rec.Fields {
				if a := e.AliasByRawField(rec.SourceID, rawField); a != nil && im.changedAliasSet[a.ID] {
					affected[doc.DocID] = true
				}
				field := rawField
				if a := e.AliasByRawField(rec.SourceID, rawField); a != nil {
					field = a.Field
				}
				if rule := e.RuleFor(field); rule != nil && im.changedRuleSet[rule.ID] {
					affected[doc.DocID] = true
				}
				if key := tokenKey(field, rawVal); im.changedTokenKey[key] {
					affected[doc.DocID] = true
				}
			}
		}
	}
	return affected
}

func ruleByID(spec *model.Spec, id string) (model.Rule, bool) {
	for _, r := range spec.Rules {
		if r.ID == id {
			return r, true
		}
	}
	return model.Rule{}, false
}

// HashChangedDocs 对比当前原始文档哈希与已存结果哈希，返回源数据变化的文档。
func HashChangedDocs(docs []model.RawDocument, stored map[string]*model.UnifiedDocument) map[string]bool {
	changed := map[string]bool{}
	for _, doc := range docs {
		storedDoc, ok := stored[doc.DocID]
		if !ok || storedDoc.SourceHash != SourceHash(doc) {
			changed[doc.DocID] = true
		}
	}
	return changed
}

// SortedIDs 返回有序的文档 ID 列表。
func SortedIDs(docs []model.RawDocument) []string {
	ids := make([]string, 0, len(docs))
	for _, d := range docs {
		ids = append(ids, d.DocID)
	}
	sort.Strings(ids)
	return ids
}
