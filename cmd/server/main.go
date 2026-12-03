// Command server runs the long-task executor HTTP API backed by JSON files.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"longtask/internal/httpapi"
	"longtask/internal/lease"
	"longtask/internal/store"
	"longtask/internal/task"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dataDir := flag.String("data", "./data", "JSON backend directory")
	flag.Parse()

	st, err := store.Open(*dataDir)
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()

	lm := lease.NewManager(st)
	ts := task.NewService(st, lm)
	srv := &httpapi.Server{Tasks: ts, Leases: lm}

	server := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("long-task API listening on %s (data=%s)", *addr, *dataDir)
	log.Fatal(server.ListenAndServe())
}
