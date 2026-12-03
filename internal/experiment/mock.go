package experiment

import (
	"crypto/sha256"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"sort"
	"strings"
	"time"
	"unicode"
)

type mockDocument struct {
	ID      string
	Title   string
	Snippet string
	Tags    []string
}

var mockCorpus = []mockDocument{
	{
		ID:      "kb-01",
		Title:   "会话稳定分流",
		Snippet: "同一会话必须复用首次分配的实验组，配置切换只影响后续样本。",
		Tags:    []string{"会话", "分流", "分组", "稳定", "实验"},
	},
	{
		ID:      "kb-02",
		Title:   "按用户哈希分桶",
		Snippet: "对用户标识做确定性哈希，再按流量比例落入 A 或 B 桶。",
		Tags:    []string{"用户", "哈希", "比例", "流量", "分桶"},
	},
	{
		ID:      "kb-03",
		Title:   "混合检索召回",
		Snippet: "混合检索结合语义向量与关键词得分，通常覆盖更完整但成本更高。",
		Tags:    []string{"混合", "检索", "向量", "语义", "召回", "证据"},
	},
	{
		ID:      "kb-04",
		Title:   "关键词倒排检索",
		Snippet: "关键词检索依赖词项精确命中，延迟与成本较低，但可能漏掉同义表达。",
		Tags:    []string{"关键词", "倒排", "检索", "成本", "延迟"},
	},
	{
		ID:      "kb-05",
		Title:   "证据覆盖",
		Snippet: "证据覆盖衡量回答所引用材料对问题关键点的覆盖程度，需要随样本落盘。",
		Tags:    []string{"证据", "覆盖", "引用", "回答", "质量"},
	},
	{
		ID:      "kb-06",
		Title:   "样本量与显著性",
		Snippet: "每组样本不足时不能直接宣布胜出，应等待达到最小样本量并检查置信区间。",
		Tags:    []string{"样本", "显著性", "置信区间", "实验", "判定"},
	},
	{
		ID:      "kb-07",
		Title:   "版本切换保留历史",
		Snippet: "新配置应生成独立版本号，旧版本的结果不得覆盖或删除。",
		Tags:    []string{"版本", "切换", "历史", "结果", "配置"},
	},
	{
		ID:      "kb-08",
		Title:   "JSON 原子落盘",
		Snippet: "同步实验数据时可写入临时文件并原子替换，避免进程中断留下半份 JSON。",
		Tags:    []string{"JSON", "持久化", "原子", "文件", "同步"},
	},
	{
		ID:      "kb-09",
		Title:   "回答质量评分",
		Snippet: "质量样本通常综合正确性、完整性与表达清晰度；本地 mock 可用于联调。",
		Tags:    []string{"回答", "质量", "评分", "mock", "正确性"},
	},
	{
		ID:      "kb-10",
		Title:   "请求成本观测",
		Snippet: "成本样本应记录输入输出 token、耗时与单次费用，便于和质量做联合比较。",
		Tags:    []string{"成本", "token", "耗时", "费用", "观测"},
	},
	{
		ID:      "kb-11",
		Title:   "实验页面回读",
		Snippet: "页面按版本读取实验报告和结果明细，并可下载完整 JSON 进行复核。",
		Tags:    []string{"页面", "回读", "报告", "明细", "JSON"},
	},
	{
		ID:      "kb-12",
		Title:   "知识问答链路",
		Snippet: "知识问答先检索证据，再生成回答，并记录证据覆盖、质量与成本。",
		Tags:    []string{"知识", "问答", "证据", "生成", "检索"},
	},
}

type scoredDocument struct {
	mockDocument
	Score float64
}

func mockAnswer(now time.Time, session Session, version ExperimentVersion, config RetrievalConfig, question string) (Result, error) {
	id, err := randomID("res_")
	if err != nil {
		return Result{}, err
	}
	query := strings.ToLower(strings.TrimSpace(question))
	documents := rankDocuments(query, config)
	seed := mockSeed(session.ID, version.ID, session.Variant, question)
	rng := rand.New(rand.NewPCG(seed[0], seed[1]))

	coverage := evidenceCoverage(documents, config, rng)
	quality := answerQuality(documents, coverage, config, rng)
	cost := answerCost(question, config, rng)
	evidenceItems := make([]EvidenceItem, 0, len(documents))
	answerParts := make([]string, 0, 2)
	for i, document := range documents {
		evidenceItems = append(evidenceItems, EvidenceItem{
			DocumentID: document.ID,
			Title:      document.Title,
			Snippet:    document.Snippet,
			Score:      round(document.Score, 2),
		})
		if i < 2 {
			answerParts = append(answerParts, document.Snippet)
		}
	}

	return Result{
		ID:        id,
		SessionID: session.ID,
		UserID:    session.UserID,
		VersionID: version.ID,
		Variant:   session.Variant,
		Question:  question,
		Config:    config,
		Evidence: EvidenceSample{
			Coverage:  round(coverage, 3),
			Retrieved: evidenceItems,
			Rationale: evidenceRationale(documents, config),
		},
		Quality: QualitySample{
			Score:     round(quality, 3),
			Rationale: qualityRationale(coverage, config),
			Answer:    strings.Join(answerParts, " "),
		},
		Cost: CostSample{
			USD:       round(cost.usd, 6),
			LatencyMS: cost.latencyMS,
			InputTok:  cost.inputTokens,
			OutputTok: cost.outputTokens,
		},
		CreatedAt: now,
	}, nil
}

func rankDocuments(query string, config RetrievalConfig) []scoredDocument {
	scored := make([]scoredDocument, 0, len(mockCorpus))
	for _, document := range mockCorpus {
		score := documentScore(query, document, config.Strategy)
		scored = append(scored, scoredDocument{mockDocument: document, Score: score})
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].Score == scored[j].Score {
			return scored[i].ID < scored[j].ID
		}
		return scored[i].Score > scored[j].Score
	})
	if len(scored) > config.TopK {
		scored = scored[:config.TopK]
	}
	return scored
}

func documentScore(query string, document mockDocument, strategy string) float64 {
	var score float64
	for _, tag := range document.Tags {
		if strings.Contains(query, strings.ToLower(tag)) {
			score += 2.4
		}
	}
	text := strings.ToLower(document.Title + " " + document.Snippet)
	for _, term := range queryTerms(query) {
		if strings.Contains(text, term) {
			score += 0.7
		}
	}
	if strategy == "hybrid" && score > 0 {
		score += 0.8 + math.Min(score*0.08, 1.2)
	}
	if score == 0 {
		score = 0.15
	}
	return score
}

func queryTerms(query string) []string {
	fields := strings.FieldsFunc(query, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
	})
	terms := make([]string, 0, len(fields))
	for _, field := range fields {
		if len([]rune(field)) > 1 {
			terms = append(terms, field)
		}
	}
	return terms
}

func evidenceCoverage(documents []scoredDocument, config RetrievalConfig, rng *rand.Rand) float64 {
	var relevance float64
	for _, document := range documents {
		relevance += math.Min(document.Score, 8)
	}
	coverage := 0.48 + math.Min(relevance*0.021, 0.36) + rng.Float64()*0.08 - 0.03
	if config.Strategy == "hybrid" {
		coverage += 0.025
	}
	return clamp(coverage, 0.30, 0.98)
}

func answerQuality(documents []scoredDocument, coverage float64, config RetrievalConfig, rng *rand.Rand) float64 {
	quality := coverage*0.66 + 0.18 + rng.Float64()*0.12
	if config.Strategy == "hybrid" {
		quality += 0.025
	}
	if len(documents) == 0 {
		quality -= 0.1
	}
	return clamp(quality, 0.25, 0.98)
}

type mockCost struct {
	usd          float64
	latencyMS    int
	inputTokens  int
	outputTokens int
}

func answerCost(question string, config RetrievalConfig, rng *rand.Rand) mockCost {
	inputTokens := int(float64(len([]rune(question))) * 0.8)
	inputTokens += 90 + config.TopK*22
	outputTokens := 55 + config.TopK*20 + rng.IntN(35)
	usd := float64(inputTokens)*0.0000009 + float64(outputTokens)*0.0000019
	usd *= 0.9 + rng.Float64()*0.2
	latency := 35 + config.TopK*9 + rng.IntN(28)
	if config.Strategy == "hybrid" {
		inputTokens += 35
		usd += 0.00024
		latency += 48 + rng.IntN(35)
	}
	return mockCost{
		usd:          usd,
		latencyMS:    latency,
		inputTokens:  inputTokens,
		outputTokens: outputTokens,
	}
}

func mockSeed(sessionID, versionID, variant, question string) [2]uint64 {
	sum := sha256.Sum256([]byte(sessionID + "|" + versionID + "|" + variant + "|" + question))
	return [2]uint64{
		binary.BigEndian.Uint64(sum[0:8]),
		binary.BigEndian.Uint64(sum[8:16]),
	}
}

func evidenceRationale(documents []scoredDocument, config RetrievalConfig) string {
	matched := 0
	for _, document := range documents {
		if document.Score >= 2.4 {
			matched++
		}
	}
	return "本地 mock 以 " + config.Strategy + " 策略召回 " +
		itoa(len(documents)) + " 条材料，其中 " + itoa(matched) + " 条为强匹配。"
}

func qualityRationale(coverage float64, config RetrievalConfig) string {
	return "本地 mock 质量分由证据覆盖、配置策略和确定性噪声合成；覆盖率为 " +
		percent(coverage) + "。"
}

func percent(value float64) string {
	return itoa(int(math.Round(value*100))) + "%"
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	result := ""
	for value > 0 {
		result = string(rune('0'+value%10)) + result
		value /= 10
	}
	return result
}

func round(value float64, places int) float64 {
	scale := math.Pow10(places)
	return math.Round(value*scale) / scale
}

func clamp(value, low, high float64) float64 {
	return math.Max(low, math.Min(high, value))
}
