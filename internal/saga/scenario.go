package saga

import "fmt"

// BuildOrderScenario wires an e-commerce order flow into the mock runtime
// and returns its planned steps. The last tool is set up to fail so the
// compensation path is exercised deterministically.
func BuildOrderScenario(rt *MockRuntime, orderID string) ([]Step, error) {
	noop := func(map[string]any) error { return nil }

	tools := []string{
		"reserve_inventory", "charge_payment", "send_email",
		"create_waybill", "dispatch_shipper", "notify_carrier",
		"release_inventory", "refund_payment", "cancel_waybill",
	}
	for _, tool := range tools {
		rt.Register(tool, noop)
	}
	// Simulate the carrier platform rejecting the final notification.
	rt.FailNext("notify_carrier", "carrier gateway 503: notification rejected")

	specs := []struct {
		id, tool, desc, comp string
		rev                  Reversibility
	}{
		{"step-1", "reserve_inventory", "锁定库存", "release_inventory", Reversible},
		{"step-2", "charge_payment", "扣减支付", "refund_payment", Reversible},
		{"step-3", "send_email", "发送确认邮件", "", Irreversible},
		{"step-4", "create_waybill", "生成运单", "cancel_waybill", Reversible},
		{"step-5", "dispatch_shipper", "交付承运商发货", "", Irreversible},
		{"step-6", "notify_carrier", "通知承运商揽收", "", Reversible},
	}

	steps := make([]Step, 0, len(specs))
	for _, sp := range specs {
		key, err := NewIdempotencyKey("fwd")
		if err != nil {
			return nil, err
		}
		steps = append(steps, Step{
			ID: sp.id, Tool: sp.tool, Description: sp.desc,
			Args:           map[string]any{"orderId": orderID},
			IdempotencyKey: key,
			Reversibility:  sp.rev,
			CompensateTool: sp.comp,
		})
	}
	return steps, nil
}

// PrintSideEffects renders the mock side-effect journal for the CLI demo.
func PrintSideEffects(effects []Effect) string {
	out := ""
	for _, e := range effects {
		tag := "EFFECT"
		if e.Duplicate {
			tag = "DUP-SKIP"
		}
		out += fmt.Sprintf("  #%d %-9s tool=%-18s key=%s\n", e.Seq, tag, e.Tool, e.Key)
	}
	return out
}
