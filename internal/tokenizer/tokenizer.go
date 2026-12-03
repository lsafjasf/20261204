// Package tokenizer implements deterministic, standard-library-only token
// estimates. It is intentionally a segmentation model rather than a byte-for-byte
// reproduction of a vendor BPE vocabulary: budgets need stable, versioned counts,
// and the version is part of every cache and response provenance record.
package tokenizer

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Count is a tokenizer result for one piece of text.
type Count struct {
	Tokens int `json:"tokens"`
	Bytes  int `json:"bytes"`
	Runes  int `json:"runes"`
}

// Profile defines provider-specific segmentation parameters. All values are
// positive lengths except the per-message/request overhead fields, which may be
// zero. When Version changes, every cached count for the tokenizer must be
// recomputed.
type Profile struct {
	ID              string `json:"id"`
	Version         string `json:"version"`
	Source          string `json:"source"`
	LatinChunk      int    `json:"latin_chunk"`
	CJKPerToken     int    `json:"cjk_per_token"`
	DigitGroup      int    `json:"digit_group"`
	WhitespaceChunk int    `json:"whitespace_chunk"`
	PunctChunk      int    `json:"punct_chunk"`
	EmojiTokens     int    `json:"emoji_tokens"`
	MessageOverhead int    `json:"message_overhead"`
	RoleTokens      int    `json:"role_tokens"`
	RequestOverhead int    `json:"request_overhead"`
}

// Tokenizer is a versioned, concurrency-safe value. Its methods do not mutate
// state and can be shared by all requests.
type Tokenizer struct {
	profile Profile
}

// New validates a profile and returns its tokenizer.
func New(profile Profile) (*Tokenizer, error) {
	switch {
	case strings.TrimSpace(profile.ID) == "":
		return nil, fmt.Errorf("tokenizer: id is required")
	case strings.TrimSpace(profile.Version) == "":
		return nil, fmt.Errorf("tokenizer %q: version is required", profile.ID)
	case profile.LatinChunk < 1, profile.CJKPerToken < 1, profile.DigitGroup < 1,
		profile.WhitespaceChunk < 1, profile.PunctChunk < 1, profile.EmojiTokens < 1:
		return nil, fmt.Errorf("tokenizer %q: chunk sizes must be positive", profile.ID)
	case profile.MessageOverhead < 0, profile.RoleTokens < 0, profile.RequestOverhead < 0:
		return nil, fmt.Errorf("tokenizer %q: overheads must not be negative", profile.ID)
	}
	if profile.Source == "" {
		profile.Source = "stdlib-unicode-segmenter"
	}
	return &Tokenizer{profile: profile}, nil
}

// ID returns the stable tokenizer identifier.
func (t *Tokenizer) ID() string { return t.profile.ID }

// Version returns the tokenizer version used for cache invalidation.
func (t *Tokenizer) Version() string { return t.profile.Version }

// Profile returns a copy of the tokenizer configuration.
func (t *Tokenizer) Profile() Profile { return t.profile }

// Count segments text into deterministic token estimates. Invalid UTF-8 bytes
// are counted as one fallback token each.
func (t *Tokenizer) Count(text string) Count {
	out := Count{Bytes: len(text)}
	var current class
	run := 0
	inRun := false

	flush := func() {
		if run == 0 {
			return
		}
		out.Tokens += t.tokensFor(current, run)
		run = 0
		inRun = false
	}

	for pos := 0; pos < len(text); {
		r, size := utf8.DecodeRuneInString(text[pos:])
		if r == utf8.RuneError && size == 1 {
			flush()
			out.Runes++
			out.Tokens++
			pos++
			continue
		}
		kind := classify(r)
		if inRun && kind != current {
			flush()
		}
		current = kind
		inRun = true
		run++
		out.Runes++
		pos += size
	}
	flush()
	return out
}

func (t *Tokenizer) tokensFor(kind class, runes int) int {
	p := t.profile
	switch kind {
	case classLetter:
		return ceilDiv(runes, p.LatinChunk)
	case classDigit:
		return ceilDiv(runes, p.DigitGroup)
	case classSpace:
		return ceilDiv(runes, p.WhitespaceChunk)
	case classCJK:
		return ceilDiv(runes, p.CJKPerToken)
	case classPunct:
		return ceilDiv(runes, p.PunctChunk)
	case classEmoji:
		return runes * p.EmojiTokens
	case classOther:
		return ceilDiv(runes, 2)
	default:
		return runes
	}
}

func ceilDiv(n, d int) int { return (n + d - 1) / d }

type class uint8

const (
	classLetter class = iota
	classDigit
	classSpace
	classCJK
	classPunct
	classEmoji
	classOther
)

func classify(r rune) class {
	switch {
	case unicode.Is(unicode.Han, r), unicode.Is(unicode.Hiragana, r),
		unicode.Is(unicode.Katakana, r), unicode.Is(unicode.Hangul, r):
		return classCJK
	case unicode.IsSpace(r):
		return classSpace
	case unicode.IsDigit(r):
		return classDigit
	case unicode.IsPunct(r):
		return classPunct
	case isEmoji(r):
		return classEmoji
	case unicode.IsLetter(r), unicode.IsMark(r):
		return classLetter
	default:
		return classOther
	}
}

func isEmoji(r rune) bool {
	return (r >= 0x1F000 && r <= 0x1FAFF) ||
		(r >= 0x2600 && r <= 0x27BF) ||
		(r >= 0xFE00 && r <= 0xFE0F) ||
		r == 0x200D
}
