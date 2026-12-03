// Package main is the repository-root entry point so `go run .` and
// `go build .` work from the repository root. The CLI logic lives in
// internal/cli; cmd/longconv is the conventional command location.
package main

import (
	"os"

	"github.com/lsafjasf/20261204/longconv/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
