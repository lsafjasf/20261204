package server

import "errors"

var (
	errInvalidCandidate = errors.New("candidate requires a version and at least one config")
	errInvalidLocale    = errors.New("locale is required")
)
