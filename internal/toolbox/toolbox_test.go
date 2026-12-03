package toolbox

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCalculator(t *testing.T) {
	output, err := Execute("calculator", json.RawMessage(`{"expression":"18 * (7 + 3)"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, `"result":180`) {
		t.Fatalf("calculator output = %s", output)
	}
}

func TestCalculatorRejectsCodeAndDivisionByZero(t *testing.T) {
	if _, err := Execute("calculator", json.RawMessage(`{"expression":"println(1)"}`)); err == nil {
		t.Fatal("expected non-arithmetic expression to fail")
	}
	if _, err := Execute("calculator", json.RawMessage(`{"expression":"1 / 0"}`)); err == nil {
		t.Fatal("expected division by zero to fail")
	}
}

func TestWordCount(t *testing.T) {
	output, err := Execute("word_count", json.RawMessage(`{"text":"hello local mock"}`))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]int
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatal(err)
	}
	if result["words"] != 3 || result["characters"] != 14 {
		t.Fatalf("word count = %+v", result)
	}
}
