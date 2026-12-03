package parser

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"html"
	"io"
	"regexp"
	"strings"

	"docparse/internal/model"
)

var docxTextElement = regexp.MustCompile(`(?s)<w:t(?:\s[^>]*)?>(.*?)</w:t>`)
var docxTagElement = regexp.MustCompile(`<[^>]+>`)
var primaryDOCXRef = model.ParserRef{ID: "docx-primary", Version: "2.0.4", Kind: model.ParserKindPrimary}
var compatDOCXRef = model.ParserRef{ID: "docx-compat", Version: "1.2.2", Kind: model.ParserKindCompatibility}

type DOCXParser struct {
	ref    model.ParserRef
	compat bool
}

func NewDOCXParser(compat bool) *DOCXParser {
	if compat {
		return &DOCXParser{
			ref:    model.ParserRef{ID: "docx-compat", Version: "1.2.2", Kind: model.ParserKindCompatibility},
			compat: true,
		}
	}
	return &DOCXParser{
		ref: primaryDOCXRef,
	}
}

func (p *DOCXParser) Ref() model.ParserRef {
	return p.ref
}

func (p *DOCXParser) Parse(ctx context.Context, input Input) Result {
	if err := ctx.Err(); err != nil {
		return Result{Failure: failure(p.ref, "parse", "canceled", err.Error(), model.FailureLocation{})}
	}
	if input.Detection.Encryption.Encrypted {
		return Result{Failure: failure(p.ref, "decrypt", "encrypted_document", "encrypted OOXML package cannot be parsed without a key", model.FailureLocation{Region: "encryption"})}
	}
	if p.compat {
		return parseDOCXCompatibility(input)
	}
	return parseDOCXPrimary(input)
}

func parseDOCXPrimary(input Input) Result {
	reader, err := zip.NewReader(bytes.NewReader(input.Data), int64(len(input.Data)))
	if err != nil {
		location := damageLocation(input, "zip_structure")
		if location.ByteOffset == 0 && location.Region == "" {
			location = locationAt(input.Data, int64(len(input.Data)), "zip_structure")
		}
		return Result{Failure: failure(primaryDOCXRef, "archive", "zip_open", err.Error(), location)}
	}
	entry := findZIPEntry(reader, "word/document.xml")
	if entry == nil {
		return Result{Failure: failure(primaryDOCXRef, "archive", "missing_document_xml", "word/document.xml is absent", model.FailureLocation{Entry: "word/document.xml"})}
	}
	body, err := entry.Open()
	if err != nil {
		return Result{Failure: failure(primaryDOCXRef, "archive", "entry_open", err.Error(), model.FailureLocation{Entry: entry.Name, Region: "zip_entry"})}
	}
	defer body.Close()
	decoder := xml.NewDecoder(body)
	var paragraphs []string
	var current strings.Builder
	var failureResult *Result
	inText := false
	for {
		token, tokenErr := decoder.Token()
		if tokenErr == io.EOF {
			break
		}
		if tokenErr != nil {
			failureResult = &Result{
				Output: normalizeOutput(strings.Join(append(paragraphs, current.String()), "\n")),
				Failure: failure(primaryDOCXRef, "xml", "xml_decode", tokenErr.Error(), model.FailureLocation{
					Entry:       entry.Name,
					EntryOffset: decoder.InputOffset(),
					Region:      "document_xml",
				}),
			}
			break
		}
		switch value := token.(type) {
		case xml.StartElement:
			switch value.Name.Local {
			case "p":
				current.Reset()
			case "t":
				inText = true
			}
		case xml.CharData:
			if inText {
				current.Write(value)
			}
		case xml.EndElement:
			switch value.Name.Local {
			case "t":
				inText = false
			case "p":
				if text := strings.TrimSpace(current.String()); text != "" {
					paragraphs = append(paragraphs, text)
				}
				current.Reset()
			}
		}
	}
	if failureResult != nil {
		return *failureResult
	}
	if text := strings.TrimSpace(current.String()); text != "" {
		paragraphs = append(paragraphs, text)
	}
	return Result{Output: normalizeOutput(strings.Join(paragraphs, "\n"))}
}

func parseDOCXCompatibility(input Input) Result {
	reader, err := zip.NewReader(bytes.NewReader(input.Data), int64(len(input.Data)))
	if err == nil {
		if entry := findZIPEntry(reader, "word/document.xml"); entry != nil {
			if body, openErr := entry.Open(); openErr == nil {
				raw, readErr := io.ReadAll(io.LimitReader(body, 64<<20))
				body.Close()
				if readErr == nil {
					text := tolerantDOCXText(raw)
					if text != "" {
						return Result{Output: normalizeOutput(text)}
					}
				}
			}
		}
	}
	text := strings.TrimSpace(strings.Join(printableRuns(input.Data), "\n"))
	if text == "" {
		return Result{Failure: failure(compatDOCXRef, "recover", "no_recoverable_text", "compatibility path found no recoverable text", damageLocation(input, "zip_structure"))}
	}
	return Result{Output: normalizeOutput(text)}
}

func tolerantDOCXText(raw []byte) string {
	var lines []string
	for _, match := range docxTextElement.FindAllSubmatch(raw, -1) {
		text := strings.TrimSpace(html.UnescapeString(string(match[1])))
		if text != "" {
			lines = append(lines, text)
		}
	}
	if len(lines) > 0 {
		return strings.Join(lines, "\n")
	}
	stripped := docxTagElement.ReplaceAllString(string(raw), "\n")
	for _, line := range strings.Split(html.UnescapeString(stripped), "\n") {
		if text := strings.TrimSpace(line); text != "" {
			lines = append(lines, text)
		}
	}
	return strings.Join(lines, "\n")
}

func findZIPEntry(reader *zip.Reader, name string) *zip.File {
	for _, entry := range reader.File {
		if strings.EqualFold(entry.Name, name) {
			return entry
		}
	}
	return nil
}

func damageLocation(input Input, kind string) model.FailureLocation {
	for _, damage := range input.Detection.Damage {
		if damage.Kind != kind {
			continue
		}
		location := locationAt(input.Data, damage.StartByte, damage.Kind)
		location.Entry = damage.Entry
		location.EntryOffset = damage.EntryOffset
		return location
	}
	return model.FailureLocation{}
}
