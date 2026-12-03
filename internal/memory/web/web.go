// Package web embeds the server-rendered console pages. All pages are static
// assets served by the Go standard library; the pages drive every operation
// through the JSON HTTP API (the migration page is API-driven).
package web

import "embed"

// FS contains index.html (memory library) and migrate.html (migration console).
//
//go:embed index.html migrate.html
var FS embed.FS

// ReadFile returns the named embedded page.
func ReadFile(name string) ([]byte, error) {
	return FS.ReadFile(name)
}
