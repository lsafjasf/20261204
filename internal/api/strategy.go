package api

import (
	"embed"
	"net/http"

	"escsearch/internal/strategy"
)

//go:embed web/index.html
var dashboardFS embed.FS

// LevelView 是策略页展示的单级配置。
type LevelView struct {
	Level       int    `json:"level"`
	Name        string `json:"name"`
	Cost        int    `json:"cost"`
	TopK        int    `json:"topK"`
	ExpandQuery bool   `json:"expandQuery"`
	Rerank      bool   `json:"rerank"`
	DeepRerank  bool   `json:"deepRerank"`
	Description string `json:"description"`
}

var levelDescriptions = map[strategy.Level]string{
	strategy.LevelBasicRecall:    "最低成本：本地 BM25 基础召回，候选少、无查询扩展",
	strategy.LevelExpandedRecall: "增加召回预算：同义词扩展查询词，扩大候选覆盖面",
	strategy.LevelRerank:         "增加重排预算：对召回候选做本地 mock 精排，提升相关性",
	strategy.LevelDeepRerank:     "最高成本：深度重排权重，最大化候选数量与精度",
}

func (h *Handler) strategyPage(w http.ResponseWriter, _ *http.Request) {
	levels := make([]LevelView, 0, len(strategy.DefaultLevels))
	for _, cfg := range strategy.DefaultLevels {
		levels = append(levels, LevelView{
			Level:       int(cfg.Level),
			Name:        cfg.Name,
			Cost:        cfg.Cost,
			TopK:        cfg.TopK,
			ExpandQuery: cfg.ExpandQuery,
			Rerank:      cfg.Rerank,
			DeepRerank:  cfg.DeepRerank,
			Description: levelDescriptions[cfg.Level],
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"levels":         levels,
		"defaultBudget":  h.budget,
		"confidenceGate": strategy.DefaultConfidenceGate,
		"clarification": map[string]any{
			"mock": true,
			"rule": "预算耗尽或达到最高级别仍不达标时，由本地规则模板生成澄清问题，不调用真实模型",
		},
		"pause": map[string]any{
			"supported": true,
			"rule":      "暂停在级别之间生效，当前级别执行完毕后挂起，恢复后继续后续级别",
		},
		"persistence": "每级决策与新增证据实时写入 JSON 文件（原子替换）",
	})
}

func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := dashboardFS.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, "看板资源缺失", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}
