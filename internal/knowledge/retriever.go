package knowledge

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Retriever 编排版本选择、证据合并、答案缓存、选择性过期、快照与审计。
type Retriever struct {
	catalog   *Catalog
	merger    EvidenceMerger
	matcher   FragmentMatcher
	clock     Clock
	snapshots *SnapshotStore
	audits    *AuditStore
	answers   *AnswerRegistry

	mu    sync.Mutex
	idSeq int
}

func NewRetriever(catalog *Catalog, merger EvidenceMerger, matcher FragmentMatcher,
	clock Clock, snapshots *SnapshotStore, audits *AuditStore, answers *AnswerRegistry) *Retriever {
	return &Retriever{
		catalog:   catalog,
		merger:    merger,
		matcher:   matcher,
		clock:     clock,
		snapshots: snapshots,
		audits:    audits,
		answers:   answers,
	}
}

func (r *Retriever) nextID(prefix string) string {
	r.idSeq++
	return fmt.Sprintf("%s-%d", prefix, r.idSeq)
}

// Retrieve 以时钟当前时点执行检索。
func (r *Retriever) Retrieve(query string) (*Answer, error) {
	return r.RetrieveAt(query, r.clock.Now())
}

// RetrieveAt 按指定查询时点执行检索，支持历史日期回看。
func (r *Retriever) RetrieveAt(query string, at time.Time) (*Answer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// 同一查询、同一查询时点仍有有效答案时复用缓存；受影响答案在 Ingest 时已被选择性过期。
	if cached := r.answers.ActiveByQueryAt(query, at); cached != nil {
		return cached, nil
	}

	chosen := SelectAcrossDocuments(r.catalog, at)
	docIDs := make([]string, 0, len(chosen))
	for docID := range chosen {
		docIDs = append(docIDs, docID)
	}
	sort.Strings(docIDs) // 确定性选取，保证同输入同结果

	var target *Version
	var fragments []*Fragment
	for _, docID := range docIDs {
		version := chosen[docID]
		if f := r.matcher.Match(query, version); len(f) > 0 {
			target = version
			fragments = f
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("%w: 查询 %q 在 %s 无命中", ErrNoVersion, query, at.Format("2006-01-02"))
	}

	// 一个答案只绑定一个版本的证据集，绝不跨版本混入片段。
	answer := &Answer{
		ID:        r.nextID("ans"),
		Query:     query,
		QueryAt:   at,
		CreatedAt: r.clock.Now(),
		Status:    AnswerActive,
	}
	set, err := r.merger.Merge(target, fragments, at)
	if err != nil {
		return nil, err
	}
	set.ID = r.nextID("es")
	set.Digest = digestEvidence(set)
	answer.Evidence = set
	answer.Content = fmt.Sprintf("[%s/%s] %s", target.DocumentID, target.ID, summarize(set))

	path, err := r.snapshots.Save(answer)
	if err != nil {
		return nil, err
	}
	answer.SnapshotPath = path

	audit := &AuditRecord{
		ID:           r.nextID("aud"),
		Type:         AuditRetrieve,
		At:           r.clock.Now(),
		Query:        query,
		QueryAt:      at,
		DocumentID:   answer.Evidence.DocumentID,
		VersionID:    answer.Evidence.VersionID,
		AnswerID:     answer.ID,
		EvidenceID:   answer.Evidence.ID,
		SnapshotPath: path,
		Detail:       fmt.Sprintf("证据集 %d 个片段，摘要 %s", len(answer.Evidence.Fragments), answer.Evidence.Digest),
	}
	if err := r.audits.Append(audit); err != nil {
		return nil, err
	}
	answer.AuditID = audit.ID
	r.answers.Put(answer)
	return answer, nil
}

func summarize(set *EvidenceSet) string {
	titles := make([]string, 0, len(set.Fragments))
	for _, f := range set.Fragments {
		titles = append(titles, f.Title)
	}
	return strings.Join(titles, "；")
}

// Ingest 模拟新版本到达：写入目录，只让受影响文档的答案过期，
// 旧引用的 JSON 快照文件原样保留，并对入库与每次过期分别留审计。
func (r *Retriever) Ingest(version *Version) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.catalog.Add(version)
	now := r.clock.Now()
	if err := r.audits.Append(&AuditRecord{
		ID:         r.nextID("aud"),
		Type:       AuditIngest,
		At:         now,
		DocumentID: version.DocumentID,
		VersionID:  version.ID,
		Reason:     version.Replaces,
		Detail: fmt.Sprintf("新版本生效自 %s%s",
			version.EffectiveFrom.Format("2006-01-02"),
			expireText(version.ExpiredAt)),
	}); err != nil {
		return err
	}

	reason := fmt.Sprintf("新版本 %s 到达（替换 %s）", version.ID, version.Replaces)
	affected := func(a *Answer) bool {
		// 受影响判定只看替换关系：答案引用的版本是否在新版本的替换链上。
		return inReplacementChain(r.catalog, version, a.Evidence.VersionID)
	}
	for _, answer := range r.answers.ExpireSuperseded(version.DocumentID, affected, reason) {
		if err := r.audits.Append(&AuditRecord{
			ID:           r.nextID("aud"),
			Type:         AuditExpire,
			At:           now,
			AnswerID:     answer.ID,
			DocumentID:   version.DocumentID,
			VersionID:    answer.Evidence.VersionID,
			EvidenceID:   answer.Evidence.ID,
			SnapshotPath: answer.SnapshotPath,
			Reason:       reason,
		}); err != nil {
			return err
		}
	}
	return nil
}

func expireText(t *time.Time) string {
	if t == nil {
		return ""
	}
	return "，失效于 " + t.Format("2006-01-02")
}
