package render

import (
	"html"
	"html/template"
	"regexp"
	"sort"
	"strings"

	"factcheck/internal/ingest"
	"factcheck/internal/model"
)

var claimMark = regexp.MustCompile(`\[\[\s*([A-Za-z0-9_-]+)\s*:\s*(.*?)\s*\]\]`)

// renderAnswer 转义答案正文，并给主张标记加上可点击的锚点徽标。
func renderAnswer(body string) string {
	escaped := html.EscapeString(body)
	return claimMark.ReplaceAllStringFunc(escaped, func(m string) string {
		groups := claimMark.FindStringSubmatch(m)
		if groups == nil {
			return m
		}
		return `<a class="claim-anchor" href="#claim-` + groups[1] +
			`">` + groups[1] + `</a> ` + groups[2]
	})
}

// highlightSnippets 把对齐片段中命中主张词项的文本包上 <mark>。
// 先转义再替换，按词长降序避免短词破坏长词。
func highlightSnippets(claimText string, aligned []model.Snippet) template.HTML {
	if len(aligned) == 0 {
		return template.HTML("<p class=\"empty\">无对齐片段</p>")
	}
	terms := uniqueTerms(ingest.Tokenize(claimText))
	sort.Slice(terms, func(i, j int) bool { return len(terms[i]) > len(terms[j]) })

	var b strings.Builder
	for _, sn := range aligned {
		safe := html.EscapeString(sn.Text)
		for _, term := range terms {
			needle := html.EscapeString(term)
			if needle == "" {
				continue
			}
			safe = strings.ReplaceAll(safe, needle, "<mark>"+needle+"</mark>")
		}
		b.WriteString(`<div class="snippet-hit"><span class="snippet-id">`)
		b.WriteString(html.EscapeString(sn.ID))
		b.WriteString(`</span><p>`)
		b.WriteString(safe)
		b.WriteString(`</p></div>`)
	}
	return template.HTML(b.String())
}

func uniqueTerms(in []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(in))
	for _, t := range in {
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}
