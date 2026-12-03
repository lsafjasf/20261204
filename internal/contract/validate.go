package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Failure is one compatibility failure pinned to a JSON field path.
type Failure struct {
	FieldPath string `json:"field_path"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Expected  string `json:"expected,omitempty"`
	Actual    any    `json:"actual,omitempty"`
	Severity  string `json:"severity"` // blocking | warning
}

// ValidateDocument parses raw JSON with encoding/json and walks the contract
// schema, collecting every field-level failure instead of stopping at first.
func ValidateDocument(raw []byte, c *Contract) ([]Failure, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("json decode: %w", err)
	}
	root, ok := doc.(map[string]any)
	if !ok {
		return []Failure{{
			FieldPath: "$", Code: "root_not_object", Severity: "blocking",
			Message: "contract root must be a JSON object",
		}}, nil
	}
	var failures []Failure
	validateObject(root, c.Fields, c.Required, "", &failures)
	return failures, nil
}

func validateObject(obj map[string]any, fields []FieldSchema, required []string, prefix string, out *[]Failure) {
	byName := make(map[string]*FieldSchema, len(fields))
	for i := range fields {
		byName[fields[i].Name] = &fields[i]
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		path := joinPath(prefix, key)
		schema, known := byName[key]
		if !known {
			*out = append(*out, Failure{
				FieldPath: path, Code: "unknown_field", Severity: "blocking",
				Message: "field is not declared in target contract (renamed or removed?)",
				Actual:  obj[key], Expected: strings.Join(fieldNames(fields), ", "),
			})
			continue
		}
		validateValue(path, obj[key], schema, out)
	}
	for _, req := range required {
		if v, present := obj[req]; !present || v == nil {
			*out = append(*out, Failure{
				FieldPath: joinPath(prefix, req), Code: "missing_required", Severity: "blocking",
				Message: "required field is absent or null", Expected: "non-null " + fieldTypeLabel(byName[req]),
			})
		}
	}
}

func validateValue(path string, value any, f *FieldSchema, out *[]Failure) {
	if value == nil {
		return
	}
	switch f.Type {
	case "string":
		s, ok := value.(string)
		if !ok {
			addTypeFailure(path, f, value, out)
			return
		}
		checkEnum(path, s, f.Enum, out)
	case "number", "integer":
		num, ok := value.(json.Number)
		if !ok {
			addTypeFailure(path, f, value, out)
			return
		}
		n, err := num.Float64()
		if err != nil || (f.Type == "integer" && strings.Contains(num.String(), ".")) {
			addTypeFailure(path, f, value, out)
			return
		}
		if f.Minimum != nil && n < *f.Minimum {
			*out = append(*out, Failure{FieldPath: path, Code: "out_of_range", Severity: "blocking",
				Message: fmt.Sprintf("value %v below minimum %v", n, *f.Minimum), Expected: ">=" + fmt.Sprint(*f.Minimum), Actual: value})
		}
		if f.Maximum != nil && n > *f.Maximum {
			*out = append(*out, Failure{FieldPath: path, Code: "out_of_range", Severity: "blocking",
				Message: fmt.Sprintf("value %v above maximum %v", n, *f.Maximum), Expected: "<=" + fmt.Sprint(*f.Maximum), Actual: value})
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			addTypeFailure(path, f, value, out)
		}
	case "array":
		arr, ok := value.([]any)
		if !ok {
			addTypeFailure(path, f, value, out)
			return
		}
		if f.Items != nil {
			for i, item := range arr {
				validateValue(fmt.Sprintf("%s[%d]", path, i), item, f.Items, out)
			}
		}
	case "object":
		obj, ok := value.(map[string]any)
		if !ok {
			addTypeFailure(path, f, value, out)
			return
		}
		validateObject(obj, f.Properties, f.RequiredFields, path, out)
	default:
		// Unknown schema type: accept.
	}
}

func checkEnum(path, value string, enum []string, out *[]Failure) {
	if len(enum) == 0 {
		return
	}
	for _, allowed := range enum {
		if allowed == value {
			return
		}
	}
	*out = append(*out, Failure{
		FieldPath: path, Code: "enum_value_invalid", Severity: "blocking",
		Message:  fmt.Sprintf("value %q is not in the contract enum", value),
		Expected: strings.Join(enum, " | "), Actual: value,
	})
}

func addTypeFailure(path string, f *FieldSchema, actual any, out *[]Failure) {
	*out = append(*out, Failure{
		FieldPath: path, Code: "type_mismatch", Severity: "blocking",
		Message:  fmt.Sprintf("expected %s but got %T", f.Type, actual),
		Expected: f.Type, Actual: actual,
	})
}

// StrictDecode uses encoding/json with DisallowUnknownFields so the Go 1.24
// standard library itself enforces the contract shape while decoding into a
// typed contract struct. The returned error is kept as evidence.
func StrictDecode(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.More() {
		return fmt.Errorf("unexpected trailing JSON value")
	}
	return nil
}

func joinPath(prefix, key string) string {
	if prefix == "" {
		return key
	}
	return prefix + "." + key
}

func fieldNames(fields []FieldSchema) []string {
	names := make([]string, 0, len(fields))
	for _, f := range fields {
		names = append(names, f.Name)
	}
	sort.Strings(names)
	return names
}

func fieldTypeLabel(f *FieldSchema) string {
	if f == nil {
		return "present"
	}
	if len(f.Enum) > 0 {
		return f.Type + " enum(" + strings.Join(f.Enum, "|") + ")"
	}
	return f.Type
}
