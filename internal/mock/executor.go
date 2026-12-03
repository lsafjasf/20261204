// Package mock provides local, in-process stand-ins for node implementations
// and for the production system that would publish workflow upgrades.
package mock

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"wfupgrade/internal/types"
)

// NodeResult is the outcome of executing one mock node.
type NodeResult struct {
	Output map[string]any
	Error  error
}

// Executor runs node types entirely in-process. No external services are used.
type Executor struct{}

// NewExecutor builds the mock node executor.
func NewExecutor() *Executor {
	return &Executor{}
}

// Execute simulates one node using the definition version bound to the
// instance. Running instances therefore keep old node behavior until they
// finish, even after a newer definition has been published.
func (Executor) Execute(ctx context.Context, node types.Node, input map[string]any) NodeResult {
	// Simulate work while honoring cancellation/timeout from the orchestrator.
	select {
	case <-time.After(120 * time.Millisecond):
	case <-ctx.Done():
		return NodeResult{Error: ctx.Err()}
	}

	switch node.Type {
	case "http.call":
		return NodeResult{Output: map[string]any{
			"endpoint": node.Config["url"],
			"method":   stringValue(node.Config, "method", "GET"),
			"status":   200,
			"mock":     true,
		}}
	case "data.transform":
		return NodeResult{Output: map[string]any{
			"script":  node.Config["script"],
			"records": input["recordCount"],
			"mock":    true,
		}}
	case "notify":
		return NodeResult{Output: map[string]any{
			"channel":  node.Config["channel"],
			"template": node.Config["template"],
			"sent":     true,
			"mock":     true,
		}}
	case "approval":
		return NodeResult{Output: map[string]any{
			"approver": node.Config["approver"],
			"level":    node.Config["level"],
			"approved": true,
			"mock":     true,
		}}
	case "gateway":
		return NodeResult{Output: map[string]any{
			"condition": node.Config["condition"],
			"branch":    "default",
			"mock":      true,
		}}
	default:
		return NodeResult{Error: fmt.Errorf("mock executor: unknown node type %q", node.Type)}
	}
}

func stringValue(config map[string]any, key, fallback string) string {
	if value, ok := config[key].(string); ok && value != "" {
		return value
	}
	return fallback
}

// IntValue is a small helper shared by tests and seed code.
func IntValue(config map[string]any, key string) int {
	switch value := config[key].(type) {
	case int:
		return value
	case float64:
		return int(value)
	case string:
		parsed, _ := strconv.Atoi(value)
		return parsed
	default:
		return 0
	}
}
