// Command budget runs the three-tier context budget gate: it estimates and
// re-estimates tokens for the locked / goal / history layers, applies the
// deterministic Go-standard-library compression, enforces the non-deletable
// hard-constraint floor, writes the compression snapshot and over-limit
// source back to the input JSON, and renders budget-report.json and
// budget.html. Exit code 0 means the request fits and was dispatched to the
// local mock; exit code 2 means a hard/budget stop; exit code 1 is a fatal
// usage or I/O error.
package main

import (
	"flag"
	"os"

	"contextbudget/internal/app"
)

func main() {
	inputPath := flag.String("input", "", "path to request JSON")
	mockPath := flag.String("mock", "mock/constraint_responses.json", "path to local mock responses")
	reportDir := flag.String("report-dir", "", "directory for budget-report.json and budget.html")
	flag.Parse()

	if *inputPath == "" || *reportDir == "" {
		flag.Usage()
		os.Exit(1)
	}
	os.Exit(app.Run(*inputPath, *mockPath, *reportDir, os.Stdout, os.Stderr))
}
