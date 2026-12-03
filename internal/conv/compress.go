package conv

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// ReasonBudgetThreshold marks a compression triggered by budget crossing.
	ReasonBudgetThreshold = "budget_threshold"
	// ScopeFull marks a full candidate-driven summary.
	ScopeFull = "full"
	// ScopeDelta marks an incremental summary recomputation over new messages.
	ScopeDelta = "delta"
)

// ErrBudgetNotTriggered is returned when the conversation is below the trigger
// threshold and Force is false.
var ErrBudgetNotTriggered = errors.New("conv: budget threshold not reached")

// CompressOptions tunes one compression run.
type CompressOptions struct {
	Seq              int
	RecordID         string
	Now              time.Time
	Limit            int
	TriggerRatio     float64
	RecentToolWindow int
	RecentTailWindow int
	Force            bool
}

// CompressInput is everything the compressor needs; mock data is passed in
// after being loaded by MockSource.
type CompressInput struct {
	Messages    []Message
	Goals       []Goal
	Constraints []HardConstraint
	Candidates  []SummaryCandidate
}

// Compress runs one budget-triggered compression and returns the auditable
// record (including before/after renders and the diff). Locked messages are
// mandatory and verified after rendering.
func Compress(in CompressInput, opts CompressOptions) (CompressionRecord, error) {
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	if opts.RecentToolWindow <= 0 {
		opts.RecentToolWindow = DefaultRecentToolWindow
	}
	if opts.RecentTailWindow <= 0 {
		opts.RecentTailWindow = DefaultRecentTailWindow
	}
	if opts.Limit <= 0 {
		opts.Limit = DefaultBudgetLimit
	}

	usedTokens := ConversationTokens(in.Messages)
	budget := NewBudget(opts.Limit, opts.TriggerRatio, usedTokens)
	if !budget.ShouldCompress() && !opts.Force {
		return CompressionRecord{}, fmt.Errorf("%w: used=%d threshold=%d",
			ErrBudgetNotTriggered, usedTokens, budget.Threshold)
	}

	candidate, err := SelectCandidate(in.Candidates)
	if err != nil {
		return CompressionRecord{}, err
	}

	locked := make([]Message, 0)
	lockedIDs := map[string]bool{}
	for _, m := range in.Messages {
		if m.Locked {
			locked = append(locked, m)
			lockedIDs[m.ID] = true
		}
	}

	active := ActiveGoals(in.Goals)
	keptConstraints := RetainedConstraints(in.Constraints)

	toolResults := recentToolResults(in.Messages, opts.RecentToolWindow, lockedIDs)

	tailPool := recentTailPool(in.Messages, opts.RecentTailWindow, lockedIDs)

	beforeRendered := RenderBefore(in.Messages, opts.Now)
	beforeTokens := EstimateTokens(beforeRendered)

	afterInput := AfterRenderInput{
		Now:           opts.Now,
		Seq:           opts.Seq,
		Reason:        ReasonBudgetThreshold,
		Budget:        budget,
		ActiveGoals:   active,
		KeptConstrain: keptConstraints,
		AllConstrain:  in.Constraints,
		Locked:        locked,
		ToolResults:   toolResults,
		Candidate:     candidate,
		TailMessages:  tailPool,
	}
	afterRendered := RenderAfter(afterInput)

	// Budget-aware tail trimming: drop oldest tail messages until the rendered
	// context fits the budget limit. Locked/mandatory sections are never
	// trimmed here.
	for EstimateTokens(afterRendered) > budget.Limit && len(afterInput.TailMessages) > 0 {
		afterInput.TailMessages = afterInput.TailMessages[1:]
		afterRendered = RenderAfter(afterInput)
	}

	afterTokens := EstimateTokens(afterRendered)

	keptSet := map[string]bool{}
	for _, m := range locked {
		keptSet[m.ID] = true
	}
	for _, m := range toolResults {
		keptSet[m.ID] = true
	}
	for _, m := range afterInput.TailMessages {
		keptSet[m.ID] = true
	}

	keptIDs := make([]string, 0, len(keptSet))
	removedIDs := make([]string, 0)
	for _, m := range in.Messages {
		if keptSet[m.ID] {
			keptIDs = append(keptIDs, m.ID)
		} else {
			removedIDs = append(removedIDs, m.ID)
		}
	}

	lockedKeptIDs := make([]string, 0, len(locked))
	for _, m := range locked {
		lockedKeptIDs = append(lockedKeptIDs, m.ID)
		if !keptSet[m.ID] || !strings.Contains(afterRendered, m.Content) {
			return CompressionRecord{}, fmt.Errorf("compression guard failed: locked message %s was not preserved", m.ID)
		}
	}

	coveredThrough := ""
	if len(in.Messages) > 0 {
		coveredThrough = in.Messages[len(in.Messages)-1].ID
	}
	summary := SummaryVersion{
		Version:          1,
		CreatedAt:        opts.Now,
		BaseVersion:      0,
		CandidateID:      candidate.ID,
		Source:           candidate.Source,
		Text:             candidate.Text,
		Incremental:      false,
		RecomputedScope:  ScopeFull,
		AddedMessageIDs:  nil,
		CoveredThroughID: coveredThrough,
		ProcessedTokens:  usedTokens,
	}

	diff := BuildDiff(beforeRendered, afterRendered, beforeTokens, afterTokens)

	record := CompressionRecord{
		ID:                   opts.RecordID,
		Seq:                  opts.Seq,
		TriggeredAt:          opts.Now,
		Reason:               ReasonBudgetThreshold,
		Budget:               budget,
		BeforeRendered:       beforeRendered,
		AfterRendered:        afterRendered,
		BeforeTokens:         beforeTokens,
		AfterTokens:          afterTokens,
		KeptMessageIDs:       keptIDs,
		RemovedMessageIDs:    removedIDs,
		LockedKeptIDs:        lockedKeptIDs,
		GoalsEvaluated:       append([]Goal(nil), in.Goals...),
		GoalsKept:            active,
		ConstraintsEvaluated: append([]HardConstraint(nil), in.Constraints...),
		ConstraintsKept:      keptConstraints,
		ToolResultsKept:      toolResults,
		Summary:              summary,
		Diff:                 diff,
	}
	if record.ID == "" {
		record.ID = fmt.Sprintf("CMP-%03d", opts.Seq)
	}
	return record, nil
}

// recentToolResults returns the newest window tool messages, excluding locked
// messages which are rendered in the locked section.
func recentToolResults(messages []Message, window int, locked map[string]bool) []Message {
	tools := make([]Message, 0)
	for _, m := range messages {
		if m.Role == RoleTool && !locked[m.ID] {
			tools = append(tools, m)
		}
	}
	if len(tools) > window {
		tools = tools[len(tools)-window:]
	}
	return tools
}

// recentTailPool returns the newest window user/assistant messages that are not
// locked (locked ones have their own mandatory section).
func recentTailPool(messages []Message, window int, locked map[string]bool) []Message {
	tail := make([]Message, 0)
	for _, m := range messages {
		if (m.Role == RoleUser || m.Role == RoleAssistant) && !locked[m.ID] {
			tail = append(tail, m)
		}
	}
	if len(tail) > window {
		tail = tail[len(tail)-window:]
	}
	return tail
}
