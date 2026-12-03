// Package negotiate 实现智能体调用工具前的能力协商。
package negotiate

import (
	"fmt"

	"toolregistry/internal/registry"
)

// CapabilityRequest 是智能体发起的能力协商请求。
type CapabilityRequest struct {
	Tool         string   `json:"tool"`
	AgentVersion string   `json:"agentVersion"`
	Scopes       []string `json:"scopes"`
}

// CapabilityResponse 是协商结果：版本是否兼容、权限是否齐备，
// 并回带工具的参数/返回 Schema 供调用方编排。
type CapabilityResponse struct {
	Tool          string          `json:"tool"`
	ToolVersion   string          `json:"toolVersion"`
	Compatible    bool            `json:"compatible"`
	GrantedScopes []string        `json:"grantedScopes"`
	MissingScopes []string        `json:"missingScopes,omitempty"`
	ParamSchema   registry.Schema `json:"paramSchema"`
	ResultSchema  registry.Schema `json:"resultSchema"`
	Reason        string          `json:"reason,omitempty"`
}

// Prober 抽象能力探测来源，生产环境可接远程，本地由 mock 模拟。
type Prober interface {
	Probe(tool string) (registry.ToolDescriptor, error)
}

// Negotiate 先探测工具能力，再校验版本兼容与权限范围。
func Negotiate(prober Prober, req CapabilityRequest) CapabilityResponse {
	desc, err := prober.Probe(req.Tool)
	if err != nil {
		return CapabilityResponse{
			Tool:       req.Tool,
			Compatible: false,
			Reason:     fmt.Sprintf("能力探测失败: %v", err),
		}
	}
	resp := CapabilityResponse{
		Tool:         desc.Name,
		ToolVersion:  desc.Version,
		ParamSchema:  desc.ParamSchema,
		ResultSchema: desc.ResultSchema,
	}
	if !registry.Compatible(desc.CompatibleVersions, req.AgentVersion) {
		resp.Compatible = false
		resp.Reason = fmt.Sprintf("智能体版本 %s 不在工具 %s 的兼容版本 %v 内",
			req.AgentVersion, desc.Name, desc.CompatibleVersions)
		return resp
	}
	available := make(map[string]bool, len(desc.Scopes))
	for _, s := range desc.Scopes {
		available[s] = true
	}
	for _, s := range req.Scopes {
		if available[s] {
			resp.GrantedScopes = append(resp.GrantedScopes, s)
		} else {
			resp.MissingScopes = append(resp.MissingScopes, s)
		}
	}
	if len(resp.MissingScopes) > 0 {
		resp.Compatible = false
		resp.Reason = fmt.Sprintf("缺少权限范围: %v", resp.MissingScopes)
		return resp
	}
	resp.Compatible = true
	return resp
}
