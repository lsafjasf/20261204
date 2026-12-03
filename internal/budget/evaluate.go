package budget

import (
	"fmt"

	"example.com/modelbudget/internal/model"
	"example.com/modelbudget/internal/tokenizer"
)

type inputPiece struct {
	path          string
	text          string
	contentTokens int
	extraTokens   int
	fixed         bool
}

// Evaluate resolves the requested model, counts the input with that model's
// tokenizer, and reserves output plus the configured safety margin.
func (e *Engine) Evaluate(req model.ChatRequest) (Report, error) {
	if err := req.Validate(); err != nil {
		return Report{}, err
	}
	info, tok, err := e.registry.Resolve(req.Model)
	if err != nil {
		return Report{}, err
	}
	if req.MaxOutputTokens > info.MaxOutputTokens {
		return Report{}, &OutputLimitError{
			Model: info.ID, Requested: req.MaxOutputTokens, Max: info.MaxOutputTokens,
		}
	}

	report := Report{
		RequestID:     newRequestID(),
		Model:         info,
		Tokenizer:     TokenizerInfo{ID: tok.ID(), Version: tok.Version(), Source: tok.Profile().Source},
		ContextWindow: info.ContextWindow,
		SafetyMargin:  e.policy.SafetyMargin,
		Cache:         CacheStats{Enabled: e.counter != nil},
	}
	report.Output = OutputBudget{Requested: req.MaxOutputTokens, Reserved: req.MaxOutputTokens}
	if report.Output.Reserved == 0 {
		report.Output.Reserved = info.DefaultOutputTokens
		report.Output.Defaulted = true
	}

	pieces, input, err := e.measureInput(req, info.ID, tok, &report.Cache)
	if err != nil {
		return Report{}, err
	}
	report.Input = input
	report.Output.Requested = req.MaxOutputTokens
	report.InputAllowance = info.ContextWindow - report.Output.Reserved - e.policy.SafetyMargin
	report.UsedTokens = input.Total + report.Output.Reserved + e.policy.SafetyMargin
	report.Remaining = info.ContextWindow - report.UsedTokens
	report.Fits = report.UsedTokens <= info.ContextWindow
	if !report.Fits {
		report.OverLimit = report.UsedTokens - info.ContextWindow
	}
	if report.InputAllowance <= 0 {
		report.Warnings = append(report.Warnings,
			"output reservation and safety margin consume the entire context window")
	}

	if !report.Fits {
		report.Fragments = extractFragments(pieces, report.InputAllowance, tok)
	}
	report.Sources = e.sources(info, tok, report)
	return report, nil
}

func (e *Engine) measureInput(req model.ChatRequest, modelID string, tok *tokenizer.Tokenizer, stats *CacheStats) (
	[]inputPiece, InputBudget, error,
) {
	profile := tok.Profile()
	pieces := make([]inputPiece, 0, len(req.Messages)+len(req.Tools)+2)
	pieces = append(pieces, inputPiece{fixed: true, extraTokens: profile.RequestOverhead})
	var input InputBudget
	input.RequestOverhead = profile.RequestOverhead

	if req.System != "" {
		count, err := e.measure(modelID, tok, stats, "system", req.System)
		if err != nil {
			return nil, InputBudget{}, err
		}
		input.System = count.Tokens
		pieces = append(pieces, inputPiece{path: "system", text: req.System, contentTokens: count.Tokens})
	}

	for i, tool := range req.Tools {
		count, err := e.measure(modelID, tok, stats, "tool", string(tool))
		if err != nil {
			return nil, InputBudget{}, err
		}
		input.Tools += count.Tokens + 1
		pieces = append(pieces, inputPiece{
			path: fmt.Sprintf("tools[%d]", i), text: string(tool),
			contentTokens: count.Tokens, extraTokens: 1,
		})
	}

	details := make([]tokenizer.MessageCount, 0, len(req.Messages))
	for i, message := range req.Messages {
		content, err := e.measure(modelID, tok, stats, "message_content", message.Content)
		if err != nil {
			return nil, InputBudget{}, err
		}
		overhead := profile.MessageOverhead
		if message.Role != "" {
			overhead += profile.RoleTokens
		}
		if message.Name != "" {
			name, err := e.measure(modelID, tok, stats, "message_name", message.Name)
			if err != nil {
				return nil, InputBudget{}, err
			}
			overhead += name.Tokens
		}
		detail := tokenizer.MessageCount{
			Index: i, Role: message.Role, ContentTokens: content.Tokens,
			Overhead: overhead, Tokens: content.Tokens + overhead,
		}
		details = append(details, detail)
		input.Messages += detail.Tokens
		pieces = append(pieces, inputPiece{
			path: fmt.Sprintf("messages[%d] (framing)", i), fixed: true, extraTokens: overhead,
		})
		pieces = append(pieces, inputPiece{
			path: fmt.Sprintf("messages[%d].content", i), text: message.Content,
			contentTokens: content.Tokens,
		})
	}

	input.Total = input.System + input.Messages + input.Tools + input.RequestOverhead
	input.Details = details
	return pieces, input, nil
}

func (e *Engine) measure(modelID string, tok *tokenizer.Tokenizer, stats *CacheStats, kind, text string) (tokenizer.Count, error) {
	if e.counter == nil {
		return tok.Count(text), nil
	}
	count, hit, err := e.counter.Count(modelID, tok, kind, text)
	if err != nil {
		return tokenizer.Count{}, err
	}
	if hit {
		stats.Hits++
	} else {
		stats.Misses++
	}
	return count, nil
}

func (e *Engine) sources(info model.Info, tok *tokenizer.Tokenizer, report Report) []Source {
	cacheDetail := "disabled"
	if report.Cache.Enabled {
		cacheDetail = fmt.Sprintf("hits=%d misses=%d", report.Cache.Hits, report.Cache.Misses)
	}
	return []Source{
		{
			Field: "context_window", Kind: "model_catalog",
			Ref: "catalog:" + info.ID, Detail: info.WindowSource,
		},
		{
			Field: "tokenizer", Kind: "tokenizer",
			Ref: "tokenizer:" + tok.ID() + "@" + tok.Version(), Detail: tok.Profile().Source,
		},
		{
			Field: "output_reservation", Kind: "model_limit",
			Ref: "catalog:" + info.ID + "#max_output_tokens",
			Detail: fmt.Sprintf("requested=%d reserved=%d max=%d",
				report.Output.Requested, report.Output.Reserved, info.MaxOutputTokens),
		},
		{
			Field: "budget_policy", Kind: "budget_policy",
			Ref: "policy:default", Detail: fmt.Sprintf("safety_margin=%d", report.SafetyMargin),
		},
		{
			Field: "token_cache", Kind: "json_cache",
			Ref: "file:tokenizer-cache.json", Detail: cacheDetail,
		},
	}
}
