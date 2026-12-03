package registry

import "testing"

func TestSchemaValidate(t *testing.T) {
	s := Schema{
		Type:     "object",
		Required: []string{"city"},
		Properties: map[string]Schema{
			"city": {Type: "string"},
			"days": {Type: "integer"},
		},
	}
	cases := []struct {
		name    string
		value   any
		wantErr bool
	}{
		{"合法", map[string]any{"city": "上海", "days": float64(3)}, false},
		{"缺必填", map[string]any{}, true},
		{"类型错误", map[string]any{"city": 1.0}, true},
		{"非整数", map[string]any{"city": "x", "days": 1.5}, true},
		{"顶层类型错误", "上海", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := s.Validate(c.value)
			if (err != nil) != c.wantErr {
				t.Fatalf("Validate(%v) err=%v, wantErr=%v", c.value, err, c.wantErr)
			}
		})
	}
}

func TestCompatible(t *testing.T) {
	versions := []string{"1.0", "1.1", "2.0.3"}
	cases := []struct {
		agent string
		want  bool
	}{
		{"1.0.0", true},
		{"1.1.9", true},
		{"2.0.3", true},
		{"2.0.4", false},
		{"3.0.0", false},
		{"bad", false},
	}
	for _, c := range cases {
		if got := Compatible(versions, c.agent); got != c.want {
			t.Errorf("Compatible(%v, %q) = %v, want %v", versions, c.agent, got, c.want)
		}
	}
}
