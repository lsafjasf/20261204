package detection

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"docparse/internal/mock"
	"docparse/internal/model"
)

type Recognizer interface {
	Recognize(ctx context.Context, req mock.FormatRequest) (mock.FormatResponse, error)
}

type Detector struct {
	Recognizer Recognizer
	MockSource string
}

func (d *Detector) Detect(ctx context.Context, fileName string, data []byte) (model.Detection, error) {
	if d.Recognizer == nil {
		return model.Detection{}, fmt.Errorf("format recognizer is not configured")
	}
	if len(data) > 64<<20 {
		return model.Detection{}, fmt.Errorf("document exceeds 64 MiB detection limit")
	}
	sum := sha256.Sum256(data)
	archive := probeArchive(data)
	recognition, err := d.Recognizer.Recognize(ctx, mock.FormatRequest{
		FileName:       fileName,
		Size:           int64(len(data)),
		Head:           byteSlice(data, 0, 512),
		Tail:           byteSlice(data, max(0, len(data)-512), len(data)),
		ArchiveEntries: archive.Entries,
	})
	if err != nil {
		return model.Detection{}, fmt.Errorf("recognize format via local mock: %w", err)
	}
	format := recognition.Format
	if format == "" {
		format = model.FormatUnknown
	}
	mediaType := recognition.MediaType
	if mediaType == "" {
		mediaType = "application/octet-stream"
	}
	source := recognition.Source
	if source == "" {
		source = d.MockSource
	}
	encryption := detectEncryption(data, format)
	damage := detectDamage(data, format, archive, encryption.Encrypted)
	result := model.Detection{
		Format:           format,
		MediaType:        mediaType,
		Confidence:       recognition.Confidence,
		RecognizedBy:     source,
		RecognitionNotes: append([]string(nil), recognition.Notes...),
		Encryption:       encryption,
		Damage:           damage,
		DamageDetected:   len(damage) > 0,
		Size:             int64(len(data)),
		SHA256:           hex.EncodeToString(sum[:]),
		DetectedAt:       time.Now().UTC(),
	}
	return result, nil
}

type archiveProbe struct {
	Entries []string
	Err     error
}

func probeArchive(data []byte) archiveProbe {
	if len(data) < 4 || !bytes.Equal(data[:4], []byte("PK\x03\x04")) {
		return archiveProbe{}
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return archiveProbe{Err: err}
	}
	probe := archiveProbe{}
	for _, file := range reader.File {
		if len(probe.Entries) >= 200 {
			break
		}
		probe.Entries = append(probe.Entries, file.Name)
	}
	return probe
}

func detectEncryption(data []byte, format string) model.EncryptionFinding {
	if bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}) {
		return model.EncryptionFinding{
			Encrypted: true,
			Method:    "ole_compound_container",
			Evidence:  "OOXML encrypted package uses OLE compound storage",
			Offset:    0,
		}
	}
	if format == model.FormatPDF {
		if offset := bytes.Index(data, []byte("/Encrypt")); offset >= 0 {
			return model.EncryptionFinding{
				Encrypted: true,
				Method:    "pdf_standard_security",
				Evidence:  "PDF trailer references an /Encrypt dictionary",
				Offset:    int64(offset),
			}
		}
	}
	if format == model.FormatDOCX || format == model.FormatZIP {
		reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err == nil {
			for _, file := range reader.File {
				if file.Flags&1 != 0 {
					return model.EncryptionFinding{
						Encrypted: true,
						Method:    "zip_entry_encryption",
						Evidence:  "ZIP entry " + file.Name + " has the encryption flag",
					}
				}
			}
		}
	}
	return model.EncryptionFinding{}
}

func detectDamage(data []byte, format string, archive archiveProbe, encrypted bool) []model.DamageRange {
	var damage []model.DamageRange
	switch format {
	case model.FormatText, model.FormatMarkdown:
		damage = append(damage, invalidUTF8Ranges(data)...)
		damage = append(damage, nulRanges(data)...)
	case model.FormatPDF:
		if !bytes.HasPrefix(data, []byte("%PDF-")) {
			damage = append(damage, model.DamageRange{
				Kind:      "missing_pdf_header",
				Detail:    "PDF header %PDF- is missing",
				StartByte: 0,
				EndByte:   min64(5, int64(len(data))),
				StartLine: 1,
				EndLine:   1,
			})
		}
		if !bytes.Contains(data, []byte("%%EOF")) {
			offset := max64(0, int64(len(data))-16)
			damage = append(damage, byteRange(data, "pdf_truncated", "PDF end-of-file marker is missing", offset, int64(len(data))))
		}
	case model.FormatDOCX, model.FormatZIP:
		if !encrypted {
			if archive.Err != nil {
				offset := lastZIPEnd(data)
				damage = append(damage, byteRange(data, "zip_structure", archive.Err.Error(), offset, int64(len(data))))
			} else if end := bytes.LastIndex(data, []byte("PK\x05\x06")); end < 0 {
				damage = append(damage, byteRange(data, "zip_truncated", "ZIP end-of-central-directory record is missing", max64(0, int64(len(data))-4), int64(len(data))))
			}
			if format == model.FormatDOCX {
				damage = append(damage, documentXMLDamage(data)...)
			}
		}
	}
	sort.Slice(damage, func(i, j int) bool {
		if damage[i].StartByte == damage[j].StartByte {
			return damage[i].EntryOffset < damage[j].EntryOffset
		}
		return damage[i].StartByte < damage[j].StartByte
	})
	if len(damage) > 50 {
		damage = damage[:50]
	}
	return damage
}

func invalidUTF8Ranges(data []byte) []model.DamageRange {
	var ranges []model.DamageRange
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		if r != utf8.RuneError || size != 1 {
			i += size
			continue
		}
		start := i
		i++
		for i < len(data) {
			r, size = utf8.DecodeRune(data[i:])
			if r == utf8.RuneError && size == 1 {
				i++
				continue
			}
			break
		}
		ranges = append(ranges, byteRange(data, "invalid_utf8", "bytes cannot be decoded as UTF-8", int64(start), int64(i)))
		if len(ranges) >= 20 {
			break
		}
	}
	return ranges
}

func nulRanges(data []byte) []model.DamageRange {
	var ranges []model.DamageRange
	for i := 0; i < len(data); {
		if data[i] != 0 {
			i++
			continue
		}
		start := i
		for i < len(data) && data[i] == 0 {
			i++
		}
		ranges = append(ranges, byteRange(data, "nul_bytes", "NUL byte run found in text document", int64(start), int64(i)))
		if len(ranges) >= 10 {
			break
		}
	}
	return ranges
}

func documentXMLDamage(data []byte) []model.DamageRange {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil
	}
	for _, file := range reader.File {
		if !strings.EqualFold(file.Name, "word/document.xml") {
			continue
		}
		body, err := file.Open()
		if err != nil {
			return []model.DamageRange{{
				Kind:   "zip_entry",
				Detail: err.Error(),
				Entry:  file.Name,
			}}
		}
		decoder := xml.NewDecoder(body)
		var decodeErr error
		for {
			if _, decodeErr = decoder.Token(); decodeErr != nil {
				break
			}
		}
		body.Close()
		if decodeErr == nil || decodeErr == io.EOF {
			return nil
		}
		return []model.DamageRange{{
			Kind:        "xml_structure",
			Detail:      decodeErr.Error(),
			Entry:       file.Name,
			EntryOffset: decoder.InputOffset(),
		}}
	}
	return nil
}

func byteRange(data []byte, kind, detail string, start, end int64) model.DamageRange {
	start = max64(0, min64(start, int64(len(data))))
	end = max64(start, min64(end, int64(len(data))))
	return model.DamageRange{
		Kind:      kind,
		Detail:    detail,
		StartByte: start,
		EndByte:   end,
		StartLine: lineAt(data, start),
		EndLine:   lineAt(data, end),
	}
}

func lineAt(data []byte, offset int64) int {
	if offset < 0 {
		offset = 0
	}
	if offset > int64(len(data)) {
		offset = int64(len(data))
	}
	return bytes.Count(data[:offset], []byte{'\n'}) + 1
}

func lastZIPEnd(data []byte) int64 {
	if end := bytes.LastIndex(data, []byte("PK\x05\x06")); end >= 0 {
		return int64(end)
	}
	if end := bytes.LastIndex(data, []byte("PK\x01\x02")); end >= 0 {
		return int64(end)
	}
	return max64(0, int64(len(data))-4)
}

func byteSlice(data []byte, start, end int) []byte {
	start = max(0, min(start, len(data)))
	end = max(start, min(end, len(data)))
	return append([]byte(nil), data[start:end]...)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
