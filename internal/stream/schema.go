package stream

import (
	"encoding/json"
	"fmt"
)

// Schema 是本地 mock 的简易参数约束：必填字段及字段类型。
type Schema struct {
	Required []string          `json:"required"`
	Types    map[string]string `json:"types"` // 字段名 -> string|number|boolean
}

// SchemaRegistry 按工具名维护 Schema，本地 mock 实现。
type SchemaRegistry struct {
	schemas map[string]Schema
}

func NewSchemaRegistry(schemas map[string]Schema) *SchemaRegistry {
	return &SchemaRegistry{schemas: schemas}
}

// DefaultSchemas 返回本地 mock 使用的内置 Schema 集合。
func DefaultSchemas() map[string]Schema {
	return map[string]Schema{
		"get_weather": {
			Required: []string{"city"},
			Types:    map[string]string{"city": "string", "days": "number"},
		},
		"search_docs": {
			Required: []string{"query"},
			Types:    map[string]string{"query": "string", "limit": "number"},
		},
		"create_ticket": {
			Required: []string{"title", "urgent"},
			Types:    map[string]string{"title": "string", "urgent": "boolean"},
		},
	}
}

// Validate 校验拼接完成的参数 JSON，返回 nil 或具体的 Schema 不匹配原因。
func (r *SchemaRegistry) Validate(tool string, raw string) error {
	schema, ok := r.schemas[tool]
	if !ok {
		return fmt.Errorf("工具 %q 未注册 Schema", tool)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		return fmt.Errorf("参数不是合法 JSON: %w", err)
	}
	for _, field := range schema.Required {
		if _, ok := args[field]; !ok {
			return fmt.Errorf("缺少必填字段 %q", field)
		}
	}
	for field, want := range schema.Types {
		v, ok := args[field]
		if !ok {
			continue
		}
		if got := jsonType(v); got != want {
			return fmt.Errorf("字段 %q 类型应为 %s，实际为 %s", field, want, got)
		}
	}
	return nil
}

func jsonType(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	default:
		return "object"
	}
}
