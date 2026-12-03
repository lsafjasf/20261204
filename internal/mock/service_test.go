package mock

import (
	"context"
	"net/http/httptest"
	"testing"

	"docparse/internal/model"
)

func TestClientRecognizesFormatAndRecommendsCompatibility(t *testing.T) {
	server := httptest.NewServer(Handler())
	defer server.Close()
	client := NewClient(server.URL)

	format, err := client.Recognize(context.Background(), FormatRequest{
		FileName: "report.pdf",
		Size:     20,
		Head:     []byte("%PDF-1.4"),
		Tail:     []byte("%%EOF"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if format.Format != model.FormatPDF || format.Source != Source {
		t.Fatalf("format = %+v", format)
	}
	docx, err := client.Recognize(context.Background(), FormatRequest{
		FileName:       "notes.bin",
		Head:           []byte("PK\x03\x04"),
		ArchiveEntries: []string{"word/document.xml"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if docx.Format != model.FormatDOCX {
		t.Fatalf("docx format = %+v", docx)
	}

	recommendation, err := client.RecommendCompatibility(context.Background(), CompatibilityRequest{
		Format:       model.FormatPDF,
		Primary:      model.ParserRef{ID: "pdf-primary", Version: "2.1.0", Kind: model.ParserKindPrimary},
		FailureStage: "structure",
	})
	if err != nil {
		t.Fatal(err)
	}
	if recommendation.Path != "compatibility" {
		t.Fatalf("path = %q", recommendation.Path)
	}
	if recommendation.Parser.ID != "pdf-compat" || recommendation.Parser.Kind != model.ParserKindCompatibility {
		t.Fatalf("parser = %+v", recommendation.Parser)
	}
	if recommendation.Parser.Version != "1.4.1" {
		t.Fatalf("version = %q", recommendation.Parser.Version)
	}
}

func TestCompatibilityUnknownFormatDoesNotRecommendFallback(t *testing.T) {
	result := compatibility(CompatibilityRequest{Format: model.FormatUnknown})
	if result.Path != "none" || result.Parser.ID != "" {
		t.Fatalf("result = %+v", result)
	}
}
