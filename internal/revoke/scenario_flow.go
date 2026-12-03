package revoke

import (
	"context"
	"errors"
	"fmt"
)

type scenarioLogger func(format string, args ...any)
type scenarioCheck func(cond bool, msg string) error

// runRestoreAndCleanup 执行场景第 6-9 步：mock 理由重新授权、按引用恢复访问、
// 结束运行任务触发延迟清理、清理后复检并校验证据链与 JSON 同步。
func runRestoreAndCleanup(
	ctx context.Context,
	svc *Service,
	result *ScenarioResult,
	logf scenarioLogger,
	check scenarioCheck,
	reauthFn func(ctx context.Context, refID string) (*ReauthorizationRecord, error),
	finishFn func(ctx context.Context, taskID string) (*TaskFinishResult, error),
) (*ScenarioResult, error) {
	logf("== 6. 引用页可读取：引用视图含全部 %d 条引用与状态（页面路由 GET /references/%s） ==",
		len(result.Found), DemoAttachmentID)
	views := svc.ReferenceViews(DemoAttachmentID)
	if err := check(len(views) == 5, "引用页应渲染 5 条引用视图"); err != nil {
		return result, err
	}
	revokedVisible := 0
	for _, v := range views {
		if v.State == RefRevoked {
			revokedVisible++
		}
	}
	if err := check(revokedVisible == 5, "撤销后引用页仍应完整展示 5 条 revoked 引用"); err != nil {
		return result, err
	}
	logf("   引用页/API 仅读取元数据与证据，撤销与清理后始终 200 可读；5 条引用状态均可见")

	logf("== 7. 恢复引用需重新授权：对回答引用 %s 由本地 mock 生成理由 ==", DemoRefAnswer1)
	reauth, err := reauthFn(ctx, DemoRefAnswer1)
	if err != nil {
		return result, fmt.Errorf("重新授权失败: %w", err)
	}
	result.Reauth = reauth
	if err := check(reauth.MockIssuer == MockIssuer && len(reauth.Reason) > 40,
		"恢复理由必须由本地 mock 授权中心生成"); err != nil {
		return result, err
	}
	logf("   恢复授权记录 %s，mock 授权号 %s，模板=%s，有效期=%s",
		reauth.ID, reauth.MockAuthzID, reauth.ReasonTemplate, reauth.ValidFor)
	logf("   mock 生成理由：%s", truncate(reauth.Reason, 120))

	restored, err := svc.ReadAttachment(DemoAttachmentID, ReadOptions{
		ViaRefID: DemoRefAnswer1, Caller: DemoReauthOperator,
	})
	if err != nil {
		return result, fmt.Errorf("重新授权的引用应可恢复读取: %w", err)
	}
	result.RestoredReadOK = true
	result.RestoredBytes = len(restored.Content)
	logf("   持恢复引用读取成功：%d 字节，授权经由 %s", len(restored.Content), restored.AuthorizedVia)

	_, err = svc.ReadAttachment(DemoAttachmentID, ReadOptions{
		ViaRefID: DemoRefAnswer2, Caller: DemoReauthOperator,
	})
	var denied *AccessDeniedError
	result.OtherRefDenied = errors.As(err, &denied) && errors.Is(err, ErrAccessRevoked)
	if err := check(result.OtherRefDenied, "未恢复的其他引用仍必须被拒绝"); err != nil {
		return result, err
	}
	logf("   粒度校验：另一回答引用 %s 未重新授权，读取仍被拒绝（%s）", DemoRefAnswer2, denied.AuditID)

	logf("== 8. 运行任务 %s 结束，推进延迟清理 ==", DemoTaskRunning)
	finish, err := finishFn(ctx, DemoTaskRunning)
	if err != nil {
		return result, fmt.Errorf("结束任务失败: %w", err)
	}
	result.Finish = finish
	if err := check(len(finish.Cleaned) == 1 && finish.Cleaned[0] == DemoAttachmentID,
		fmt.Sprintf("任务结束应清理附件 %s，实际 %v", DemoAttachmentID, finish.Cleaned)); err != nil {
		return result, err
	}
	if err := check(!svc.blobs.Exists(DemoAttachmentID), "延迟清理后 mock 块文件必须已删除"); err != nil {
		return result, err
	}
	doc := svc.AuditSnapshot()
	result.MarkerCount = len(doc.AuditMarkers)
	result.CleanupCount = len(doc.PendingCleanups)
	var finalPC *PendingCleanup
	for i := range doc.PendingCleanups {
		if doc.PendingCleanups[i].AttachmentID == DemoAttachmentID {
			pc := doc.PendingCleanups[i]
			finalPC = &pc
		}
	}
	if err := check(finalPC != nil && finalPC.Status == "cleaned" && finalPC.BlobDeleted,
		"audit.json 中延迟清理条目必须同步为 cleaned"); err != nil {
		return result, err
	}
	logf("   延迟清理完成：条目 %s -> cleaned，块文件已删除；audit.json 同步标记 %d 个、清理条目 %d 条",
		finalPC.ID, result.MarkerCount, result.CleanupCount)

	logf("== 9. 清理后复检与证据链校验 ==")
	_, err = svc.ReadAttachment(DemoAttachmentID, ReadOptions{
		ViaRefID: DemoRefAnswer1, Caller: DemoReauthOperator,
	})
	result.PostCleanupDenied = errors.As(err, &denied) && errors.Is(err, ErrAttachmentCleaned)
	if err := check(result.PostCleanupDenied, "清理后即使引用已恢复也应返回已清理拒绝"); err != nil {
		return result, err
	}
	if err := svc.VerifyEvidence(); err != nil {
		return result, fmt.Errorf("证据链校验失败: %w", err)
	}
	result.ChainOK = true
	result.EventCount = len(svc.EvidenceEvents())
	logf("   清理后读取被拒绝：%s", denied.Reason)
	logf("   哈希证据链完整：%d 个事件，VerifyChain 通过；锚点头哈希已写入 audit.json", result.EventCount)
	logf("   闭环完成：三层引用全部撤销、新访问阻止、审计标识保留、运行任务延迟清理、恢复授权留因、JSON 同步")
	return result, nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "……"
}
