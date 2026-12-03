package httpapi

import "encoding/json"

// 模板入口名，与 templates.go 中 Parse 的命名模板对应。
const (
	indexTpl   = "index"
	historyTpl = "history"
	recordTpl  = "record"
)

func marshalIndent(v any) ([]byte, error) {
	return json.MarshalIndent(v, "", "  ")
}
