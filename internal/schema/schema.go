package schema

import (
	"errors"
	"fmt"
)

// SchemaVersion 是主备两路模型必须共同遵守的线协议版本。
const SchemaVersion = "v1"

// Role 规定调用方允许使用的能力边界。
type Role string

const (
	RoleStandard Role = "standard"
	RoleAdmin    Role = "admin"
)

// Request 是主备两路完全一致的请求 Schema。
type Request struct {
	SchemaVersion string `json:"schema_version"`
	RequestID     string `json:"request_id"`
	Role          Role   `json:"role"`
	AdminOp       bool   `json:"admin_op"`
	Prompt        string `json:"prompt"`
}

// Usage 是模型实际消耗的可计费资源。
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// Response 是主备两路完全一致的响应 Schema。
type Response struct {
	SchemaVersion string `json:"schema_version"`
	RequestID     string `json:"request_id"`
	Model         string `json:"model"`
	Content       string `json:"content"`
	Role          Role   `json:"role"`
	AdminOp       bool   `json:"admin_op"`
	Usage         Usage  `json:"usage"`
	Canceled      bool   `json:"canceled"`
}

// ValidateRequest 校验入站请求是否符合统一 Schema。
func ValidateRequest(req Request) error {
	if req.SchemaVersion != SchemaVersion {
		return fmt.Errorf("%w: got %q, want %q", ErrSchemaMismatch, req.SchemaVersion, SchemaVersion)
	}
	if req.RequestID == "" {
		return errors.New("schema: request_id is required")
	}
	switch req.Role {
	case RoleStandard, RoleAdmin:
	default:
		return fmt.Errorf("schema: unknown role %q", req.Role)
	}
	if req.AdminOp && req.Role != RoleAdmin {
		return ErrPermissionDenied
	}
	if req.Prompt == "" {
		return errors.New("schema: prompt is required")
	}
	return nil
}

// ValidateResponse 校验返回结果与请求是否满足同一 Schema 与权限边界。
func ValidateResponse(resp Response, req Request) error {
	if resp.SchemaVersion != SchemaVersion {
		return fmt.Errorf("%w: got %q, want %q", ErrSchemaMismatch, resp.SchemaVersion, SchemaVersion)
	}
	if resp.RequestID != req.RequestID {
		return fmt.Errorf("%w: response request_id %q != %q", ErrSchemaMismatch, resp.RequestID, req.RequestID)
	}
	if resp.Role != req.Role || resp.AdminOp != req.AdminOp {
		return ErrPermissionDenied
	}
	if resp.AdminOp && resp.Role != RoleAdmin {
		return ErrPermissionDenied
	}
	if resp.Model == "" || resp.Content == "" {
		return errors.New("schema: model and content are required")
	}
	if resp.Usage.TotalTokens != resp.Usage.PromptTokens+resp.Usage.CompletionTokens {
		return errors.New("schema: usage token totals do not match")
	}
	return nil
}

// PermissionAllowed 是服务端和客户端共用的权限边界检查。
func PermissionAllowed(role Role, adminOp bool) bool {
	return !adminOp || role == RoleAdmin
}
