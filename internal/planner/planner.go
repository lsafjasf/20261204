package planner

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strings"

	"contextbudget/internal/compress"
	"contextbudget/internal/mockresp"
	"contextbudget/internal/model"
	"contextbudget/internal/token"
)

const (
	layerLocked  = "locked"
	layerGoal    = "goal"
	layerHistory = "history"

	labelLocked  = "锁定内容"
	labelGoal    = "当前目标"
	labelHistory = "历史摘要"

	statusReady   = "ready"
	statusStopped = "stopped"

	stopHardFloor   = "HARD_CONSTRAINT_FLOOR_EXCEEDED"
	stopBudgetAfter = "BUDGET_EXHAUSTED_AFTER_COMPRESSION"
	stageHardGate   = "hard_gate"

	lockedNoteRuneLimit = 260
	goalNoteRuneLimit   = 220
	historyRatio        = 0.55
	recentVerbatimTurns = 2
)

// sha256Hex returns the lowercase hex SHA-256 fingerprint of text.
func sha256Hex(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func round2(value float64) float64 { return math.Round(value*100) / 100 }

type ledgerBuilder struct {
	locked []Item
	goal   []Item
	hist   []Item
	steps  []Step
	calls  []MockCall
	seq    int
	// runningTotal is the re-estimated total after the latest step.
	runningTotal int
}

func (b *ledgerBuilder) addStep(round int, layer, action, target, detail string, before, after int, mockID string) {
	b.seq++
	saved := before - after
	b.runningTotal -= saved
	step := Step{
		Seq:                 b.seq,
		Round:               round,
		Layer:               layer,
		Action:              action,
		TargetID:            target,
		Detail:              detail,
		BeforeTokens:        before,
		AfterTokens:         after,
		SavedTokens:         saved,
		EstimatedTotalAfter: b.runningTotal,
	}
	if mockID != "" {
		step.MockResponseID = mockID
	}
	b.steps = append(b.steps, step)
}

func newItem(id, layer, kind, role, text, afterText, action string, hard, changed bool, mockID string) Item {
	before := token.Estimate(text)
	after := token.Estimate(afterText)
	item := Item{
		ID:             id,
		Layer:          layer,
		Kind:           kind,
		Role:           role,
		Hard:           hard,
		BeforeTokens:   before,
		AfterTokens:    after,
		BeforeSHA256:   sha256Hex(text),
		AfterSHA256:    sha256Hex(afterText),
		BeforePreview:  compress.Preview(text),
		AfterPreview:   compress.Preview(afterText),
		Action:         action,
		Changed:        changed,
		MockResponseID: mockID,
	}
	return item
}

// Build runs the complete budget gate for req and returns the report outcome.
// The returned ExitCode is 0 for a ready request and 2 for an expected stop
// (hard floor exceeded or post-compression budget exhaustion).
func Build(req *model.Request, mockFile *mockresp.File, artifacts Artifacts) *Outcome {
	allowance := req.Model.InputAllowance()

	goalTexts := []string{req.Goal.Statement}
	for _, note := range req.Goal.Notes {
		goalTexts = append(goalTexts, note.Text)
	}
	vocab := compress.Vocabulary(goalTexts)

	b := &ledgerBuilder{runningTotal: 0}

	baseline := Ledger{
		OverheadTokens: req.Model.RequestOverheadTok,
	}
	for _, item := range req.Locked {
		baseline.LockedTokens += token.Estimate(item.Text)
	}
	baseline.GoalTokens += token.Estimate(req.Goal.Statement)
	for _, note := range req.Goal.Notes {
		baseline.GoalTokens += token.Estimate(note.Text)
	}
	for _, turn := range req.History {
		baseline.HistoryTokens += token.Estimate(turn.Text)
	}
	baseline.TotalTokens = baseline.LockedTokens + baseline.GoalTokens + baseline.HistoryTokens + baseline.OverheadTokens
	b.runningTotal = baseline.TotalTokens

	// Layer 1: locked content. Hard constraints are served by the local mock
	// and retained verbatim; compressible format notes are extracted.
	lockedAfter := 0
	hardFloor := req.Model.RequestOverheadTok
	for _, locked := range req.Locked {
		before := token.Estimate(locked.Text)
		if locked.Hard {
			receipt := mockFile.RetainConstraint(locked.MockResponseID, locked.ID)
			b.calls = append(b.calls, MockCall{
				Scope:          "locked_constraint",
				TargetID:       locked.ID,
				MockResponseID: receipt.ID,
				Decision:       receipt.Decision,
				Source:         receipt.Source,
			})
			item := newItem(locked.ID, layerLocked, locked.Kind, "", locked.Text, locked.Text,
				"mock_retain_verbatim", true, false, locked.MockResponseID)
			b.locked = append(b.locked, item)
			hardFloor += before
			lockedAfter += item.AfterTokens
			b.addStep(0, layerLocked, "locked_constraint_mock_retain", locked.ID,
				fmt.Sprintf("不可删除约束查询本地 mock %s，决策 retain_verbatim，原文逐字保留", locked.MockResponseID),
				before, before, locked.MockResponseID)
			continue
		}
		afterText := compress.Extract(locked.Text, lockedNoteRuneLimit, vocab)
		item := newItem(locked.ID, layerLocked, locked.Kind, "", locked.Text, afterText,
			"locked_note_extracted", false, afterText != locked.Text, "")
		b.locked = append(b.locked, item)
		lockedAfter += item.AfterTokens
		b.addStep(0, layerLocked, "locked_note_extracted", locked.ID,
			fmt.Sprintf("锁定说明文本按目标相关性抽取，上限 %d runes（Go 标准库逻辑）", lockedNoteRuneLimit),
			item.BeforeTokens, item.AfterTokens, "")
	}

	// Hard gate: the non-deletable floor (hard constraints + overhead) must
	// fit the input allowance before any goal/history compression happens.
	if hardFloor > allowance {
		return b.buildHardStop(req, artifacts, baseline, lockedAfter, hardFloor, allowance)
	}

	// Layer 2: current goal.
	goalAfter := 0
	statementAfter := compress.TightenGoalStatement(req.Goal.Statement)
	stmtItem := newItem("goal.statement", layerGoal, "goal_statement", "",
		req.Goal.Statement, statementAfter, "goal_statement_tightened", false,
		statementAfter != req.Goal.Statement, "")
	b.goal = append(b.goal, stmtItem)
	goalAfter += stmtItem.AfterTokens
	b.addStep(0, layerGoal, "goal_statement_tightened", "goal.statement",
		"当前目标执行归一化与冗余填充词收紧；移除: 请你尽可能、麻烦你、需要你、尽量、需要注意的是、在这个过程中、以便于我们、进行、谢谢",
		stmtItem.BeforeTokens, stmtItem.AfterTokens, "")

	for _, note := range req.Goal.Notes {
		afterText := compress.Extract(note.Text, goalNoteRuneLimit, vocab)
		item := newItem(note.ID, layerGoal, "goal_note", "", note.Text, afterText,
			"goal_note_extracted", false, afterText != note.Text, "")
		b.goal = append(b.goal, item)
		goalAfter += item.AfterTokens
		b.addStep(0, layerGoal, "goal_note_extracted", note.ID,
			fmt.Sprintf("目标补充说明按相关性抽取，上限 %d runes", goalNoteRuneLimit),
			item.BeforeTokens, item.AfterTokens, "")
	}

	// Layer 3: history summary, one relevance-extraction round. The most
	// recent turns are kept verbatim.
	historyAfter := 0
	rounds := 0
	n := len(req.History)
	for pos, turn := range req.History {
		id := fmt.Sprintf("history-turn-%d", turn.Index)
		if pos < n-recentVerbatimTurns {
			budget := compress.BudgetForRatio(compress.Runes(turn.Text), historyRatio)
			afterText := compress.Extract(turn.Text, budget, vocab)
			item := newItem(id, layerHistory, "history_turn", turn.Role, turn.Text, afterText,
				"history_round_summary", false, afterText != turn.Text, "")
			b.hist = append(b.hist, item)
			historyAfter += item.AfterTokens
			b.addStep(1, layerHistory, "history_round_summary", id,
				fmt.Sprintf("第 1 轮历史摘要：目标相关抽取，比例 %.2f，预算 %d runes", historyRatio, budget),
				item.BeforeTokens, item.AfterTokens, "")
			rounds = 1
		} else {
			item := newItem(id, layerHistory, "history_turn", turn.Role, turn.Text, turn.Text,
				"kept_recent_verbatim", false, false, "")
			b.hist = append(b.hist, item)
			historyAfter += item.AfterTokens
		}
	}

	final := Ledger{
		LockedTokens:   lockedAfter,
		GoalTokens:     goalAfter,
		HistoryTokens:  historyAfter,
		OverheadTokens: baseline.OverheadTokens,
	}
	final.TotalTokens = final.LockedTokens + final.GoalTokens + final.HistoryTokens + final.OverheadTokens

	layers := []LayerSnapshot{
		layerSnapshot(layerLocked, labelLocked, baseline.LockedTokens, b.locked),
		layerSnapshot(layerGoal, labelGoal, baseline.GoalTokens, b.goal),
		layerSnapshot(layerHistory, labelHistory, baseline.HistoryTokens, b.hist),
	}
	snapshot := &Snapshot{
		RequestID: req.RequestID,
		Baseline:  baseline,
		Final:     final,
		Layers:    layers,
		Steps:     b.steps,
		MockCalls: b.calls,
		Rounds:    rounds,
	}

	budget := Budget{
		ContextWindow:         req.Model.ContextWindow,
		ReserveOutputTokens:   req.Model.ReserveOutputTokens,
		SafetyMarginTokens:    req.Model.SafetyMarginTokens,
		RequestOverheadTokens: req.Model.RequestOverheadTok,
		InputAllowanceTokens:  allowance,
		BeforeTotalTokens:     baseline.TotalTokens,
		AfterTotalTokens:      final.TotalTokens,
		SavedTokens:           baseline.TotalTokens - final.TotalTokens,
		RemainingTokens:       allowance - final.TotalTokens,
		Fits:                  final.TotalTokens <= allowance,
		CompressionApplied:    true,
	}

	if !budget.Fits {
		ol := b.buildCompressionExhausted(req, snapshot, budget, allowance)
		report := &Report{
			RequestID:       req.RequestID,
			Title:           req.Title,
			Status:          statusStopped,
			StopCode:        stopBudgetAfter,
			Message:         ol.Message,
			Model:           toReportModel(req.Model),
			Budget:          budget,
			Compression:     snapshot,
			OverlimitSource: ol,
			Artifacts:       artifacts,
		}
		return &Outcome{Report: report, ExitCode: 2}
	}

	completion := mockFile.Complete(req.RequestID)
	dispatch := &Dispatch{
		Dispatched:        true,
		Via:               completion.Via,
		MockResponseID:    completion.ID,
		CompletionTokens:  completion.CompletionTokens,
		CompletionPreview: completion.CompletionPreview,
	}
	message := fmt.Sprintf("三级分级压缩完成，重估后 %d tokens ≤ 输入预算 %d。", final.TotalTokens, allowance)
	report := &Report{
		RequestID:       req.RequestID,
		Title:           req.Title,
		Status:          statusReady,
		Message:         message,
		Model:           toReportModel(req.Model),
		Budget:          budget,
		Compression:     snapshot,
		OverlimitSource: nil,
		Dispatch:        dispatch,
		Artifacts:       artifacts,
	}
	return &Outcome{Report: report, ExitCode: 0}
}

func layerSnapshot(layer, label string, before int, items []Item) LayerSnapshot {
	after := 0
	for _, item := range items {
		after += item.AfterTokens
	}
	return LayerSnapshot{
		Layer:        layer,
		Label:        label,
		BeforeTokens: before,
		AfterTokens:  after,
		SavedTokens:  before - after,
		Items:        items,
	}
}

func toReportModel(m model.ModelConfig) ModelConfig {
	return ModelConfig{
		ID:                  m.ID,
		ContextWindow:       m.ContextWindow,
		ReserveOutputTokens: m.ReserveOutputTokens,
		SafetyMarginTokens:  m.SafetyMarginTokens,
		RequestOverheadTok:  m.RequestOverheadTok,
	}
}

// buildHardStop assembles the hard-floor stop outcome: goal and history items
// are carried verbatim as deferred, the snapshot stops at the hard gate and
// the over-limit source table is sorted by token count descending.
func (b *ledgerBuilder) buildHardStop(req *model.Request, artifacts Artifacts, baseline Ledger, lockedAfter, hardFloor, allowance int) *Outcome {
	// Goal and history layers are not compressed after a hard-gate stop.
	for _, note := range req.Goal.Notes {
		b.goal = append(b.goal, newItem(note.ID, layerGoal, "goal_note", "", note.Text, note.Text,
			"deferred_by_hard_gate", false, false, ""))
	}
	b.goal = append([]Item{newItem("goal.statement", layerGoal, "goal_statement", "",
		req.Goal.Statement, req.Goal.Statement, "deferred_by_hard_gate", false, false, "")}, b.goal...)

	for _, turn := range req.History {
		b.hist = append(b.hist, newItem(fmt.Sprintf("history-turn-%d", turn.Index), layerHistory,
			"history_turn", turn.Role, turn.Text, turn.Text, "deferred_by_hard_gate", false, false, ""))
	}

	goalAfter := baseline.GoalTokens
	historyAfter := baseline.HistoryTokens
	final := Ledger{
		LockedTokens:   lockedAfter,
		GoalTokens:     goalAfter,
		HistoryTokens:  historyAfter,
		OverheadTokens: baseline.OverheadTokens,
	}
	final.TotalTokens = final.LockedTokens + final.GoalTokens + final.HistoryTokens + final.OverheadTokens

	hardItems := make([]*model.LockedItem, 0)
	for i := range req.Locked {
		if req.Locked[i].Hard {
			hardItems = append(hardItems, &req.Locked[i])
		}
	}
	sort.SliceStable(hardItems, func(i, j int) bool {
		return token.Estimate(hardItems[i].Text) > token.Estimate(hardItems[j].Text)
	})

	sources := make([]Source, 0, len(hardItems))
	for _, locked := range hardItems {
		tokens := token.Estimate(locked.Text)
		sources = append(sources, Source{
			Layer:      layerLocked,
			LayerLabel: labelLocked,
			ItemID:     locked.ID,
			Kind:       locked.Kind,
			Tokens:     tokens,
			SharePct:   round2(float64(tokens) / float64(hardFloor) * 100),
			Hard:       true,
			SHA256:     sha256Hex(locked.Text),
			Preview:    compress.Preview(locked.Text),
		})
	}
	largest := sources[0]
	deficit := hardFloor - allowance
	message := fmt.Sprintf(
		"硬约束无法满足：%d 条不可删除锁定约束构成的不可压缩地板为 %d tokens（含请求开销 %d），超过输入预算 %d（上下文窗口 %d − 输出预留 %d − 安全余量 %d），缺口 %d tokens。已在锁定层停止请求：硬约束逐字保留并使用本地 mock 响应登记，未静默截断任何内容，未继续生成。",
		len(hardItems), hardFloor, baseline.OverheadTokens, allowance,
		req.Model.ContextWindow, req.Model.ReserveOutputTokens, req.Model.SafetyMarginTokens, deficit)
	ol := &OverlimitSource{
		Code:                 stopHardFloor,
		Message:              message,
		Stage:                stageHardGate,
		ContextWindow:        req.Model.ContextWindow,
		ReserveOutputTokens:  req.Model.ReserveOutputTokens,
		SafetyMarginTokens:   req.Model.SafetyMarginTokens,
		InputAllowanceTokens: allowance,
		RequiredInputTokens:  hardFloor,
		DeficitTokens:        deficit,
		Sources:              sources,
		LargestSource:        largest,
	}

	layers := []LayerSnapshot{
		layerSnapshot(layerLocked, labelLocked, baseline.LockedTokens, b.locked),
		layerSnapshot(layerGoal, labelGoal, baseline.GoalTokens, b.goal),
		layerSnapshot(layerHistory, labelHistory, baseline.HistoryTokens, b.hist),
	}
	snapshot := &Snapshot{
		RequestID: req.RequestID,
		Baseline:  baseline,
		Final:     final,
		Layers:    layers,
		Steps:     b.steps,
		MockCalls: b.calls,
		Rounds:    0,
		StopStage: stageHardGate,
	}
	budget := Budget{
		ContextWindow:         req.Model.ContextWindow,
		ReserveOutputTokens:   req.Model.ReserveOutputTokens,
		SafetyMarginTokens:    req.Model.SafetyMarginTokens,
		RequestOverheadTokens: req.Model.RequestOverheadTok,
		InputAllowanceTokens:  allowance,
		BeforeTotalTokens:     baseline.TotalTokens,
		AfterTotalTokens:      final.TotalTokens,
		SavedTokens:           baseline.TotalTokens - final.TotalTokens,
		RemainingTokens:       allowance - final.TotalTokens,
		Fits:                  false,
		CompressionApplied:    true,
	}
	report := &Report{
		RequestID:       req.RequestID,
		Title:           req.Title,
		Status:          statusStopped,
		StopCode:        stopHardFloor,
		Message:         message,
		Model:           toReportModel(req.Model),
		Budget:          budget,
		Compression:     snapshot,
		OverlimitSource: ol,
		Artifacts:       artifacts,
	}
	return &Outcome{Report: report, ExitCode: 2}
}

// buildCompressionExhausted handles the (not exercised by the demo fixtures)
// case where every compressible layer is exhausted but the total still exceeds
// the allowance.
func (b *ledgerBuilder) buildCompressionExhausted(req *model.Request, snapshot *Snapshot, budget Budget, allowance int) *OverlimitSource {
	type candidate struct {
		source Source
		tokens int
	}
	candidates := make([]candidate, 0)
	for _, layer := range snapshot.Layers {
		for _, item := range layer.Items {
			candidates = append(candidates, candidate{
				tokens: item.AfterTokens,
				source: Source{
					Layer:      layer.Layer,
					LayerLabel: layer.Label,
					ItemID:     item.ID,
					Kind:       item.Kind,
					Tokens:     item.AfterTokens,
					Hard:       item.Hard,
					SHA256:     item.AfterSHA256,
					Preview:    item.AfterPreview,
				},
			})
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].tokens > candidates[j].tokens })
	sources := make([]Source, 0, len(candidates))
	for _, c := range candidates {
		c.source.SharePct = round2(float64(c.tokens) / float64(budget.AfterTotalTokens) * 100)
		sources = append(sources, c.source)
	}
	deficit := budget.AfterTotalTokens - allowance
	message := strings.Builder{}
	fmt.Fprintf(&message, "三级压缩全部耗尽后仍超限：重估 %d tokens 超过输入预算 %d，缺口 %d tokens。已停止请求，未静默截断。",
		budget.AfterTotalTokens, allowance, deficit)
	ol := &OverlimitSource{
		Code:                 stopBudgetAfter,
		Message:              message.String(),
		Stage:                "post_compression",
		ContextWindow:        req.Model.ContextWindow,
		ReserveOutputTokens:  req.Model.ReserveOutputTokens,
		SafetyMarginTokens:   req.Model.SafetyMarginTokens,
		InputAllowanceTokens: allowance,
		RequiredInputTokens:  budget.AfterTotalTokens,
		DeficitTokens:        deficit,
		Sources:              sources,
	}
	if len(sources) > 0 {
		ol.LargestSource = sources[0]
	}
	return ol
}
