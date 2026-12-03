// Package domain defines the core types and sentinel errors for the
// cross-session handover package flow. It depends only on the Go standard
// library.
package domain

import "errors"

// Sentinel errors shared by the handover service and the HTTP layer.
var (
	// ErrNotFound means the referenced session, package or record does not exist.
	ErrNotFound = errors.New("entity not found")
	// ErrInvalidArgument means a request payload or state transition was invalid.
	ErrInvalidArgument = errors.New("invalid argument")
	// ErrPermissionDenied means an actor lacks the scope required for an action.
	ErrPermissionDenied = errors.New("permission denied")
	// ErrSessionReadOnly means the source session has been sealed into a
	// handover package and can no longer accept mutations.
	ErrSessionReadOnly = errors.New("source session is read-only after handover")
	// ErrPackageNotSealed means a package is still a draft and cannot be
	// confirmed or restored.
	ErrPackageNotSealed = errors.New("handover package is not sealed")
	// ErrConfirmationRequired means the receiver has not explicitly
	// re-confirmed the handover yet.
	ErrConfirmationRequired = errors.New("receiver re-confirmation required before restore")
	// ErrVersionReconfirmRequired means model/tool versions differ and the
	// receiver must explicitly acknowledge the differences.
	ErrVersionReconfirmRequired = errors.New("model or tool version changed; re-confirmation required")
	// ErrVersionDrift means the environment changed again after the receiver's
	// last confirmation, so a fresh re-confirmation is required.
	ErrVersionDrift = errors.New("model or tool version drifted after confirmation; re-confirm required")
	// ErrPackageRestored means the package was already restored into a new
	// session and cannot be restored again.
	ErrPackageRestored = errors.New("handover package already restored")
)
