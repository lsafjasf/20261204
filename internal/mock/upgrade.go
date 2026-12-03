package mock

import (
	"time"

	"wfupgrade/internal/types"
)

const WorkflowID = "order-fulfillment"

// SeedV1 returns the initial mocked workflow definition.
func SeedV1(now time.Time) types.Definition {
	return types.Definition{
		ID:        WorkflowID,
		Version:   1,
		Name:      "Order Fulfillment",
		CreatedAt: now,
		Nodes: []types.Node{
			{
				ID:   "validate-order",
				Type: "data.transform",
				Name: "Validate Order",
				Config: map[string]any{
					"script": "validate_v1",
					"strict": false,
				},
			},
			{
				ID:   "call-inventory",
				Type: "http.call",
				Name: "Reserve Inventory",
				Config: map[string]any{
					"url":     "https://inventory.local/reserve",
					"method":  "POST",
					"retries": 2,
				},
			},
			{
				ID:   "manual-review",
				Type: "approval",
				Name: "Risk Review",
				Config: map[string]any{
					"approver": "risk-team",
					"level":    "L1",
				},
			},
			{
				ID:   "legacy-archive",
				Type: "data.transform",
				Name: "Archive To Legacy DB",
				Config: map[string]any{
					"script":    "legacy_archive",
					"retention": 30,
				},
			},
			{
				ID:   "send-confirmation",
				Type: "notify",
				Name: "Send Confirmation",
				Config: map[string]any{
					"channel":  "email",
					"template": "order_confirmed_v1",
				},
			},
		},
	}
}

// GenerateV2 mocks an upstream upgrade containing every change category:
//   - added:    fraud-check
//   - removed:  legacy-archive (the legacy system was decommissioned)
//   - semantic: validate-order, call-inventory, manual-review (config changes)
//   - cosmetic: send-confirmation (display rename only, config untouched)
func GenerateV2(base types.Definition, now time.Time) types.Definition {
	return types.Definition{
		ID:          base.ID,
		Version:     base.Version + 1,
		Name:        base.Name,
		CreatedAt:   now,
		Description: "Mock upgrade: fraud check added, legacy archive removed",
		Nodes: []types.Node{
			{
				ID:   "validate-order",
				Type: "data.transform",
				Name: "Validate Order",
				Config: map[string]any{
					"script": "validate_v2",
					"strict": true,
				},
			},
			{
				ID:   "call-inventory",
				Type: "http.call",
				Name: "Reserve Inventory",
				Config: map[string]any{
					"url":     "https://inventory.local/reserve",
					"method":  "POST",
					"retries": 4,
				},
			},
			{
				ID:   "fraud-check",
				Type: "gateway",
				Name: "AI Fraud Screening",
				Config: map[string]any{
					"condition": "riskScore < 80",
				},
			},
			{
				ID:   "manual-review",
				Type: "approval",
				Name: "Risk Review",
				Config: map[string]any{
					"approver": "risk-team",
					"level":    "L2",
				},
			},
			{
				ID:   "send-confirmation",
				Type: "notify",
				Name: "Send Customer Confirmation",
				Config: map[string]any{
					"channel":  "email",
					"template": "order_confirmed_v1",
				},
			},
		},
	}
}
