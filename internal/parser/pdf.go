package parser

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/hex"
	"io"
	"strings"

	"docparse/internal/model"
)

type PDFParser struct {
	ref    model.ParserRef
	compat bool
}

func NewPDFParser(compat bool) *PDFParser {
	if compat {
		return &PDFParser{
			ref:    model.ParserRef{ID: "pdf-compat", Version: "1.4.1", Kind: model.ParserKindCompatibility},
			compat: true,
		}
	}
	return &PDFParser{
		ref: model.ParserRef{ID: "pdf-primary", Version: "2.1.0", Kind: model.ParserKindPrimary},
	}
}

func (p *PDFParser) Ref() model.ParserRef {
	return p.ref
}

func (p *PDFParser) Parse(ctx context.Context, input Input) Result {
	if err := ctx.Err(); err != nil {
		return Result{Failure: failure(p.ref, "parse", "canceled", err.Error(), model.FailureLocation{})}
	}
	if input.Detection.Encryption.Encrypted {
		location := model.FailureLocation{
			ByteOffset: input.Detection.Encryption.Offset,
			Region:     "encryption",
		}
		return Result{Failure: failure(p.ref, "decrypt", "encrypted_document", "encrypted PDF cannot be parsed without a key", location)}
	}
	if !bytes.HasPrefix(input.Data, []byte("%PDF-")) {
		return Result{Failure: failure(p.ref, "structure", "missing_pdf_header", "PDF header %PDF- is missing", model.FailureLocation{ByteOffset: 0, Line: 1, Column: 1, Region: "header"})}
	}
	if p.compat {
		return Result{Output: normalizeOutput(strings.Join(pdfLooseText(input.Data), "\n"))}
	}

	limit := int64(len(input.Data))
	var damaged *model.DamageRange
	for i := range input.Detection.Damage {
		if input.Detection.Damage[i].Kind == "pdf_truncated" {
			damaged = &input.Detection.Damage[i]
			if input.Detection.Damage[i].StartByte < limit {
				limit = input.Detection.Damage[i].StartByte
			}
			break
		}
	}
	lines, offset, code, message := pdfPrimaryText(input.Data, limit)
	output := normalizeOutput(strings.Join(lines, "\n"))
	if code != "" {
		return Result{
			Output:  output,
			Failure: failure(p.ref, "stream", code, message, locationAt(input.Data, offset, "pdf_stream")),
		}
	}
	if damaged != nil {
		location := locationAt(input.Data, damaged.StartByte, "pdf_trailer")
		return Result{
			Output:  output,
			Failure: failure(p.ref, "structure", "pdf_truncated", "PDF is truncated before a complete end-of-file marker", location),
		}
	}
	return Result{Output: output}
}

func pdfPrimaryText(data []byte, limit int64) ([]string, int64, string, string) {
	var lines []string
	position := 0
	for position < len(data) {
		index := bytes.Index(data[position:], []byte("stream"))
		if index < 0 {
			break
		}
		start := position + index
		if start >= 3 && bytes.Equal(data[start-3:start], []byte("end")) {
			position = start + len("stream")
			continue
		}
		if int64(start) >= limit {
			break
		}
		contentStart := start + len("stream")
		if contentStart < len(data) && data[contentStart] == '\r' {
			contentStart++
		}
		if contentStart < len(data) && data[contentStart] == '\n' {
			contentStart++
		}
		contentEnd := bytes.Index(data[contentStart:], []byte("endstream"))
		if contentEnd < 0 {
			contentEnd = int(limit) - contentStart
			if contentEnd < 0 {
				contentEnd = 0
			}
		} else {
			contentEnd += contentStart
		}
		if contentEnd > len(data) {
			contentEnd = len(data)
		}
		if int64(contentEnd) > limit {
			contentEnd = int(limit)
		}
		if contentEnd < contentStart {
			contentEnd = contentStart
		}
		stream := data[contentStart:contentEnd]
		dictionary := data[maxInt(0, start-2048):start]
		decoded := stream
		if bytes.Contains(dictionary, []byte("/FlateDecode")) {
			reader, err := zlib.NewReader(bytes.NewReader(stream))
			if err != nil {
				return lines, int64(contentStart), "flate_decode", err.Error()
			}
			decoded, err = io.ReadAll(io.LimitReader(reader, 32<<20))
			reader.Close()
			if err != nil {
				return lines, int64(contentStart), "flate_read", err.Error()
			}
		}
		lines = append(lines, pdfContentText(decoded)...)
		position = contentEnd + len("endstream")
	}
	if len(lines) == 0 {
		lines = append(lines, pdfContentText(data)...)
	}
	return lines, 0, "", ""
}

func pdfContentText(data []byte) []string {
	var lines []string
	for i := 0; i < len(data); {
		switch data[i] {
		case '(':
			value, next := pdfLiteral(data, i)
			if text := strings.TrimSpace(value); text != "" {
				lines = append(lines, text)
			}
			i = next
		case '<':
			if i+1 < len(data) && data[i+1] != '<' {
				if value, next := pdfHexLiteral(data, i); value != "" {
					lines = append(lines, value)
					i = next
					continue
				}
			}
			i++
		default:
			i++
		}
	}
	return lines
}

func pdfLooseText(data []byte) []string {
	lines := pdfContentText(data)
	lines = append(lines, printableRuns(data)...)
	seen := map[string]bool{}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || seen[line] || pdfSyntaxLine(line) {
			continue
		}
		seen[line] = true
		out = append(out, line)
	}
	return out
}

func pdfLiteral(data []byte, start int) (string, int) {
	var builder strings.Builder
	depth := 1
	for i := start + 1; i < len(data); i++ {
		switch data[i] {
		case '\\':
			if i+1 >= len(data) {
				return builder.String(), i + 1
			}
			i++
			switch data[i] {
			case 'n':
				builder.WriteByte('\n')
			case 'r':
				builder.WriteByte('\r')
			case 't':
				builder.WriteByte('\t')
			case 'b':
				builder.WriteByte('\b')
			case 'f':
				builder.WriteByte('\f')
			case '(', ')', '\\':
				builder.WriteByte(data[i])
			case '\r':
				if i+1 < len(data) && data[i+1] == '\n' {
					i++
				}
			case '\n':
			default:
				if data[i] >= '0' && data[i] <= '7' {
					value := int(data[i] - '0')
					for count := 1; count < 3 && i+1 < len(data); count++ {
						if data[i+1] < '0' || data[i+1] > '7' {
							break
						}
						i++
						value = value*8 + int(data[i]-'0')
					}
					builder.WriteRune(rune(value))
				} else {
					builder.WriteByte(data[i])
				}
			}
		case '(':
			depth++
			builder.WriteByte(data[i])
		case ')':
			depth--
			if depth == 0 {
				return builder.String(), i + 1
			}
			builder.WriteByte(data[i])
		default:
			builder.WriteByte(data[i])
		}
	}
	return builder.String(), len(data)
}

func pdfHexLiteral(data []byte, start int) (string, int) {
	end := bytes.IndexByte(data[start+1:], '>')
	if end < 0 {
		return "", start + 1
	}
	raw := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, string(data[start+1:start+1+end]))
	if len(raw)%2 != 0 {
		raw += "0"
	}
	decoded, err := hex.DecodeString(raw)
	if err != nil {
		return "", start + 1 + end
	}
	return strings.TrimSpace(string(decoded)), start + 1 + end + 1
}

func printableRuns(data []byte) []string {
	var lines []string
	for i := 0; i < len(data); {
		if data[i] < 0x20 || data[i] > 0x7e {
			i++
			continue
		}
		start := i
		for i < len(data) && (data[i] == '\t' || (data[i] >= 0x20 && data[i] <= 0x7e)) {
			i++
		}
		if i-start >= 4 {
			lines = append(lines, string(data[start:i]))
		}
	}
	return lines
}

func pdfSyntaxLine(line string) bool {
	lower := strings.ToLower(strings.TrimSpace(line))
	switch lower {
	case "%pdf-", "obj", "endobj", "stream", "endstream", "xref", "trailer", "startxref":
		return true
	}
	if strings.HasPrefix(lower, "%pdf-") {
		return true
	}
	if _, err := parseInteger(lower); err == nil {
		return true
	}
	return false
}

func parseInteger(value string) (int, error) {
	if value == "" {
		return 0, io.ErrUnexpectedEOF
	}
	number := 0
	for _, r := range value {
		if r < '0' || r > '9' {
			return 0, io.ErrUnexpectedEOF
		}
		number = number*10 + int(r-'0')
	}
	return number, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
