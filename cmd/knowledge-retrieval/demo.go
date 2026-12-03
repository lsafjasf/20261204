package main

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/example/knowledge-retrieval/internal/app"
	"github.com/example/knowledge-retrieval/internal/knowledge"
	"github.com/example/knowledge-retrieval/internal/mockdata"
)

func ingestV3Version() *knowledge.Version { return mockdata.ReimburseV3() }

// runDemo 用临时目录完整演示：
// 时点回看选版本 → 多文档选择性过期 → 旧引用快照保留 → 审计可核对 → 混合版本拒绝。
func runDemo() error {
	const dir = "data/demo"
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	c, err := app.Build(dir, knowledge.FixedClock{T: mustDate("2026-02-01")})
	if err != nil {
		return err
	}

	fmt.Println("== 1. 按查询时点回看（生效期/失效期 + 替换关系过滤）==")
	checkpoints := []string{"2025-06-01", "2025-08-01"}
	var reimburseAnswer, securityAnswer *knowledge.Answer
	for _, d := range checkpoints {
		at, err := knowledge.ParseDate(d)
		if err != nil {
			return err
		}
		answer, err := c.Retriever.RetrieveAt("住宿标准 报销", at)
		if d == "2025-08-01" {
			reimburseAnswer = answer
		}
		if err != nil {
			fmt.Printf("  %s 无生效版本（%v）\n", d, err)
			continue
		}
		fmt.Printf("  %s 命中版本 %s（证据集 %s）\n", d, answer.Evidence.VersionID, answer.Evidence.ID)
	}
	// v2 生效期内另一时点的“现行答案”：v3 入库后在该答案查询时点完成替换判定并使其过期。
	currentAnswer, err := c.Retriever.RetrieveAt("住宿标准 报销", mustDate("2025-10-01"))
	if err != nil {
		return err
	}

	fmt.Println("== 2. 另一个文档的答案（不应被报销制度新版本影响）==")
	securityAnswer, err = c.Retriever.RetrieveAt("密码 安全", mustDate("2025-08-01"))
	if err != nil {
		return err
	}
	fmt.Printf("  安全制度答案 %s 状态=%s\n", securityAnswer.ID, securityAnswer.Status)

	fmt.Println("== 3. 新版本 v3 到达：仅受影响答案过期，历史答案与其他文档答案保留 ==")
	if err := c.Retriever.Ingest(mockdata.ReimburseV3()); err != nil {
		return err
	}
	expired, ok := c.Answers.Get(currentAnswer.ID)
	if !ok {
		return errors.New("丢失报销答案")
	}
	fmt.Printf("  报销答案 %s 状态=%s 原因=%s\n", expired.ID, expired.Status, expired.ExpiredReason)
	history, _ := c.Answers.Get(reimburseAnswer.ID)
	fmt.Printf("  历史报销答案 %s（查询时点 %s）状态=%s，旧引用快照仍保留\n",
		history.ID, history.QueryAt.Format("2006-01-02"), history.Status)
	stillActive, _ := c.Answers.Get(securityAnswer.ID)
	fmt.Printf("  安全答案（不同文档）%s 状态=%s，未被本次发布影响（快照 %s）\n",
		stillActive.ID, stillActive.Status, stillActive.SnapshotPath)

	fmt.Println("== 4. 旧引用快照仍可读且摘要可核对 ==")
	snap, err := c.Snapshots.Read(expired.SnapshotPath)
	if err != nil {
		return err
	}
	fmt.Printf("  快照 %s 版本=%s 摘要核对=%v\n",
		expired.SnapshotPath, snap.Evidence.VersionID, c.Snapshots.VerifyDigest(snap))

	fmt.Println("== 5. 过期后同查询重新检索，命中新版本 ==")
	fresh, err := c.Retriever.RetrieveAt("住宿标准 报销", mustDate("2026-02-01"))
	if err != nil {
		return err
	}
	fmt.Printf("  新答案 %s 引用版本 %s\n", fresh.ID, fresh.Evidence.VersionID)

	fmt.Println("== 6. 拒绝把多个版本片段混进同一证据集 ==")
	v2 := c.Catalog.ByID("policy-reimburse-v2")
	v3 := c.Catalog.ByID("policy-reimburse-v3")
	mixed := []*knowledge.Fragment{v2.Fragments[0], v3.Fragments[0]}
	_, err = (&knowledge.MockEvidenceMerger{}).Merge(v2,
		mixed, mustDate("2026-02-01"))
	fmt.Printf("  合并结果: %v\n", err)

	fmt.Println("== 7. 审计记录（历史页数据源）==")
	for _, rec := range c.Audits.List(0, 0) {
		fmt.Printf("  %s  %-8s  %s %s\n", rec.At.Format("15:04:05"), rec.Type, rec.ID, rec.Reason)
	}
	fmt.Printf("数据目录: %s（snapshots/*.json 与 audit.log.jsonl）\n", dir)
	return nil
}

func mustDate(s string) time.Time {
	d, err := knowledge.ParseDate(s)
	if err != nil {
		panic(err)
	}
	return d
}
