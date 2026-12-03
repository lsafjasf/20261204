// Package registry dispatches events to handlers bound to an exact schema
// version so that an old handler can never consume an incompatible message.
package registry

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"eventsub/internal/event"
)

// ErrIncompatibleSchema is returned when no registered handler accepts the
// event's schema. Callers must dead-letter the message instead of retrying it
// against an older handler.
var ErrIncompatibleSchema = errors.New("incompatible event schema")

// Handler consumes events of exactly one schema version.
type Handler interface {
	Schema() string
	Handle(ctx context.Context, evt event.Event) error
}

// Registry maps exact schema strings (for example "order.created/v1") to
// handlers. There is no implicit cross-version fallback.
type Registry struct {
	mu       sync.RWMutex
	handlers map[string]Handler
}

func New() *Registry {
	return &Registry{handlers: make(map[string]Handler)}
}

// Register binds a handler to its schema. Re-registering the same schema is
// rejected to avoid silently replacing a deployed handler.
func (r *Registry) Register(handler Handler) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	schema := handler.Schema()
	if _, exists := r.handlers[schema]; exists {
		return fmt.Errorf("handler already registered for schema %q", schema)
	}
	r.handlers[schema] = handler
	return nil
}

// Dispatch routes the event to the handler registered for its exact schema.
// A v1 handler can never receive a v2 message.
func (r *Registry) Dispatch(ctx context.Context, evt event.Event) error {
	r.mu.RLock()
	handler, ok := r.handlers[evt.Schema]
	r.mu.RUnlock()
	if !ok {
		return fmt.Errorf("%w: no handler for schema %q (event %s, sequence %d)",
			ErrIncompatibleSchema, evt.Schema, evt.ID, evt.Sequence)
	}
	return handler.Handle(ctx, evt)
}

// Schemas returns the sorted list of schemas with a registered handler.
func (r *Registry) Schemas() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	schemas := make([]string, 0, len(r.handlers))
	for schema := range r.handlers {
		schemas = append(schemas, schema)
	}
	sort.Strings(schemas)
	return schemas
}
