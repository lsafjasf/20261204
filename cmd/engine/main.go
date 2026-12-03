// Command engine runs the mock dependency plan with the parallel
// scheduler and serves verifiable subtask status pages.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"toolengine/internal/engine"
	"toolengine/internal/mock"
)

func main() {
	addr := flag.String("addr", ":8080", "status page listen address")
	concurrency := flag.Int("concurrency", 3, "max parallel tool executions")
	stateDir := flag.String("state-dir", "state", "directory for JSON state files")
	serve := flag.Bool("serve", false, "keep the status server up after the run")
	cancelTask := flag.String("cancel-task", "", "independently cancel this subtask mid-run")
	cancelAfter := flag.Duration("cancel-after", 120*time.Millisecond, "delay before the demo cancels")
	cancelAllAfter := flag.Duration("cancel-all-after", 0, "if >0, user-cancel the whole run after this delay")
	flag.Parse()

	store, err := engine.NewStateStore(*stateDir)
	if err != nil {
		log.Fatal(err)
	}
	exec := mock.NewExecutor()
	eng := engine.New(exec, store, *concurrency)
	plan := mock.Plan()

	srv := &http.Server{Addr: *addr, Handler: engine.StatusHandler(eng)}
	go func() {
		log.Printf("status pages on http://localhost%s/", *addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("status server: %v", err)
		}
	}()

	if *cancelTask != "" {
		time.AfterFunc(*cancelAfter, func() {
			log.Printf("independently canceling subtask %s", *cancelTask)
			eng.CancelTask(*cancelTask)
		})
	}
	if *cancelAllAfter > 0 {
		time.AfterFunc(*cancelAllAfter, func() {
			log.Printf("user cancel: propagating to all subtasks")
			eng.CancelAll()
		})
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sum, err := eng.Run(ctx, plan)
	if err != nil {
		log.Fatal(err)
	}
	out, _ := json.MarshalIndent(sum, "", "  ")
	fmt.Printf("run finished, merged summary:\n%s\n", out)
	fmt.Printf("JSON state files in %s/\n", store.Dir())

	if *serve {
		log.Print("serving status pages; Ctrl-C to exit")
		<-ctx.Done()
	}
	_ = srv.Shutdown(context.Background())
}
