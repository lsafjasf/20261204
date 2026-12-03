package retrieval

// Document 是本地语料中的一篇文档。
type Document struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Content  string `json:"content"`
	Category string `json:"category"`
}

// Corpus 是内置的本地 mock 语料，覆盖技术、运维、计费等主题，
// 用于在不依赖外部检索服务的情况下演示分级召回。
var Corpus = []Document{
	{
		ID:       "doc-001",
		Title:    "Go 并发编程入门：goroutine 与 channel",
		Content:  "goroutine 是 Go 语言轻量级线程，通过 go 关键字启动；channel 用于在 goroutine 之间传递数据，用 select 同时监听多个 channel。",
		Category: "技术",
	},
	{
		ID:       "doc-002",
		Title:    "Go context 包使用指南",
		Content:  "context.Context 用于在调用链之间传递截止时间、取消信号和请求范围的值，超时后 ctx.Done() 通道关闭，可及时取消 goroutine 防止泄漏。",
		Category: "技术",
	},
	{
		ID:       "doc-003",
		Title:    "Go 内存模型与 GC 调优",
		Content:  "Go 使用并发三色标记清除垃圾回收器，通过 GOGC 控制触发频率；减少指针和小对象分配可以降低 GC 压力、提升吞吐量。",
		Category: "技术",
	},
	{
		ID:       "doc-004",
		Title:    "HTTP 服务超时配置最佳实践",
		Content:  "生产环境的 HTTP 服务应配置 ReadTimeout、WriteTimeout 和 IdleTimeout，反向代理还需设置上游超时，避免慢连接耗尽文件描述符。",
		Category: "运维",
	},
	{
		ID:       "doc-005",
		Title:    "容器 OOMKilled 排查手册",
		Content:  "容器被 OOMKilled 通常因为内存限制低于工作集，先通过 kubectl describe pod 查看退出码 137，再调整 resources.limits.memory 或排查内存泄漏。",
		Category: "运维",
	},
	{
		ID:       "doc-006",
		Title:    "Kubernetes Pod 一直处于 Pending 的原因",
		Content:  "Pod Pending 常见原因包括资源不足无法调度、节点污点未容忍、PVC 未绑定；kubectl describe pod 的 Events 会给出调度器的具体失败原因。",
		Category: "运维",
	},
	{
		ID:       "doc-007",
		Title:    "PostgreSQL 慢查询优化",
		Content:  "使用 EXPLAIN ANALYZE 查看执行计划，关注顺序扫描大表和行数估算偏差；为过滤条件建立合适的 B-Tree 索引并及时 ANALYZE 统计信息。",
		Category: "数据库",
	},
	{
		ID:       "doc-008",
		Title:    "Redis 缓存击穿与穿透防护",
		Content:  "热点 key 过期导致击穿可用 singleflight 合并回源；大量查询不存在的 key 造成穿透时，使用布隆过滤器或缓存空值进行拦截。",
		Category: "数据库",
	},
	{
		ID:       "doc-009",
		Title:    "云主机账单异常上涨排查",
		Content:  "账单上涨先在费用中心按实例与时间段拆分用量，常见原因是预留实例到期回落按量计费、磁盘快照累积或公网出口流量超标。",
		Category: "计费",
	},
	{
		ID:       "doc-010",
		Title:    "对象存储请求次数计费说明",
		Content:  "对象存储按存储量、请求次数和外网下行流量计费；GET 请求单价低但海量小文件场景请求数费用可能超过存储费用，建议合并小文件。",
		Category: "计费",
	},
	{
		ID:       "doc-011",
		Title:    "退款流程与到账时间",
		Content:  "多付或错付账单可在控制台提交退款工单，财务审核一般需要三到五个工作日，退款按原支付渠道返回，到账时间以银行处理为准。",
		Category: "计费",
	},
	{
		ID:       "doc-012",
		Title:    "日志采集管道 ELK 架构",
		Content:  "Filebeat 采集节点日志发送到 Kafka 缓冲，Logstash 清洗转换后写入 Elasticsearch，Kibana 提供检索与可视化，适合大规模日志检索场景。",
		Category: "运维",
	},
}

// DocByID 返回按 ID 索引的语料表。
func DocByID() map[string]Document {
	m := make(map[string]Document, len(Corpus))
	for _, doc := range Corpus {
		m[doc.ID] = doc
	}
	return m
}
