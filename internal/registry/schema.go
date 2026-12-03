package registry

import (
	"encoding/json"
	"fmt"
	"sort"
)

// Schema 是 JSON Schema 的最小子集，用于描述工具参数与返回值结构。
type Schema struct {
	Type       string            `json:"type"`
	Properties map[string]Schema `json:"properties,omitempty"`
	Required   []string          `json:"required,omitempty"`
	Items      *Schema           `json:"items,omitempty"`
}

// Validate 校验 value 是否满足 Schema 约束。
func (s Schema) Validate(value any) error {
	return s.validate("$", value)
}

func (s Schema) validate(path string, value any) error {
	switch s.Type {
	case "object":
		obj, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: 期望 object，实际为 %s", path, kindOf(value))
		}
		for _, key := range s.Required {
			if _, ok := obj[key]; !ok {
				return fmt.Errorf("%s: 缺少必填字段 %q", path, key)
			}
		}
		keys := make([]string, 0, len(s.Properties))
		for key := range s.Properties {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if v, ok := obj[key]; ok {
				if err := s.Properties[key].validate(path+"."+key, v); err != nil {
					return err
				}
			}
		}
	case "array":
		arr, ok := value.([]any)
		if !ok {
			return fmt.Errorf("%s: 期望 array，实际为 %s", path, kindOf(value))
		}
		if s.Items != nil {
			for i, item := range arr {
				if err := s.Items.validate(fmt.Sprintf("%s[%d]", path, i), item); err != nil {
					return err
				}
			}
		}
	case "string":
		if _, ok := value.(string); !ok {
			return fmt.Errorf("%s: 期望 string，实际为 %s", path, kindOf(value))
		}
	case "number":
		switch value.(type) {
		case float64, float32, int, int64, json.Number:
		default:
			return fmt.Errorf("%s: 期望 number，实际为 %s", path, kindOf(value))
		}
	case "integer":
		switch v := value.(type) {
		case float64:
			if v != float64(int64(v)) {
				return fmt.Errorf("%s: 期望 integer，实际为 %v", path, v)
			}
		case int, int64:
		default:
			return fmt.Errorf("%s: 期望 integer，实际为 %s", path, kindOf(value))
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%s: 期望 boolean，实际为 %s", path, kindOf(value))
		}
	case "null":
		if value != nil {
			return fmt.Errorf("%s: 期望 null，实际为 %s", path, kindOf(value))
		}
	case "":
		// 未声明类型时不做约束。
	default:
		return fmt.Errorf("%s: 未知 schema 类型 %q", path, s.Type)
	}
	return nil
}

func kindOf(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case bool:
		return "boolean"
	case float64, float32, int, int64, json.Number:
		return "number"
	default:
		return fmt.Sprintf("%T", value)
	}
}
