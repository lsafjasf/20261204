package parser

import (
	"context"
	"fmt"
	"strings"
	"time"

	"docparse/internal/model"
)

type Input struct {
	FileName  string
	Data      []byte
	Detection model.Detection
}

type Result struct {
	Output  string
	Failure *model.Failure
}

type Parser interface {
	Ref() model.ParserRef
	Parse(ctx context.Context, input Input) Result
}

type Registry struct {
	byID            map[string]Parser
	primaryByFormat map[string]Parser
	compatByFormat  map[string]model.ParserRef
}

func NewRegistry() *Registry {
	registry := &Registry{
		byID:            map[string]Parser{},
		primaryByFormat: map[string]Parser{},
		compatByFormat:  map[string]model.ParserRef{},
	}
	registry.registerToFormat(model.FormatText, NewTextParser(false), model.FormatMarkdown)
	registry.registerToFormat(model.FormatPDF, NewPDFParser(false))
	registry.registerToFormat(model.FormatDOCX, NewDOCXParser(false))
	textCompat := NewTextParser(true)
	pdfCompat := NewPDFParser(true)
	docxCompat := NewDOCXParser(true)
	registry.register(textCompat)
	registry.register(pdfCompat)
	registry.register(docxCompat)
	registry.compatByFormat[model.FormatText] = textCompat.Ref()
	registry.compatByFormat[model.FormatMarkdown] = textCompat.Ref()
	registry.compatByFormat[model.FormatPDF] = pdfCompat.Ref()
	registry.compatByFormat[model.FormatDOCX] = docxCompat.Ref()
	return registry
}

func (r *Registry) register(parser Parser) {
	r.byID[parser.Ref().ID] = parser
}

func (r *Registry) registerToFormat(format string, parser Parser, aliases ...string) {
	r.register(parser)
	r.primaryByFormat[format] = parser
	for _, alias := range aliases {
		r.primaryByFormat[alias] = parser
	}
}

func (r *Registry) Primary(format string) (Parser, bool) {
	parser, ok := r.primaryByFormat[format]
	return parser, ok
}

func (r *Registry) Matches(ref model.ParserRef, kind string) (Parser, bool) {
	parser, ok := r.byID[ref.ID]
	if !ok {
		return nil, false
	}
	registered := parser.Ref()
	if ref.Version != "" && ref.Version != registered.Version {
		return nil, false
	}
	if kind != "" && registered.Kind != kind {
		return nil, false
	}
	return parser, true
}

func (r *Registry) Compatibility(format string, ref model.ParserRef) (Parser, bool) {
	expected, ok := r.compatByFormat[format]
	if !ok || ref.ID != expected.ID || ref.Version != expected.Version || ref.Kind != model.ParserKindCompatibility {
		return nil, false
	}
	return r.Matches(ref, model.ParserKindCompatibility)
}

func failure(ref model.ParserRef, stage, code, message string, location model.FailureLocation) *model.Failure {
	return &model.Failure{
		Parser:   ref,
		Stage:    stage,
		Code:     code,
		Message:  message,
		Location: location,
		At:       time.Now().UTC(),
	}
}

func locationAt(data []byte, offset int64, region string) model.FailureLocation {
	if offset < 0 {
		offset = 0
	}
	if offset > int64(len(data)) {
		offset = int64(len(data))
	}
	line := 1
	column := 1
	for i := int64(0); i < offset; i++ {
		if data[i] == '\n' {
			line++
			column = 1
		} else {
			column++
		}
	}
	return model.FailureLocation{ByteOffset: offset, Line: line, Column: column, Region: region}
}

func normalizeOutput(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	value = strings.TrimRight(value, "\n ")
	if value != "" {
		value += "\n"
	}
	return value
}

func validateRef(ref model.ParserRef, kind string) error {
	if ref.ID == "" {
		return fmt.Errorf("parser ID is empty")
	}
	if ref.Version == "" {
		return fmt.Errorf("parser version is empty")
	}
	if ref.Kind != kind {
		return fmt.Errorf("parser %s has kind %s, want %s", ref.ID, ref.Kind, kind)
	}
	return nil
}
