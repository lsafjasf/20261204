package schema

import "errors"

var (
	// ErrSchemaMismatch 表示响应不满足统一 Schema。
	ErrSchemaMismatch = errors.New("schema: schema mismatch")
	// ErrPermissionDenied 表示响应或请求越过权限边界。
	ErrPermissionDenied = errors.New("schema: permission denied")
)
