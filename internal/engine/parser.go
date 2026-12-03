package engine

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type ParseResult struct {
	Normalized string
	Terms      []string
	Phrases    []string
}

type QueryParseError struct {
	Message  string
	Position int
	Hint     string
}

func (e *QueryParseError) Error() string {
	if e.Position > 0 {
		return fmt.Sprintf("%s（第 %d 个字符）", e.Message, e.Position)
	}
	return e.Message
}

func ParseQuery(raw string) (ParseResult, error) {
	query := strings.TrimSpace(raw)
	if query == "" {
		return ParseResult{}, &QueryParseError{
			Message:  "查询为空，解析器没有生成任何检索词项",
			Position: 1,
			Hint:     "请输入至少一个词项后再检索",
		}
	}

	var quote rune
	quoteStart := 0
	escaped := false
	parenPositions := make([]int, 0, 4)
	position := 0
	for offset := 0; offset < len(query); {
		value, width := utf8.DecodeRuneInString(query[offset:])
		position++
		offset += width

		if escaped {
			escaped = false
			continue
		}
		if quote != 0 {
			if value == '\\' {
				escaped = true
				continue
			}
			if value == quote {
				quote = 0
			}
			continue
		}
		if value == '\\' {
			escaped = true
			continue
		}
		switch value {
		case '"', '\'':
			quote = value
			quoteStart = position
		case '(':
			parenPositions = append(parenPositions, position)
		case ')':
			if len(parenPositions) == 0 {
				return ParseResult{}, &QueryParseError{
					Message:  "出现未配对的右括号",
					Position: position,
					Hint:     "删除该右括号或补齐左侧左括号",
				}
			}
			parenPositions = parenPositions[:len(parenPositions)-1]
		}
	}
	if quote != 0 {
		return ParseResult{}, &QueryParseError{
			Message:  "引号未闭合，查询词项无法完整解析",
			Position: quoteStart,
			Hint:     "补全引号后重试，或删除未成对的引号",
		}
	}
	if escaped {
		return ParseResult{}, &QueryParseError{
			Message:  "查询以未完成的转义符结尾",
			Position: position,
			Hint:     "删除末尾反斜杠或补上需要转义的字符",
		}
	}
	if len(parenPositions) > 0 {
		return ParseResult{}, &QueryParseError{
			Message:  "左括号未闭合",
			Position: parenPositions[len(parenPositions)-1],
			Hint:     "补齐右括号后重试",
		}
	}

	fields := scanFields(query)
	result := ParseResult{Normalized: query}
	lastWasBinary := false
	for i, field := range fields {
		clean := strings.Trim(field.Text, "()")
		if clean == "" {
			continue
		}
		upper := strings.ToUpper(clean)
		if isOperator(upper) {
			if upper != "NOT" && (i == 0 || lastWasBinary) {
				return ParseResult{}, &QueryParseError{
					Message:  "布尔运算符位置非法，查询语法无法解析",
					Position: field.Start,
					Hint:     "在运算符左侧补充词项，或删除悬空运算符",
				}
			}
			lastWasBinary = upper == "AND" || upper == "OR" || upper == "&&" || upper == "||"
			continue
		}
		lastWasBinary = false
		if len(clean) >= 2 {
			if clean[0] == '"' && clean[len(clean)-1] == '"' {
				phrase := strings.TrimSpace(clean[1 : len(clean)-1])
				if phrase != "" {
					result.Phrases = appendUnique(result.Phrases, phrase)
					continue
				}
			}
			if clean[0] == '\'' && clean[len(clean)-1] == '\'' {
				phrase := strings.TrimSpace(clean[1 : len(clean)-1])
				if phrase != "" {
					result.Phrases = appendUnique(result.Phrases, phrase)
					continue
				}
			}
		}
		term := normalizeTerm(clean)
		if term != "" {
			result.Terms = appendUnique(result.Terms, term)
		}
	}
	if lastWasBinary {
		return ParseResult{}, &QueryParseError{
			Message:  "查询以布尔运算符结尾",
			Position: len([]rune(query)),
			Hint:     "删除末尾运算符或在其右侧补充词项",
		}
	}
	if len(result.Terms) == 0 && len(result.Phrases) == 0 {
		return ParseResult{}, &QueryParseError{
			Message:  "查询只包含运算符或标点，没有可检索词项",
			Position: 1,
			Hint:     "补充业务关键词后重试",
		}
	}
	return result, nil
}

func isOperator(value string) bool {
	switch value {
	case "AND", "OR", "NOT", "&&", "||", "!":
		return true
	default:
		return false
	}
}

func normalizeTerm(value string) string {
	value = strings.Trim(strings.TrimSpace(value), `"'.()[]{}:,;!?`)
	if value == "" {
		return ""
	}
	return strings.ToLower(value)
}

func appendUnique(values []string, value string) []string {
	for _, candidate := range values {
		if strings.EqualFold(candidate, value) {
			return values
		}
	}
	return append(values, value)
}

type field struct {
	Text  string
	Start int
}

func scanFields(query string) []field {
	var fields []field
	var current strings.Builder
	var quote rune
	escaped := false
	position := 0
	start := 0
	for offset := 0; offset < len(query); {
		value, width := utf8.DecodeRuneInString(query[offset:])
		offset += width
		position++
		if len(current.String()) == 0 {
			start = position
		}
		if escaped {
			current.WriteRune(value)
			escaped = false
			continue
		}
		if quote != 0 {
			current.WriteRune(value)
			if value == '\\' {
				escaped = true
			} else if value == quote {
				quote = 0
			}
			continue
		}
		if value == '"' || value == '\'' {
			quote = value
			current.WriteRune(value)
			continue
		}
		if unicode.IsSpace(value) {
			if current.Len() > 0 {
				fields = append(fields, field{Text: current.String(), Start: start})
				current.Reset()
			}
			continue
		}
		current.WriteRune(value)
	}
	if current.Len() > 0 {
		fields = append(fields, field{Text: current.String(), Start: start})
	}
	return fields
}
