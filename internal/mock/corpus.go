// Package mock provides the local stand-ins for external services:
// a multilingual document corpus and a deterministic rule-based translator.
// Nothing here performs real network calls.
package mock

import "xling/internal/langdetect"

// Document is a searchable document. Content is always kept in its original
// language; retrieval may match on translated text but citations return this
// original content untouched.
type Document struct {
	ID       string          `json:"id"`
	Title    string          `json:"title"`
	Content  string          `json:"content"`
	Language langdetect.Code `json:"language"`
	Source   string          `json:"source"`
}

// Corpus is the fixed local document set used by the demo.
func Corpus() []Document {
	return []Document{
		{
			ID:       "doc-en-01",
			Title:    "Container orchestration basics",
			Content:  "A container packages an application and its dependencies. Orchestrators schedule container replicas across nodes and restart failed containers automatically.",
			Language: langdetect.English,
			Source:   "local-mock://docs/container-basics",
		},
		{
			ID:       "doc-en-02",
			Title:    "Measuring latency and throughput",
			Content:  "Latency measures the delay of a single request while throughput measures how many requests the system processes per second. Caching reduces latency and improves throughput.",
			Language: langdetect.English,
			Source:   "local-mock://docs/perf-metrics",
		},
		{
			ID:       "doc-en-03",
			Title:    "Backup and restore runbook",
			Content:  "Take a daily backup of the database and verify each backup with a restore drill. A backup is only useful when the restore procedure works.",
			Language: langdetect.English,
			Source:   "local-mock://runbooks/backup",
		},
		{
			ID:       "doc-zh-01",
			Title:    "容器部署实践",
			Content:  "容器将应用及其依赖一起打包。编排系统在多个节点上调度容器副本，并自动重启发生故障的容器。",
			Language: langdetect.Chinese,
			Source:   "local-mock://zh/container-deploy",
		},
		{
			ID:       "doc-zh-02",
			Title:    "数据库备份策略",
			Content:  "每天对数据库执行备份，并通过恢复演练验证备份可用性。缓存可以降低数据库的读取延迟。",
			Language: langdetect.Chinese,
			Source:   "local-mock://zh/db-backup",
		},
		{
			ID:       "doc-ja-01",
			Title:    "コンテナとオーケストレーション",
			Content:  "コンテナはアプリケーションと依存関係をまとめてパッケージします。オーケストレーターはコンテナのレプリカをノード間でスケジュールします。",
			Language: langdetect.Japanese,
			Source:   "local-mock://ja/container",
		},
		{
			ID:       "doc-fr-01",
			Title:    "Guide de sauvegarde",
			Content:  "Une sauvegarde quotidienne de la base de données est indispensable. Testez la restauration après chaque sauvegarde.",
			Language: langdetect.French,
			Source:   "local-mock://fr/sauvegarde",
		},
	}
}
