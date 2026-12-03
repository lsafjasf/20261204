package parser

import (
	"context"
	"strings"
	"unicode/utf8"

	"docparse/internal/model"
)

type TextParser struct {
	ref    model.ParserRef
	compat bool
}

func NewTextParser(compat bool) *TextParser {
	if compat {
		return &TextParser{
			ref:    model.ParserRef{ID: "text-compat", Version: "1.3.0", Kind: model.ParserKindCompatibility},
			compat: true,
		}
	}
	return &TextParser{
		ref: model.ParserRef{ID: "text-primary", Version: "2.2.0", Kind: model.ParserKindPrimary},
	}
}

func (p *TextParser) Ref() model.ParserRef {
	return p.ref
}

func (p *TextParser) Parse(ctx context.Context, input Input) Result {
	if err := ctx.Err(); err != nil {
		return Result{Failure: failure(p.ref, "parse", "canceled", err.Error(), model.FailureLocation{})}
	}
	if p.compat {
		return Result{Output: normalizeOutput(repairText(input.Data))}
	}
	if offset, kind := firstTextDamage(input.Data); offset >= 0 {
		prefix := string(input.Data[:offset])
		location := locationAt(input.Data, int64(offset), "text")
		return Result{
			Output:  normalizeOutput(prefix),
			Failure: failure(p.ref, "decode", kind, "text contains bytes that the primary parser cannot decode", location),
		}
	}
	return Result{Output: normalizeOutput(string(input.Data))}
}

func firstTextDamage(data []byte) (int, string) {
	for i := 0; i < len(data); {
		if data[i] == 0 {
			return i, "nul_bytes"
		}
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && size == 1 {
			return i, "invalid_utf8"
		}
		i += size
	}
	return -1, ""
}

func repairText(data []byte) string {
	var builder strings.Builder
	builder.Grow(len(data))
	for i := 0; i < len(data); {
		if data[i] == 0 {
			builder.WriteRune(utf8.RuneError)
			i++
			continue
		}
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && size == 1 {
			builder.WriteRune(utf8.RuneError)
			i++
			continue
		}
		builder.WriteRune(r)
		i += size
	}
	return builder.String()
}
