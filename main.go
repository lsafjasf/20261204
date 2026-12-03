package main

import (
	"log"
	"os"

	"capabilityrouter/internal/launcher"
)

func main() {
	if err := launcher.Run(os.Args[1:]); err != nil {
		log.Printf("capability router: %v", err)
		os.Exit(1)
	}
}
