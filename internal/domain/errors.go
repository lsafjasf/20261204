package domain

import "errors"

// Sentinel errors shared across the control service and HTTP layer.
var (
	// ErrNotFound means the referenced session or entity does not exist.
	ErrNotFound = errors.New("entity not found")
	// ErrHumanInControl means the model attempted a side effect while a
	// human operator holds control.
	ErrHumanInControl = errors.New("human operator is in control; model side effects are blocked")
	// ErrModelInControl means the human attempted a console-only action
	// while control still belongs to the model.
	ErrModelInControl = errors.New("model is in control; take over before console action")
	// ErrNotPending means the approval step is no longer awaiting a decision.
	ErrNotPending = errors.New("approval step is not pending")
	// ErrPermissionDenied means the principal lacks the required permission.
	ErrPermissionDenied = errors.New("permission denied")
	// ErrRevalidationFailed means state/permission re-validation rejected
	// the return of control to the model.
	ErrRevalidationFailed = errors.New("re-validation failed; control remains with human")
	// ErrInvalidArgument means the request payload was malformed.
	ErrInvalidArgument = errors.New("invalid argument")
)
