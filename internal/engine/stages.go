package engine

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"searchfault/internal/faults"
	"searchfault/internal/mockdata"
)

func (e *Engine) executeStage(stage faults.StageName, attempt *faults.Attempt) (string, *stageIssue) {
	switch stage {
	case faults.StageParse:
		return e.runParse(attempt)
	case faults.StageIndexLookup:
		return e.runIndexLookup(attempt)
	case faults.StageAuthorize:
		return e.runAuthorize(attempt)
	case faults.StageRetrieve:
		return e.runRetrieve(attempt)
	case faults.StageRerank:
		return e.runRerank(attempt)
	default:
		return "", &stageIssue{
			kind:    faults.FailureUnresolved,
			summary: fmt.Sprintf("未知检索阶段 %q", stage),
			checks:  []faults.EvidenceCheck{check("stage", string(stage))},
		}
	}
}

func (e *Engine) runParse(attempt *faults.Attempt) (string, *stageIssue) {
	parsed, err := ParseQuery(attempt.Request.Query)
	if err != nil {
		checks := []faults.EvidenceCheck{
			check("原始查询", attempt.Request.Query),
			check("解析错误", err.Error()),
		}
		var parseErr *QueryParseError
		if errors.As(err, &parseErr) {
			checks = append(checks,
				check("错误位置", fmt.Sprintf("第 %d 个字符", parseErr.Position)),
				check("修复提示", parseErr.Hint),
			)
		}
		return "", &stageIssue{
			kind:    faults.FailureUnresolved,
			summary: "查询解析失败：" + err.Error(),
			checks:  checks,
		}
	}
	attempt.State.Query = parsed.Normalized
	attempt.State.Terms = parsed.Terms
	attempt.State.Phrases = parsed.Phrases
	return fmt.Sprintf("解析出 %d 个词项、%d 个短语", len(parsed.Terms), len(parsed.Phrases)), nil
}

func (e *Engine) runIndexLookup(attempt *faults.Attempt) (string, *stageIssue) {
	state := attempt.State
	state.IndexName = attempt.Request.Index
	state.IndexFound = false
	state.IndexStatus = "not_found"
	state.IndexTitle = ""
	state.AllowedTenants = nil
	state.Documents = nil

	index, found := e.config.Indexes.Lookup(attempt.Request.Index)
	if !found {
		return "", &stageIssue{
			kind:    faults.FailureIndexMissing,
			summary: fmt.Sprintf("索引 %q 不存在于当前索引目录", attempt.Request.Index),
			checks: []faults.EvidenceCheck{
				check("请求索引", attempt.Request.Index),
				check("索引状态", "not_found"),
				check("可用索引", joinQuoted(e.config.Indexes.Names())),
				check("默认索引", e.config.Indexes.DefaultIndex),
			},
		}
	}
	state.IndexFound = true
	state.IndexStatus = index.Status
	state.IndexTitle = index.Title
	state.AllowedTenants = append([]string(nil), index.AllowedTenants...)
	state.RerankMode = index.RerankMode
	for _, document := range index.Documents {
		state.Documents = append(state.Documents, faults.Document{
			ID:    document.ID,
			Title: document.Title,
			Body:  document.Body,
			Terms: append([]string(nil), document.Terms...),
		})
	}
	if index.Status != "ready" {
		return "", &stageIssue{
			kind:    faults.FailureIndexMissing,
			summary: fmt.Sprintf("索引 %q 状态为 %s，当前不可检索", index.Name, index.Status),
			checks: []faults.EvidenceCheck{
				check("请求索引", attempt.Request.Index),
				check("索引标题", index.Title),
				check("索引状态", index.Status),
				check("可用索引", joinQuoted(e.config.Indexes.Names())),
			},
		}
	}
	return fmt.Sprintf("定位索引 %s，载入 %d 篇文档", index.Name, len(index.Documents)), nil
}

func (e *Engine) runAuthorize(attempt *faults.Attempt) (string, *stageIssue) {
	state := attempt.State
	tenant := mockdata.NormalizeTenant(attempt.Request.Tenant)
	state.Tenant = tenant
	state.Authorized = false
	for _, allowed := range state.AllowedTenants {
		if allowed == "*" || mockdata.NormalizeTenant(allowed) == tenant {
			state.Authorized = true
			break
		}
	}
	if !state.Authorized {
		identity := tenant
		if identity == "" {
			identity = "（空身份）"
		}
		state.Documents = nil
		state.Matches = nil
		state.Results = nil
		return "", &stageIssue{
			kind:    faults.FailurePermissionDenied,
			summary: fmt.Sprintf("身份 %q 无权访问索引 %q", identity, state.IndexName),
			checks: []faults.EvidenceCheck{
				check("请求身份", identity),
				check("目标索引", state.IndexName),
				check("索引 ACL", joinQuoted(state.AllowedTenants)),
				check("策略结果", "deny"),
			},
		}
	}
	return fmt.Sprintf("身份 %q 通过索引 ACL 校验", tenant), nil
}

func (e *Engine) runRetrieve(attempt *faults.Attempt) (string, *stageIssue) {
	state := attempt.State
	state.Matches = nil
	terms := normalizedTerms(state.Terms)
	for _, document := range state.Documents {
		score := scoreDocument(document, terms, state.Phrases)
		if score == 0 {
			continue
		}
		document.Score = score
		state.Matches = append(state.Matches, document)
	}
	sort.SliceStable(state.Matches, func(i, j int) bool {
		if state.Matches[i].Score == state.Matches[j].Score {
			return state.Matches[i].ID < state.Matches[j].ID
		}
		return state.Matches[i].Score > state.Matches[j].Score
	})
	if len(state.Matches) == 0 {
		return "", &stageIssue{
			kind:    faults.FailureNoMatch,
			summary: fmt.Sprintf("索引 %q 的 %d 篇候选文档中没有命中", state.IndexName, len(state.Documents)),
			checks: []faults.EvidenceCheck{
				check("索引", state.IndexName),
				check("解析词项", joinQuoted(state.Terms)),
				check("解析短语", joinQuoted(state.Phrases)),
				check("候选文档数", fmt.Sprintf("%d", len(state.Documents))),
				check("匹配策略", "词项/短语与标题、正文、索引词表做不区分大小写的包含匹配"),
			},
		}
	}
	return fmt.Sprintf("从 %d 篇文档中召回 %d 篇候选", len(state.Documents), len(state.Matches)), nil
}

func (e *Engine) runRerank(attempt *faults.Attempt) (string, *stageIssue) {
	state := attempt.State
	requested := strings.ToLower(strings.TrimSpace(attempt.Request.RerankMode))
	effective := state.RerankMode
	switch requested {
	case "", "auto":
	case "safe", "healthy":
		effective = "healthy"
	case "force_error", "faulty":
		effective = "faulty"
	default:
		return "", &stageIssue{
			kind:    faults.FailureRerankError,
			summary: fmt.Sprintf("不支持的重排模式 %q", attempt.Request.RerankMode),
			checks: []faults.EvidenceCheck{
				check("请求模式", attempt.Request.RerankMode),
				check("候选数", fmt.Sprintf("%d", len(state.Matches))),
				check("支持模式", "auto, safe, force_error"),
			},
		}
	}
	state.RerankMode = effective
	results, err := rerankDocuments(state.Matches, effective)
	if err != nil {
		return "", &stageIssue{
			kind:    faults.FailureRerankError,
			summary: "重排阶段异常：" + err.Error(),
			checks: []faults.EvidenceCheck{
				check("重排模式", effective),
				check("请求模式", attempt.Request.RerankMode),
				check("候选数", fmt.Sprintf("%d", len(state.Matches))),
				check("重排错误", err.Error()),
			},
		}
	}
	state.Results = results
	return fmt.Sprintf("重排完成 %d 条结果", len(results)), nil
}

func normalizedTerms(terms []string) []string {
	out := make([]string, 0, len(terms))
	for _, term := range terms {
		term = strings.ToLower(strings.TrimSpace(term))
		if term != "" {
			out = append(out, term)
		}
	}
	return out
}

func scoreDocument(document faults.Document, terms, phrases []string) int {
	title := strings.ToLower(document.Title)
	body := strings.ToLower(document.Body)
	termList := strings.ToLower(strings.Join(document.Terms, " "))
	score := 0
	for _, term := range terms {
		switch {
		case strings.Contains(title, term):
			score += 4
		case strings.Contains(termList, term):
			score += 3
		case strings.Contains(body, term):
			score += 1
		}
	}
	for _, phrase := range phrases {
		normalized := strings.ToLower(strings.TrimSpace(phrase))
		if normalized == "" {
			continue
		}
		if strings.Contains(title, normalized) || strings.Contains(body, normalized) {
			score += 5
		}
	}
	return score
}

func rerankDocuments(matches []faults.Document, mode string) ([]faults.RankedDoc, error) {
	if mode == "faulty" {
		score := math.NaN()
		if math.IsNaN(score) {
			return nil, errors.New("重排 worker 返回 NaN 分数，候选批次已丢弃")
		}
	}
	ranked := make([]faults.RankedDoc, 0, len(matches))
	for _, document := range matches {
		score := float64(document.Score)
		if math.IsNaN(score) || math.IsInf(score, 0) {
			return nil, errors.New("重排 worker 返回非法分数")
		}
		ranked = append(ranked, faults.RankedDoc{
			ID:      document.ID,
			Title:   document.Title,
			Score:   score,
			Snippet: snippet(document.Body, 48),
		})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].Score == ranked[j].Score {
			return ranked[i].ID < ranked[j].ID
		}
		return ranked[i].Score > ranked[j].Score
	})
	for index := range ranked {
		ranked[index].Rank = index + 1
	}
	return ranked, nil
}

func snippet(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}
