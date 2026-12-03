package detection

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http/httptest"
	"testing"

	"docparse/internal/mock"
	"docparse/internal/model"
)

func newTestDetector(t *testing.T) *Detector {
	t.Helper()
	server := httptest.NewServer(mock.Handler())
	t.Cleanup(server.Close)
	return &Detector{
		Recognizer: mock.NewClient(server.URL),
		MockSource: mock.Source,
	}
}

func TestDetectTextInvalidUTF8Position(t *testing.T) {
	detected, err := newTestDetector(t).Detect(context.Background(), "notes.txt", []byte("alpha\n\xffbad\n"))
	if err != nil {
		t.Fatal(err)
	}
	if detected.Format != model.FormatText {
		t.Fatalf("format = %q", detected.Format)
	}
	if len(detected.Damage) != 1 {
		t.Fatalf("damage = %+v", detected.Damage)
	}
	damage := detected.Damage[0]
	if damage.Kind != "invalid_utf8" || damage.StartByte != 6 || damage.StartLine != 2 {
		t.Fatalf("damage = %+v", damage)
	}
}

func TestDetectEncryptedPDF(t *testing.T) {
	data := []byte("%PDF-1.7\n1 0 obj\n<< /Encrypt 2 0 R >>\nendobj\n")
	detected, err := newTestDetector(t).Detect(context.Background(), "secret.pdf", data)
	if err != nil {
		t.Fatal(err)
	}
	if !detected.Encryption.Encrypted {
		t.Fatal("expected encrypted PDF")
	}
	if detected.Encryption.Method != "pdf_standard_security" {
		t.Fatalf("encryption = %+v", detected.Encryption)
	}
	if detected.Encryption.Offset != int64(bytes.Index(data, []byte("/Encrypt"))) {
		t.Fatalf("offset = %d", detected.Encryption.Offset)
	}
}

func TestDetectDOCXXMLDamage(t *testing.T) {
	data := buildBrokenDOCX(t)
	detected, err := newTestDetector(t).Detect(context.Background(), "broken.docx", data)
	if err != nil {
		t.Fatal(err)
	}
	if detected.Format != model.FormatDOCX {
		t.Fatalf("format = %q", detected.Format)
	}
	found := false
	for _, damage := range detected.Damage {
		if damage.Kind == "xml_structure" && damage.Entry == "word/document.xml" && damage.EntryOffset > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("damage = %+v", detected.Damage)
	}
}

func TestDetectEncryptedOOXMLContainer(t *testing.T) {
	data := append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, []byte("EncryptedPackage")...)
	detected, err := newTestDetector(t).Detect(context.Background(), "secret.docx", data)
	if err != nil {
		t.Fatal(err)
	}
	if !detected.Encryption.Encrypted || detected.Encryption.Method != "ole_compound_container" {
		t.Fatalf("encryption = %+v", detected.Encryption)
	}
	if len(detected.Damage) != 0 {
		t.Fatalf("encrypted container should not be reported as damage: %+v", detected.Damage)
	}
}

func buildBrokenDOCX(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	entry, err := writer.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = entry.Write([]byte(`<w:document><w:body><w:p><w:t>hello</w:t>`))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
