package strategy

// LevelConfig 描述一个检索级别的成本与检索参数。
type LevelConfig struct {
	Level       Level
	Name        string
	Cost        int  // 执行该级别消耗的预算单位
	TopK        int  // 召回候选数量
	ExpandQuery bool // 是否做同义词扩展（模拟更大召回面）
	Rerank      bool // 是否对候选做重排
	DeepRerank  bool // 是否使用深度重排权重
}

// DefaultLevels 是从低成本到高成本的四级升级链路。
var DefaultLevels = []LevelConfig{
	{
		Level:       LevelBasicRecall,
		Name:        "基础召回",
		Cost:        1,
		TopK:        3,
		ExpandQuery: false,
		Rerank:      false,
	},
	{
		Level:       LevelExpandedRecall,
		Name:        "扩大召回",
		Cost:        2,
		TopK:        6,
		ExpandQuery: true,
		Rerank:      false,
	},
	{
		Level:       LevelRerank,
		Name:        "重排",
		Cost:        3,
		TopK:        6,
		ExpandQuery: true,
		Rerank:      true,
		DeepRerank:  false,
	},
	{
		Level:       LevelDeepRerank,
		Name:        "深度重排",
		Cost:        5,
		TopK:        8,
		ExpandQuery: true,
		Rerank:      true,
		DeepRerank:  true,
	},
}

// DefaultBudget 是默认总预算（单位与各级 Cost 一致）。
const DefaultBudget = 10

// DefaultConfidenceGate 是默认置信度门槛，低于该值才继续升级。
const DefaultConfidenceGate = 0.62
