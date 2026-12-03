// Package app wires the CLI use case together: load the request and local
// mock registry, run the planner, render the JSON report and HTML budget
// page, atomically write the snapshot and over-limit source back to the
// input JSON, and print the Chinese text summary.
package app

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"contextbudget/internal/atomicfile"
	"contextbudget/internal/mockresp"
	"contextbudget/internal/model"
	"contextbudget/internal/planner"
	"contextbudget/internal/report"
)

// Run executes one budget-gate invocation. It returns the process exit code:
// 0 for a ready request, 2 for an expected hard/budget stop, 1 for a fatal
// I/O or decoding error.
func Run(inputPath, mockPath, reportDir string, stdout, stderr io.Writer) int {
	inputAbs, err := filepath.Abs(inputPath)
	if err != nil {
		fmt.Fprintf(stderr, "budget: resolve input path: %v\n", err)
		return 1
	}
	reportAbs, err := filepath.Abs(reportDir)
	if err != nil {
		fmt.Fprintf(stderr, "budget: resolve report dir: %v\n", err)
		return 1
	}
	if err := os.MkdirAll(reportAbs, 0o755); err != nil {
		fmt.Fprintf(stderr, "budget: create report dir: %v\n", err)
		return 1
	}

	rawInput, err := os.ReadFile(inputAbs)
	if err != nil {
		fmt.Fprintf(stderr, "budget: read input JSON: %v\n", err)
		return 1
	}
	var req model.Request
	if err := json.Unmarshal(rawInput, &req); err != nil {
		fmt.Fprintf(stderr, "budget: decode input JSON: %v\n", err)
		return 1
	}

	mockFile, err := mockresp.Load(mockPath)
	if err != nil {
		fmt.Fprintf(stderr, "budget: %v\n", err)
		return 1
	}

	reportJSONPath := filepath.Join(reportAbs, "budget-report.json")
	budgetPagePath := filepath.Join(reportAbs, "budget.html")
	artifacts := planner.Artifacts{
		InputJSON:     inputAbs,
		WritebackJSON: inputAbs,
		ReportJSON:    reportJSONPath,
		BudgetPage:    budgetPagePath,
		MockFile:      mockFile.Path(),
	}

	outcome := planner.Build(&req, mockFile, artifacts)
	r := outcome.Report

	if err := report.WriteJSON(reportJSONPath, r); err != nil {
		fmt.Fprintf(stderr, "budget: write report JSON: %v\n", err)
		return 1
	}
	if err := report.WriteHTML(budgetPagePath, r); err != nil {
		fmt.Fprintf(stderr, "budget: write budget page: %v\n", err)
		return 1
	}

	// Write the compression snapshot and over-limit source back to the input
	// JSON while preserving every other field. Decoding into a generic map and
	// re-marshalling yields sorted keys and the standard HTML escaping used
	// by the audit artifacts; the snapshot/report DTOs keep their declared
	// field order. The write is atomic (temp file + rename).
	var document map[string]any
	if err := json.Unmarshal(rawInput, &document); err != nil {
		fmt.Fprintf(stderr, "budget: decode input JSON for writeback: %v\n", err)
		return 1
	}
	document["budget_status"] = r.Status
	document["compression_snapshot"] = r.Compression
	document["overlimit_source"] = r.OverlimitSource
	writeback, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "budget: marshal writeback JSON: %v\n", err)
		return 1
	}
	if err := atomicfile.Write(inputAbs, writeback, 0o644); err != nil {
		fmt.Fprintf(stderr, "budget: write back input JSON: %v\n", err)
		return 1
	}

	WriteSummary(stdout, outcome)
	return outcome.ExitCode
}
