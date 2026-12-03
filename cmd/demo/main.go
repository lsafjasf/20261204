// Command demo runs the subscriber against the local mock source and serves
// the subscription status page. The scenario includes out-of-order events,
// duplicate redelivery, a v2 message that the v1 handler must reject, and a
// simulated disconnect followed by cursor-based recovery.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"eventsub/internal/api"
	"eventsub/internal/event"
	"eventsub/internal/mocksource"
	"eventsub/internal/registry"
	"eventsub/internal/store"
	"eventsub/internal/subscriber"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dataDir := flag.String("data", "data", "directory for cursor/dedup/rejected JSON files")
	flag.Parse()

	logger := log.New(os.Stdout, "eventsub: ", log.LstdFlags|log.Lmsgprefix)

	events := buildEventLog()
	st, err := store.New(*dataDir)
	must(err, "open store")

	// A fresh subscription exercises the full script (reorder, duplicate,
	// forced disconnect). A restarted process already has an archived cursor,
	// so it only needs ordered replay from that cursor: reusing the script
	// would reset script state and disconnect again before any event is due.
	source := mocksource.New(events, buildScript(st))

	reg := registry.New()
	must(reg.Register(v1Handler{}), "register v1 handler")
	// Only v1 is registered on purpose: the v2 event must be dead-lettered
	// because the old handler cannot consume the incompatible schema.

	sub, err := subscriber.New(source, reg, st, logger)
	must(err, "create subscriber")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		if err := sub.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Printf("subscriber stopped with error: %v", err)
			stop()
		}
	}()

	server := &http.Server{
		Addr:              *addr,
		Handler:           api.New(sub, logger).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		logger.Printf("status page: http://localhost%s/", *addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Printf("http server: %v", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Println("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdownCtx)
}

func buildEventLog() []event.Event {
	base := time.Now().UTC()
	mk := func(seq int64, id, schema, typ string, payload string) event.Event {
		return event.Event{
			ID:        id,
			Sequence:  seq,
			Schema:    schema,
			Type:      typ,
			Payload:   []byte(payload),
			EmittedAt: base.Add(time.Duration(seq) * time.Second),
		}
	}
	return []event.Event{
		mk(1, "evt-001", "order.created/v1", "order.created", `{"order_id":"O-1001","amount":19.9}`),
		mk(2, "evt-002", "order.created/v1", "order.created", `{"order_id":"O-1002","amount":42.0}`),
		mk(3, "evt-003", "order.created/v1", "order.created", `{"order_id":"O-1003","amount":7.5}`),
		// Schema upgrade sample: v2 adds a currency field and changes semantics.
		mk(4, "evt-004", "order.created/v2", "order.created", `{"order_id":"O-1004","amount":7.5,"currency":"CNY"}`),
		mk(5, "evt-005", "order.created/v1", "order.created", `{"order_id":"O-1005","amount":88.8}`),
		mk(6, "evt-006", "order.created/v1", "order.created", `{"order_id":"O-1006","amount":1.0}`),
	}
}

// buildScript returns the disordered/duplicate delivery script for a fresh
// subscription, or nil when an archived cursor shows the process is
// restarting and should rely on ordered replay instead.
func buildScript(st *store.Store) []mocksource.Outcome {
	cursor, err := st.LoadCursor()
	if err != nil {
		log.Fatalf("load cursor: %v", err)
	}
	if cursor.LastSequence > 0 {
		return nil
	}
	return []mocksource.Outcome{
		{EventPosition: 2}, // seq2 before seq1: out of order
		{EventPosition: 1},
		{EventPosition: 1}, // duplicate redelivery of seq1
		{EventPosition: 0}, // forced disconnect
		{EventPosition: 3}, // redelivered after reconnect: duplicate
	}
}

type v1Handler struct{}

func (v1Handler) Schema() string { return "order.created/v1" }

func (v1Handler) Handle(_ context.Context, evt event.Event) error {
	log.Printf("v1 handler consumed %s: %s", evt.ID, string(evt.Payload))
	return nil
}

func must(err error, what string) {
	if err != nil {
		log.Fatalf("%s: %v", what, err)
	}
}
