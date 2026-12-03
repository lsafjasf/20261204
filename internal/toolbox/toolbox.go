package toolbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"unicode"

	"capabilityrouter/internal/capability"
)

func Definitions() []capability.Tool {
	return []capability.Tool{
		{
			Type: "function",
			Function: capability.ToolFunction{
				Name:        "calculator",
				Description: "计算提示词中出现的算术表达式，支持括号和 + - * / %。",
				Parameters: json.RawMessage(`{
					"type":"object",
					"properties":{"expression":{"type":"string","description":"算术表达式"}},
					"required":["expression"]
				}`),
			},
		},
		{
			Type: "function",
			Function: capability.ToolFunction{
				Name:        "word_count",
				Description: "统计文本的字符数与以空白分隔的词数。",
				Parameters: json.RawMessage(`{
					"type":"object",
					"properties":{"text":{"type":"string"}},
					"required":["text"]
				}`),
			},
		},
		{
			Type: "function",
			Function: capability.ToolFunction{
				Name:        "echo",
				Description: "原样返回输入文本，用于工具链路自检。",
				Parameters: json.RawMessage(`{
					"type":"object",
					"properties":{"text":{"type":"string"}},
					"required":["text"]
				}`),
			},
		},
	}
}

func Execute(name string, arguments json.RawMessage) (string, error) {
	switch name {
	case "calculator":
		return calculator(arguments)
	case "word_count":
		return wordCount(arguments)
	case "echo":
		return echo(arguments)
	default:
		return "", fmt.Errorf("unknown local tool %q", name)
	}
}

func calculator(arguments json.RawMessage) (string, error) {
	var args struct {
		Expression string `json:"expression"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return "", fmt.Errorf("invalid calculator arguments: %w", err)
	}
	expression := strings.TrimSpace(args.Expression)
	if expression == "" {
		return "", errors.New("calculator expression is empty")
	}
	if len(expression) > 200 {
		return "", errors.New("calculator expression is too long")
	}
	node, err := parser.ParseExpr(expression)
	if err != nil {
		return "", fmt.Errorf("parse expression: %w", err)
	}
	value, err := eval(node)
	if err != nil {
		return "", err
	}
	output, _ := json.Marshal(map[string]any{
		"expression": expression,
		"result":     value,
	})
	return string(output), nil
}

func eval(node ast.Expr) (float64, error) {
	switch value := node.(type) {
	case *ast.ParenExpr:
		return eval(value.X)
	case *ast.BasicLit:
		if value.Kind != token.INT && value.Kind != token.FLOAT {
			return 0, errors.New("only numeric literals are allowed")
		}
		number, err := strconv.ParseFloat(value.Value, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid number %q", value.Value)
		}
		return number, nil
	case *ast.UnaryExpr:
		number, err := eval(value.X)
		if err != nil {
			return 0, err
		}
		if value.Op == token.SUB {
			return -number, nil
		}
		if value.Op == token.ADD {
			return number, nil
		}
		return 0, fmt.Errorf("unsupported unary operator %s", value.Op)
	case *ast.BinaryExpr:
		left, err := eval(value.X)
		if err != nil {
			return 0, err
		}
		right, err := eval(value.Y)
		if err != nil {
			return 0, err
		}
		switch value.Op {
		case token.ADD:
			return left + right, nil
		case token.SUB:
			return left - right, nil
		case token.MUL:
			return left * right, nil
		case token.QUO:
			if right == 0 {
				return 0, errors.New("division by zero")
			}
			return left / right, nil
		case token.REM:
			if right == 0 {
				return 0, errors.New("remainder by zero")
			}
			return float64(int64(left) % int64(right)), nil
		default:
			return 0, fmt.Errorf("unsupported operator %s", value.Op)
		}
	default:
		return 0, fmt.Errorf("unsupported expression node %T", node)
	}
}

func wordCount(arguments json.RawMessage) (string, error) {
	var args struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return "", fmt.Errorf("invalid word_count arguments: %w", err)
	}
	characters := 0
	for _, value := range args.Text {
		if !unicode.IsSpace(value) {
			characters++
		}
	}
	output, _ := json.Marshal(map[string]int{
		"characters": characters,
		"words":      len(strings.Fields(args.Text)),
	})
	return string(output), nil
}

func echo(arguments json.RawMessage) (string, error) {
	var args struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return "", fmt.Errorf("invalid echo arguments: %w", err)
	}
	return args.Text, nil
}
