package parser

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"

	"docparse/internal/model"
)

func TestTextPrimaryFailsAndCompatibilityRepairs(t *testing.T) {
	input := Input{Data: []byte("alpha\n\xffbeta\n"), Detection: model.Detection{Format: model.FormatText}}
	primary := NewTextParser(false).Parse(context.Background(), input)
	if primary.Failure == nil || primary.Failure.Location.ByteOffset != 6 || primary.Failure.Location.Line != 2 {
		t.Fatalf("primary = %+v", primary)
	}
	compat := NewTextParser(true).Parse(context.Background(), input)
	if compat.Failure != nil || !strings.Contains(compat.Output, "\uFFFDbeta") {
		t.Fatalf("compat = %+v", compat)
	}
	mixed := Input{Data: []byte("alpha\n\xffinul\x00\ntext"), Detection: model.Detection{Format: model.FormatText}}
	mixedResult := NewTextParser(false).Parse(context.Background(), mixed)
	if mixedResult.Failure == nil || mixedResult.Failure.Code != "invalid_utf8" || mixedResult.Failure.Location.ByteOffset != 6 {
		t.Fatalf("mixed damage location = %+v", mixedResult.Failure)
	}
}

func TestDOCXPrimaryAndCompatibilityOnBrokenXML(t *testing.T) {
	valid := buildDOCX(t, `<w:document xmlns:w="urn:schemas-microsoft-com:office:word"><w:body><w:p><w:t>Hello</w:t></w:p><w:p><w:t>World</w:t></w:p></w:body></w:document>`)
	validInput := Input{Data: valid, Detection: model.Detection{Format: model.FormatDOCX}}
	primary := NewDOCXParser(false).Parse(context.Background(), validInput)
	if primary.Failure != nil || primary.Output != "Hello\nWorld\n" {
		t.Fatalf("valid primary = %+v", primary)
	}

	broken := buildDOCX(t, `<w:document xmlns:w="urn:schemas-microsoft-com:office:word"><w:body><w:p><w:t>Hello</w:t></w:p><w:p><w:t>Broken`)
	brokenInput := Input{Data: broken, Detection: model.Detection{Format: model.FormatDOCX}}
	failed := NewDOCXParser(false).Parse(context.Background(), brokenInput)
	if failed.Failure == nil || failed.Failure.Location.Entry != "word/document.xml" || failed.Failure.Location.EntryOffset == 0 {
		t.Fatalf("broken primary = %+v", failed.Failure)
	}
	compat := NewDOCXParser(true).Parse(context.Background(), brokenInput)
	if compat.Failure != nil || !strings.Contains(compat.Output, "Hello") {
		t.Fatalf("broken compat = %+v", compat)
	}
}

func TestRegistryOnlyAcceptsFormatCompatibilitySlot(t *testing.T) {
	registry := NewRegistry()
	if _, ok := registry.Compatibility(model.FormatPDF, model.ParserRef{ID: "text-compat", Version: "1.3.0", Kind: model.ParserKindCompatibility}); ok {
		t.Fatal("text compatibility parser must not be accepted for PDF")
	}
	if _, ok := registry.Compatibility(model.FormatPDF, model.ParserRef{ID: "pdf-compat", Version: "9.0.0", Kind: model.ParserKindCompatibility}); ok {
		t.Fatal("stale compatibility version must not be accepted")
	}
	if _, ok := registry.Compatibility(model.FormatPDF, model.ParserRef{ID: "pdf-compat", Version: "1.4.1", Kind: model.ParserKindCompatibility}); !ok {
		t.Fatal("matching PDF compatibility parser should be accepted")
	}
}

func buildDOCX(t *testing.T, documentXML string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	entry, err := writer.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(documentXML)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
