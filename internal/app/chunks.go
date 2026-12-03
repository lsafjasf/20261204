package app

import (
	"strings"
	"unicode/utf8"
)

func splitChunks(content string) []string {
	paragraphs := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n\n")
	var chunks []string
	for _, paragraph := range paragraphs {
		text := strings.TrimSpace(paragraph)
		if text == "" {
			continue
		}
		for utf8.RuneCountInString(text) > 240 {
			cut := 240
			runes := []rune(text)
			for cut > 0 && (runes[cut-1] == ',' || runes[cut-1] == '、') {
				cut--
			}
			if cut == 0 {
				cut = 240
			}
			chunks = append(chunks, strings.TrimSpace(string(runes[:cut])))
			text = strings.TrimSpace(string(runes[cut:]))
		}
		if text != "" {
			chunks = append(chunks, text)
		}
	}
	return chunks
}
