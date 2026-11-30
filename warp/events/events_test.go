package events_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/events"
)

func newBus(t *testing.T) (*warp.App, *events.Bus) {
	t.Helper()
	app := warp.New(warp.Config{})
	app.Use(events.Module())
	if err := app.Err(); err != nil {
		t.Fatalf("app.Err() = %v", err)
	}
	b := events.For(app)
	if b == nil {
		t.Fatal("events.For(app) = nil, want *events.Bus")
	}
	return app, b
}

func TestNilBusIsSafe(t *testing.T) {
	app := warp.New(warp.Config{})
	b := events.For(app)
	if b != nil {
		t.Fatalf("events.For(app without module) = %v, want nil", b)
	}
	if err := app.Err(); err != nil {
		t.Fatalf("events.For recorded a mistake on app without module: %v", err)
	}
	if err := b.Emit(context.Background(), "products.created", map[string]any{"id": 1}); err != nil {
		t.Fatalf("nil Bus.Emit = %v, want nil", err)
	}
	b.On("*", func(context.Context, events.Event) {})
	b.Topic("products", "products:read")
	if perm, ok := b.Permission("products"); ok || perm != "" {
		t.Fatalf("nil Bus.Permission = (%q, %v), want (\"\", false)", perm, ok)
	}
	ch, unsub := b.Subscribe([]string{"products"})
	if ch != nil {
		t.Fatalf("nil Bus.Subscribe channel = %v, want nil", ch)
	}
	unsub()
	if evs, ok := b.Since(0); ok || len(evs) != 0 {
		t.Fatalf("nil Bus.Since = (%v, %v), want (nil, false)", evs, ok)
	}
}

func TestEmitWaitsForCommit(t *testing.T) {
	_, b := newBus(t)

	var got []events.Event
	b.On("products.*", func(_ context.Context, e events.Event) {
		got = append(got, e)
	})

	// 1. Outside a transaction, Emit delivers at once.
	payload := map[string]int{"id": 1}
	if err := b.Emit(context.Background(), "products.created", payload); err != nil {
		t.Fatalf("Emit = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(got) outside tx = %d, want 1", len(got))
	}
	if got[0].ID != 1 || got[0].Name != "products.created" || got[0].Topic != "products" || string(got[0].Data) != `{"id":1}` {
		t.Fatalf("got[0] = %+v, want ID=1 Name=products.created Topic=products Data={\"id\":1}", got[0])
	}

	// 2. Inside WithCommitHooks, data is marshalled at Emit, and delivery waits
	// for finish(true).
	got = nil
	txCtx, finish := warp.WithCommitHooks(context.Background(), "db1")
	mutable := map[string]int{"id": 2}
	if err := b.Emit(txCtx, "products.updated", mutable); err != nil {
		t.Fatalf("Emit in tx = %v", err)
	}
	mutable["id"] = 999 // mutate after Emit to prove marshalling happened at Emit
	if err := b.Emit(txCtx, "products.deleted", map[string]int{"id": 3}); err != nil {
		t.Fatalf("Emit 2 in tx = %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("events delivered before commit: %+v", got)
	}
	finish(true)
	if len(got) != 2 {
		t.Fatalf("len(got) after commit = %d, want 2", len(got))
	}
	if got[0].ID != 2 || got[0].Name != "products.updated" || string(got[0].Data) != `{"id":2}` {
		t.Fatalf("got[0] = %+v, want ID=2 Data={\"id\":2}", got[0])
	}
	if got[1].ID != 3 || got[1].Name != "products.deleted" || string(got[1].Data) != `{"id":3}` {
		t.Fatalf("got[1] = %+v, want ID=3 Data={\"id\":3}", got[1])
	}

	// 3. Rollback discards queued events and does not deliver them.
	got = nil
	rbCtx, rbFinish := warp.WithCommitHooks(context.Background(), "db1")
	if err := b.Emit(rbCtx, "products.created", map[string]int{"id": 4}); err != nil {
		t.Fatalf("Emit in rollback tx = %v", err)
	}
	rbFinish(false)
	if len(got) != 0 {
		t.Fatalf("events delivered on rollback: %+v", got)
	}
}

func TestNamesAreChecked(t *testing.T) {
	_, b := newBus(t)
	badNames := []string{
		"Products.Created",
		"products",
		"a.b c",
		".created",
		"products.",
		"products.a.b",
		"products-items.created",
		"",
	}
	for _, name := range badNames {
		err := b.Emit(context.Background(), name, map[string]int{"id": 1})
		if err == nil {
			t.Fatalf("Emit(%q) = nil, want error", name)
		}
		msg := err.Error()
		if !strings.HasSuffix(msg, ".") || strings.Count(msg, "\n") > 0 {
			t.Fatalf("Emit(%q) error = %q, want one sentence ending with a period", name, msg)
		}
	}

	goodNames := []string{
		"products.created",
		"order_items_2.status_changed_1",
	}
	for _, name := range goodNames {
		if err := b.Emit(context.Background(), name, map[string]int{"id": 1}); err != nil {
			t.Fatalf("Emit(%q) = %v, want nil", name, err)
		}
	}
}

func TestOnPatterns(t *testing.T) {
	_, b := newBus(t)

	var order []string
	b.On("products.created", func(_ context.Context, e events.Event) {
		order = append(order, "exact:"+e.Name)
	})
	b.On("products.*", func(_ context.Context, e events.Event) {
		order = append(order, "topic:"+e.Name)
		panic("handler boom")
	})
	b.On("*", func(_ context.Context, e events.Event) {
		order = append(order, "all:"+e.Name)
	})
	b.On("orders.*", func(_ context.Context, e events.Event) {
		order = append(order, "orders:"+e.Name)
	})

	var logBuf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	defer slog.SetDefault(prev)

	if err := b.Emit(context.Background(), "products.created", map[string]int{"id": 1}); err != nil {
		t.Fatalf("Emit products.created = %v", err)
	}
	if err := b.Emit(context.Background(), "orders.paid", map[string]int{"id": 2}); err != nil {
		t.Fatalf("Emit orders.paid = %v", err)
	}

	want := []string{
		"exact:products.created",
		"topic:products.created",
		"all:products.created",
		"all:orders.paid",
		"orders:orders.paid",
	}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	if !strings.Contains(logBuf.String(), "handler boom") {
		t.Fatalf("expected logged panic in %q", logBuf.String())
	}

	app2, b2 := newBus(t)
	b2.On("bad pattern", func(context.Context, events.Event) {})
	if err := app2.Err(); err == nil {
		t.Fatal("invalid On pattern did not record an app mistake")
	}
}

func TestTopicDeclarationAndMistake(t *testing.T) {
	app, b := newBus(t)
	b.Topic("products", "products:read")
	b.Topic("products", "products:read") // identical re-declaration is allowed
	if err := app.Err(); err != nil {
		t.Fatalf("identical Topic re-declaration gave error: %v", err)
	}
	perm, ok := b.Permission("products")
	if !ok || perm != "products:read" {
		t.Fatalf("Permission(products) = (%q, %v), want (\"products:read\", true)", perm, ok)
	}
	if _, ok := b.Permission("undeclared"); ok {
		t.Fatal("Permission(undeclared) = true, want false")
	}

	b.Topic("products", "products:admin")
	if err := app.Err(); err == nil {
		t.Fatal("declaring topic twice with different permissions did not record an app mistake")
	}
}

func TestSubscribeOverflowCloses(t *testing.T) {
	_, b := newBus(t)

	ch, unsub := b.Subscribe([]string{"products"})
	defer unsub()

	// Emit 64 events for products without reading from ch; they fill the 64-event buffer.
	// Unsubscribed topics do not go to ch.
	if err := b.Emit(context.Background(), "orders.created", map[string]int{"id": 99}); err != nil {
		t.Fatalf("Emit orders.created = %v", err)
	}
	for i := 1; i <= 64; i++ {
		if err := b.Emit(context.Background(), "products.updated", map[string]int{"id": i}); err != nil {
			t.Fatalf("Emit %d = %v", i, err)
		}
	}
	// The 65th event overflows the subscriber and closes ch.
	if err := b.Emit(context.Background(), "products.updated", map[string]int{"id": 65}); err != nil {
		t.Fatalf("Emit 65 = %v", err)
	}

	count := 0
	for range ch {
		count++
	}
	if count != 64 {
		t.Fatalf("read %d events before closed channel, want 64", count)
	}

	// Verify unsubscribing a healthy subscriber stops delivery and closes or leaves cleanly.
	ch2, unsub2 := b.Subscribe([]string{"products"})
	unsub2()
	if err := b.Emit(context.Background(), "products.created", map[string]int{"id": 100}); err != nil {
		t.Fatalf("Emit after unsub = %v", err)
	}
	select {
	case e, ok := <-ch2:
		if ok {
			t.Fatalf("received event after unsubscribe: %+v", e)
		}
	default:
	}
}

func TestSinceRing(t *testing.T) {
	_, b := newBus(t)
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	b.SetClock(func() time.Time { return now })

	// Before any events: Since(0) returns empty, true.
	if evs, ok := b.Since(0); !ok || len(evs) != 0 {
		t.Fatalf("Since(0) on empty ring = (%v, %v), want ([], true)", evs, ok)
	}
	// A future ID not yet emitted is outside the ring.
	if _, ok := b.Since(5); ok {
		t.Fatal("Since(5) on empty ring = true, want false")
	}

	// Emit 1000 events.
	for i := 1; i <= 1000; i++ {
		if err := b.Emit(context.Background(), "products.updated", map[string]int{"i": i}); err != nil {
			t.Fatalf("Emit %d = %v", i, err)
		}
	}
	// With 1000 events (IDs 1..1000), Since(0) returns all 1000, and Since(998) returns 999..1000.
	if evs, ok := b.Since(0); !ok || len(evs) != 1000 {
		t.Fatalf("Since(0) at 1000 events = (len %d, %v), want (1000, true)", len(evs), ok)
	}
	if evs, ok := b.Since(998); !ok || len(evs) != 2 || evs[0].ID != 999 || evs[1].ID != 1000 {
		t.Fatalf("Since(998) = (%+v, %v), want IDs 999 and 1000", evs, ok)
	}
	if evs, ok := b.Since(1000); !ok || len(evs) != 0 {
		t.Fatalf("Since(1000) = (%+v, %v), want ([], true)", evs, ok)
	}

	// Emit 1001st event: ID 1 falls out of the 1000-event ring, so Since(0) and Since(1)
	// are false, while Since(2) returns IDs 3..1001 (999 events).
	if err := b.Emit(context.Background(), "products.updated", map[string]int{"i": 1001}); err != nil {
		t.Fatalf("Emit 1001 = %v", err)
	}
	if _, ok := b.Since(0); ok {
		t.Fatal("Since(0) after 1001 events = true, want false")
	}
	if _, ok := b.Since(1); ok {
		t.Fatal("Since(1) after 1001 events = true, want false")
	}
	if evs, ok := b.Since(2); !ok || len(evs) != 999 || evs[0].ID != 3 || evs[998].ID != 1001 {
		t.Fatalf("Since(2) after 1001 events = (len %d, %v), want (999, true)", len(evs), ok)
	}

	// Advance clock by 5 minutes + 1 second: events older than 5 minutes are expired,
	// so Since(1000) (or even Since(1001) after a 5-minute gap) is false.
	now = now.Add(5*time.Minute + time.Second)
	if _, ok := b.Since(1000); ok {
		t.Fatal("Since(1000) after 5m1s gap = true, want false")
	}
	if _, ok := b.Since(1001); ok {
		t.Fatal("Since(1001) after 5m1s gap = true, want false")
	}

	// Emit a new event at the new time (ID 1002): Since(1001) is still false because
	// event 1001 expired, while Since(1002) is true.
	if err := b.Emit(context.Background(), "products.updated", json.RawMessage(fmt.Sprintf(`{"i":%d}`, 1002))); err != nil {
		t.Fatalf("Emit 1002 = %v", err)
	}
	if _, ok := b.Since(1001); ok {
		t.Fatal("Since(1001) when event 1001 is >5m old = true, want false")
	}
	if evs, ok := b.Since(1002); !ok || len(evs) != 0 {
		t.Fatalf("Since(1002) = (%+v, %v), want ([], true)", evs, ok)
	}
}
