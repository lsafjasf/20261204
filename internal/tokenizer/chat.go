package tokenizer

// Message is the tokenizer-facing view of one chat turn.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	Name    string `json:"name,omitempty"`
}

// Chat is the tokenizer-facing view of a request.
type Chat struct {
	System   string    `json:"system,omitempty"`
	Messages []Message `json:"messages"`
	Tools    []string  `json:"tools,omitempty"`
}

// MessageCount breaks down the budget for one message.
type MessageCount struct {
	Index         int    `json:"index"`
	Role          string `json:"role"`
	ContentTokens int    `json:"content_tokens"`
	Overhead      int    `json:"overhead"`
	Tokens        int    `json:"tokens"`
}

// ChatCount is an additive request-level token estimate. Chat framing overhead
// is provider-specific and exposed separately so budget reports can explain it.
type ChatCount struct {
	SystemTokens    int            `json:"system_tokens"`
	MessageTokens   int            `json:"message_tokens"`
	ToolTokens      int            `json:"tool_tokens"`
	RequestOverhead int            `json:"request_overhead"`
	Tokens          int            `json:"tokens"`
	Messages        []MessageCount `json:"messages"`
}

// CountChat applies the provider profile's framing overhead to a chat request.
func (t *Tokenizer) CountChat(chat Chat) ChatCount {
	var out ChatCount
	out.SystemTokens = t.Count(chat.System).Tokens
	out.RequestOverhead = t.profile.RequestOverhead

	for i, message := range chat.Messages {
		content := t.Count(message.Content).Tokens
		overhead := t.profile.MessageOverhead
		if message.Role != "" {
			overhead += t.profile.RoleTokens
		}
		if message.Name != "" {
			overhead += t.Count(message.Name).Tokens
		}
		out.Messages = append(out.Messages, MessageCount{
			Index:         i,
			Role:          message.Role,
			ContentTokens: content,
			Overhead:      overhead,
			Tokens:        content + overhead,
		})
		out.MessageTokens += content + overhead
	}

	for _, tool := range chat.Tools {
		out.ToolTokens += t.Count(tool).Tokens + 1
	}

	out.Tokens = out.SystemTokens + out.MessageTokens + out.ToolTokens + out.RequestOverhead
	return out
}
