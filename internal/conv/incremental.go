package conv

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// IncrementalUpdate recomputes only the summary delta for newly arrived
// messages and merges it into the previous summary version. The previous
// summary text is preserved verbatim; history is never reprocessed.
func IncrementalUpdate(prev SummaryVersion, newMessages []Message, now time.Time) (SummaryVersion, error) {
	if prev.Version <= 0 {
		return SummaryVersion{}, fmt.Errorf("conv: previous summary version is missing")
	}
	if len(newMessages) == 0 {
		return prev, nil
	}

	addedIDs := make([]string, 0, len(newMessages))
	deltaLines := make([]string, 0, len(newMessages)+1)
	for _, m := range newMessages {
		addedIDs = append(addedIDs, m.ID)
		deltaLines = append(deltaLines, extractDeltaLine(m))
	}

	delta := strings.Join(deltaLines, "\n")
	merged := strings.TrimRight(prev.Text, "\n") +
		fmt.Sprintf("\n\n【增量补充 v%d · 仅重算 %d 条新消息 · 历史摘要 v%d 未重新处理】\n%s",
			prev.Version+1, len(newMessages), prev.Version, delta)

	coveredThrough := newMessages[len(newMessages)-1].ID
	return SummaryVersion{
		Version:          prev.Version + 1,
		CreatedAt:        now,
		BaseVersion:      prev.Version,
		CandidateID:      "",
		Source:           "local-incremental-extractive",
		Text:             merged,
		Incremental:      true,
		RecomputedScope:  ScopeDelta,
		AddedMessageIDs:  addedIDs,
		CoveredThroughID: coveredThrough,
		ProcessedTokens:  ConversationTokens(newMessages),
	}, nil
}

// extractDeltaLine builds one deterministic extractive bullet for a new message.
func extractDeltaLine(m Message) string {
	subject := string(m.Role)
	if m.Role == RoleTool && m.Tool != "" {
		subject = "tool:" + m.Tool
	}
	return fmt.Sprintf("- [%s|%s] %s", m.ID, subject, FirstSentence(m.Content, 160))
}

// FirstSentence returns the first sentence-like prefix of s, bounded by
// maxRunes. Sentence terminators include Chinese and ASCII punctuation.
func FirstSentence(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	for _, sep := range []string{"。", "！", "？", "!", "?", "\n", ";", "；"} {
		if idx := strings.Index(s, sep); idx >= 0 {
			s = strings.TrimSpace(s[:idx+len(sep)])
			break
		}
	}
	if utf8.RuneCountInString(s) > maxRunes {
		runes := []rune(s)
		s = strings.TrimSpace(string(runes[:maxRunes])) + "…"
	}
	return s
}
