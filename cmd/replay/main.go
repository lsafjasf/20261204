package main

import (
	"fmt"
	"os"

	"normgate/internal/replay"
	"normgate/internal/samples"
)

func main() {
	manifest, err := samples.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "load samples: %v\n", err)
		os.Exit(2)
	}
	report := replay.Run(manifest)
	output, err := replay.MarshalReport(report)
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal report: %v\n", err)
		os.Exit(2)
	}
	fmt.Println(string(output))
	if report.Failed > 0 {
		fmt.Fprintf(os.Stderr, "replay failed: %d/%d cases did not match fixed expectations\n", report.Failed, report.Total)
		os.Exit(1)
	}
	fmt.Printf("replay passed: %d/%d cases match fixed expectations\n", report.Passed, report.Total)
}
