package knowledge

import "testing"

func TestInReplacementChain(t *testing.T) {
	c := buildTestCatalog()
	v3 := c.ByID("v3")
	cases := []struct {
		target string
		want   bool
	}{
		{"v2", true},  // v3 直接替换 v2
		{"v1", true},  // 传递替换 v1
		{"v3", false}, // 不包含自身
		{"nope", false},
	}
	for _, tc := range cases {
		if got := InReplacementChain(c, v3, tc.target); got != tc.want {
			t.Errorf("InReplacementChain(v3, %s) = %v, want %v", tc.target, got, tc.want)
		}
	}
}
