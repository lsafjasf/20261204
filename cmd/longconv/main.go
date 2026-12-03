// Command longconv is the entry point for the conversation compression CLI.
// The reusable logic lives in internal/cli.
package main

import (
	"os"

	"github.com/lsafjasf/20261204/longconv/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
