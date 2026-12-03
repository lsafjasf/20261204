package capability

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	defaultMaxOutputTokens = 512
	tokenReserve           = 32
)

func ValidateRequest(req Request) error {
	if req.ContextLength < 0 {
		return fmt.Errorf("context_length must not be negative")
	}
	if req.MaxOutputTokens < 0 {
		return fmt.Errorf("max_output_tokens must not be negative")
	}
	for _, value := range req.RequiredCapabilities {
		trimmed := Capability(strings.TrimSpace(string(value)))
		if !ValidCapability(trimmed) {
			return fmt.Errorf("unknown required capability %q", value)
		}
	}
	for index, image := range req.Images {
		if image.Width < 0 || image.Height < 0 || image.Bytes < 0 {
			return fmt.Errorf("image %d has negative metadata", index+1)
		}
	}
	return nil
}

func inferRequested(req Request) []Capability {
	set := make(map[Capability]struct{}, len(req.RequiredCapabilities)+5)
	for _, value := range req.RequiredCapabilities {
		value = Capability(strings.TrimSpace(string(value)))
		if ValidCapability(value) {
			set[value] = struct{}{}
		}
	}
	if len(req.Tools) > 0 {
		set[ToolCalling] = struct{}{}
	}
	if req.Stream {
		set[Streaming] = struct{}{}
	}
	if req.ResponseFormat != nil && req.ResponseFormat.Type != "" {
		set[StructuredJSON] = struct{}{}
	}
	if len(req.Images) > 0 {
		set[Multimodal] = struct{}{}
	}
	if req.ContextLength > 0 {
		set[ContextLength] = struct{}{}
	}

	result := make([]Capability, 0, len(set))
	for _, value := range orderedCapabilities {
		if _, ok := set[value]; ok {
			result = append(result, value)
		}
	}
	return result
}

func Negotiate(registry *Registry, req Request) (Plan, error) {
	models, revision, _ := registry.Snapshot()
	if len(models) == 0 {
		return Plan{}, fmt.Errorf("capability registry is empty")
	}

	requested := inferRequested(req)
	model, selection, err := selectModel(models, req.ModelID, requested, req.ContextLength)
	if err != nil {
		return Plan{}, err
	}
	plan := negotiateModel(model, req, requested, revision, selection)
	plan.Alternatives = alternativesFor(models, model.ID, requested, req.ContextLength)
	return plan, nil
}

func selectModel(models []Model, requestedID string, requested []Capability, requestedContext int) (Model, string, error) {
	if requestedID != "" {
		for _, model := range models {
			if model.ID == requestedID {
				return model, "显式指定的模型，按声明能力协商", nil
			}
		}
		return Model{}, "", fmt.Errorf("%w: %s", ErrUnknownModel, requestedID)
	}

	sort.SliceStable(models, func(i, j int) bool {
		leftMet, leftMissing := capabilityScore(models[i].Capabilities, requested, requestedContext)
		rightMet, rightMissing := capabilityScore(models[j].Capabilities, requested, requestedContext)
		if leftMet != rightMet {
			return leftMet > rightMet
		}
		if leftMissing != rightMissing {
			return leftMissing < rightMissing
		}
		if models[i].Capabilities.ContextLength != models[j].Capabilities.ContextLength {
			return models[i].Capabilities.ContextLength > models[j].Capabilities.ContextLength
		}
		return models[i].ID < models[j].ID
	})
	return models[0], "自动路由：优先公共能力覆盖面，其次上下文长度", nil
}

func capabilityScore(caps Capabilities, requested []Capability, requestedContext int) (int, int) {
	met, missing := 0, 0
	for _, value := range requested {
		ok := caps.Supports(value)
		if value == ContextLength {
			ok = caps.ContextLength > 0 && (requestedContext <= 0 || caps.ContextLength >= requestedContext)
		}
		if ok {
			met++
		} else {
			missing++
		}
	}
	return met, missing
}

func negotiateModel(model Model, req Request, requested []Capability, revision int64, selection string) Plan {
	missing := make([]Capability, 0)
	negotiated := make([]Capability, 0, len(requested)+1)
	requestedContext := req.ContextLength
	negotiatedContext := model.Capabilities.ContextLength
	if requestedContext > 0 && requestedContext < negotiatedContext {
		negotiatedContext = requestedContext
	}

	for _, value := range requested {
		if value == ContextLength {
			if requestedContext > 0 && requestedContext > model.Capabilities.ContextLength {
				missing = append(missing, value)
			} else {
				negotiated = append(negotiated, value)
			}
			continue
		}
		if model.Capabilities.Supports(value) {
			negotiated = append(negotiated, value)
		} else {
			missing = append(missing, value)
		}
	}
	if requestedContext == 0 && model.Capabilities.ContextLength > 0 {
		negotiated = append(negotiated, ContextLength)
	}

	payload := sanitizePayload(req, model, negotiatedContext, missing)
	if payload.Truncated && !hasCapability(missing, ContextLength) {
		missing = append(missing, ContextLength)
		sort.Slice(missing, func(i, j int) bool { return capabilityIndex(missing[i]) < capabilityIndex(missing[j]) })
		if !hasCapability(requested, ContextLength) {
			requested = append(requested, ContextLength)
		}
		negotiated = removeCapability(negotiated, ContextLength)
	}
	panel := buildPanel(req, model, requested, missing)
	chain := buildChain(model, req, requested, missing, payload)
	warnings := buildWarnings(missing, payload)
	requestID := req.RequestID
	if requestID == "" {
		requestID = "req_" + randomID(8)
	}

	return Plan{
		ID:                     "plan_" + randomID(12),
		RequestID:              requestID,
		CreatedAt:              time.Now().UTC(),
		RegistryRevision:       revision,
		Model:                  model,
		Selection:              selection,
		RequestedCapabilities:  requested,
		NegotiatedCapabilities: negotiated,
		MissingCapabilities:    missing,
		NegotiatedContext:      negotiatedContext,
		RequestedContext:       requestedContext,
		Payload:                payload,
		DegradationChain:       chain,
		CapabilityPanel:        panel,
		Warnings:               warnings,
	}
}

func capabilityIndex(value Capability) int {
	for index, candidate := range orderedCapabilities {
		if candidate == value {
			return index
		}
	}
	return len(orderedCapabilities)
}

func removeCapability(items []Capability, value Capability) []Capability {
	result := make([]Capability, 0, len(items))
	for _, item := range items {
		if item != value {
			result = append(result, item)
		}
	}
	return result
}

func randomID(length int) string {
	raw := make([]byte, (length+1)/2)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw)[:length]
}
