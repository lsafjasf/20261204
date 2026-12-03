package registry

import (
	"context"
	"errors"
	"testing"

	"eventsub/internal/event"
)

type testHandler struct {
	schema string
	seen   []string
}

func (h *testHandler) Schema() string { return h.schema }

func (h *testHandler) Handle(_ context.Context, evt event.Event) error {
	h.seen = append(h.seen, evt.ID)
	return nil
}

func TestDispatchExactSchema(t *testing.T) {
	reg := New()
	handler := &testHandler{schema: "order.created/v1"}
	if err := reg.Register(handler); err != nil {
		t.Fatalf("register: %v", err)
	}

	evt := event.Event{ID: "a", Sequence: 1, Schema: "order.created/v1"}
	if err := reg.Dispatch(context.Background(), evt); err != nil {
		t.Fatalf("dispatch v1: %v", err)
	}
	if len(handler.seen) != 1 || handler.seen[0] != "a" {
		t.Fatalf("handler saw %v, want [a]", handler.seen)
	}
}

func TestOldHandlerRejectsNewSchema(t *testing.T) {
	reg := New()
	if err := reg.Register(&testHandler{schema: "order.created/v1"}); err != nil {
		t.Fatalf("register: %v", err)
	}

	upgraded := event.Event{ID: "b", Sequence: 2, Schema: "order.created/v2"}
	err := reg.Dispatch(context.Background(), upgraded)
	if !errors.Is(err, ErrIncompatibleSchema) {
		t.Fatalf("got %v, want ErrIncompatibleSchema", err)
	}
}

func TestDuplicateRegistrationRejected(t *testing.T) {
	reg := New()
	if err := reg.Register(&testHandler{schema: "order.created/v1"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := reg.Register(&testHandler{schema: "order.created/v1"}); err == nil {
		t.Fatal("second registration of the same schema must fail")
	}
}

func TestSchemaVersion(t *testing.T) {
	family, version, err := event.SchemaVersion("order.created/v2")
	if err != nil || family != "order.created" || version != 2 {
		t.Fatalf("got (%q, %d, %v)", family, version, err)
	}
	if _, _, err := event.SchemaVersion("order.created"); err == nil {
		t.Fatal("malformed schema must return an error")
	}
}
