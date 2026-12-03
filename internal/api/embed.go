package api

import _ "embed"

// PageHTML is the embedded migration console single page. It is served by
// the HTTP API at GET / and loads all data from /api/* endpoints.
//
//go:embed page.html
var PageHTML []byte
