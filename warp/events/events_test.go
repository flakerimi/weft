package events_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"weak"

	"github.com/flakerimi/weft/internal/eventhook"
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
	if b.Boot() != "" || b.Head() != 0 || b.HeadWireID() != "" {
		t.Fatalf("nil Bus.Boot/Head/HeadWireID = %q/%d/%q, want empty/0/empty", b.Boot(), b.Head(), b.HeadWireID())
	}
	if _, ok := b.ParseWireID("abcd1234-1"); ok {
		t.Fatal("nil Bus.ParseWireID = true, want false")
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

func TestBootAndWireID(t *testing.T) {
	_, b1 := newBus(t)
	_, b2 := newBus(t)
	if len(b1.Boot()) != 8 || len(b2.Boot()) != 8 || b1.Boot() == b2.Boot() {
		t.Fatalf("boot IDs = %q and %q, want distinct 8-hex strings", b1.Boot(), b2.Boot())
	}

	var got events.Event
	b1.On("*", func(_ context.Context, e events.Event) { got = e })
	if err := b1.Emit(context.Background(), "products.created", map[string]int{"id": 1}); err != nil {
		t.Fatal(err)
	}
	wire := got.WireID()
	if wire != b1.Boot()+"-1" {
		t.Fatalf("WireID() = %q, want %q", wire, b1.Boot()+"-1")
	}
	id, ok := b1.ParseWireID(wire)
	if !ok || id != 1 {
		t.Fatalf("b1.ParseWireID(%q) = (%d, %v), want (1, true)", wire, id, ok)
	}
	// A restarted bus (b2) rejects b1's wire ID even after emitting more events.
	for i := 1; i <= 5; i++ {
		if err := b2.Emit(context.Background(), "products.created", map[string]int{"id": i}); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := b2.ParseWireID(wire); ok {
		t.Fatalf("restarted bus accepted old wire ID %q", wire)
	}
	for _, bad := range []string{"", "1", "-1", b1.Boot() + "-", b1.Boot() + "-abc"} {
		if _, ok := b1.ParseWireID(bad); ok {
			t.Fatalf("ParseWireID(%q) = true, want false", bad)
		}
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

func TestNamesAndPayloadSizeAreChecked(t *testing.T) {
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

	// M10: Payload over 64 KB is refused in one sentence.
	tooBig := map[string]string{"blob": strings.Repeat("x", 65*1024)}
	if err := b.Emit(context.Background(), "products.created", tooBig); err == nil || !strings.Contains(err.Error(), "64 KB") {
		t.Fatalf("Emit over 64 KB = %v, want 64 KB error sentence", err)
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

func TestOnPatternsAndBreadthFirstEmit(t *testing.T) {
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
	if !strings.Contains(logBuf.String(), "handler boom") || !strings.Contains(logBuf.String(), "fix the handler") {
		t.Fatalf("expected actionable panic log in %q", logBuf.String())
	}

	// M4: An event emitted from inside an On handler is delivered breadth-first,
	// after the current event's handlers have all run.
	_, bBF := newBus(t)
	var bfOrder []string
	bBF.On("*", func(hCtx context.Context, e events.Event) {
		bfOrder = append(bfOrder, fmt.Sprintf("h1:%d:%s", e.ID, e.Name))
		if e.Name == "a.one" {
			if err := bBF.Emit(hCtx, "a.two", map[string]int{"id": 2}); err != nil {
				t.Errorf("re-entrant Emit: %v", err)
			}
		}
	})
	bBF.On("*", func(_ context.Context, e events.Event) {
		bfOrder = append(bfOrder, fmt.Sprintf("h2:%d:%s", e.ID, e.Name))
	})
	if err := bBF.Emit(context.Background(), "a.one", map[string]int{"id": 1}); err != nil {
		t.Fatal(err)
	}
	wantBF := []string{"h1:1:a.one", "h2:1:a.one", "h1:2:a.two", "h2:2:a.two"}
	if !reflect.DeepEqual(bfOrder, wantBF) {
		t.Fatalf("breadth-first order = %v, want %v", bfOrder, wantBF)
	}

	// R2-I1: An Emit from a goroutine spawned by a handler, using the handler's
	// ctx after the handler has returned, is delivered as a new top-level emit
	// without racing or being lost.
	_, bAsync := newBus(t)
	handlerReturned := make(chan struct{})
	asyncDone := make(chan events.Event, 1)
	bAsync.On("a.start", func(hCtx context.Context, _ events.Event) {
		go func() {
			<-handlerReturned
			if err := bAsync.Emit(hCtx, "a.async", map[string]int{"id": 7}); err != nil {
				t.Errorf("async Emit with handler ctx: %v", err)
			}
		}()
	})
	bAsync.On("a.async", func(_ context.Context, e events.Event) {
		asyncDone <- e
	})
	if err := bAsync.Emit(context.Background(), "a.start", map[string]int{"id": 1}); err != nil {
		t.Fatal(err)
	}
	close(handlerReturned)
	select {
	case e := <-asyncDone:
		if e.Name != "a.async" || e.ID != 2 {
			t.Fatalf("async event = %+v, want a.async ID=2", e)
		}
	case <-time.After(time.Second):
		t.Fatal("async Emit with handler ctx after handler returned was lost")
	}

	// R2-M2(a) & R3-M3: A handler that always emits stops after 64 levels
	// (maxEmitDepth) and logs one sentence; cap the test handler at 100 levels so
	// removing maxEmitDepth fails immediately with 101 instead of hanging.
	_, bLoop := newBus(t)
	var loopCount atomic.Int32
	bLoop.On("loop.step", func(hCtx context.Context, _ events.Event) {
		n := loopCount.Add(1)
		if n <= 100 {
			_ = bLoop.Emit(hCtx, "loop.step", map[string]int32{"n": n})
		}
	})
	logBuf.Reset()
	if err := bLoop.Emit(context.Background(), "loop.step", map[string]int{"n": 0}); err != nil {
		t.Fatal(err)
	}
	if got := loopCount.Load(); got != 65 { // depth 0 plus 64 recursive levels
		t.Fatalf("loopCount = %d, want 65 (initial emit + 64 levels)", got)
	}
	if !strings.Contains(logBuf.String(), "64-event recursion limit; break the handler loop.") {
		t.Fatalf("expected 64-event recursion limit sentence in log, got %q", logBuf.String())
	}

	// R3-M4: Concurrent goroutines emitting with a handler's ctx while the
	// handler is running and returning (testing dispatchQueue's mutex under -race).
	_, bStorm := newBus(t)
	var gotOne, gotChild atomic.Int32
	var childWG sync.WaitGroup
	bStorm.On("a.one", func(hCtx context.Context, _ events.Event) {
		gotOne.Add(1)
		for i := range 20 {
			childWG.Add(1)
			go func(idx int) {
				defer childWG.Done()
				if err := bStorm.Emit(hCtx, "a.child", map[string]int{"i": idx}); err != nil {
					t.Errorf("storm child Emit: %v", err)
				}
			}(i)
		}
	})
	bStorm.On("a.child", func(_ context.Context, _ events.Event) {
		gotChild.Add(1)
	})
	var topWG sync.WaitGroup
	for i := range 10 {
		topWG.Add(1)
		go func(idx int) {
			defer topWG.Done()
			if err := bStorm.Emit(context.Background(), "a.one", map[string]int{"i": idx}); err != nil {
				t.Errorf("storm top Emit: %v", err)
			}
		}(i)
	}
	topWG.Wait()
	childWG.Wait()
	if gotOne.Load() != 10 || gotChild.Load() != 200 {
		t.Fatalf("storm deliveries: a.one=%d (want 10), a.child=%d (want 200)", gotOne.Load(), gotChild.Load())
	}

	// R3-M1: A dropped *warp.App with events.Module() is not retained by
	// internal/eventhook and can be garbage-collected.
	var wpApp weak.Pointer[warp.App]
	var wpBus weak.Pointer[events.Bus]
	func() {
		a := warp.New(warp.Config{})
		a.Use(events.Module())
		bus := events.For(a)
		_ = bus.Emit(context.Background(), "gc.check", map[string]int{"x": 1})
		wpApp = weak.Make(a)
		wpBus = weak.Make(bus)
	}()
	for range 5 {
		runtime.GC()
		if wpApp.Value() == nil && wpBus.Value() == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if wpApp.Value() != nil || wpBus.Value() != nil {
		t.Fatalf("dropped app/bus with events.Module() stayed alive after GC (app=%v, bus=%v)", wpApp.Value() != nil, wpBus.Value() != nil)
	}

	// M6 & M7: Invalid On pattern or nil fn records a registration mistake without double prefix.
	app2, b2 := newBus(t)
	b2.On("bad pattern", func(context.Context, events.Event) {})
	if err := app2.Err(); err == nil || strings.Contains(err.Error(), "warp: events:") {
		t.Fatalf("invalid On pattern mistake = %v", err)
	}
	app3, b3 := newBus(t)
	b3.On("products.*", nil)
	if err := app3.Err(); err == nil || !strings.Contains(err.Error(), "events.On") {
		t.Fatalf("nil On handler mistake = %v", err)
	}
}

func TestTopicDeclarationAndMistake(t *testing.T) {
	app, b := newBus(t)
	b.Topic("products", "products:read")
	b.Topic("products", "products:read") // identical re-declaration is allowed
	b.Topic("news", events.Public)
	if err := app.Err(); err != nil {
		t.Fatalf("valid Topic declarations gave error: %v", err)
	}
	perm, ok := b.Permission("products")
	if !ok || perm != "products:read" {
		t.Fatalf("Permission(products) = (%q, %v), want (\"products:read\", true)", perm, ok)
	}
	pubPerm, ok := b.Permission("news")
	if !ok || pubPerm != events.Public {
		t.Fatalf("Permission(news) = (%q, %v), want (%q, true)", pubPerm, ok, events.Public)
	}
	if _, ok := b.Permission("undeclared"); ok {
		t.Fatal("Permission(undeclared) = true, want false")
	}

	b.Topic("products", "products:admin")
	if err := app.Err(); err == nil || strings.Contains(err.Error(), "warp: events:") {
		t.Fatalf("declaring topic twice with different permissions: err = %v", err)
	}

	// I3 & M6: Topic(t, "") or malformed permission is a registration mistake.
	for _, badPerm := range []string{"", "not_a_permission", "Products:Read"} {
		appBad, bBad := newBus(t)
		bBad.Topic("items", badPerm)
		if err := appBad.Err(); err == nil || !strings.Contains(err.Error(), "events.Topic") {
			t.Fatalf("Topic(items, %q) err = %v, want events.Topic mistake", badPerm, err)
		}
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

	// M2: Read with a deadline so a broken overflow close fails at once instead of hanging.
	count := 0
	deadline := time.After(time.Second)
loop:
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				break loop
			}
			count++
		case <-deadline:
			t.Fatal("subscriber channel was not closed after overflow")
		}
	}
	if count != 64 {
		t.Fatalf("read %d events before closed channel, want 64", count)
	}

	// Verify unsubscribing a healthy subscriber stops delivery and closes ch.
	ch2, unsub2 := b.Subscribe([]string{"products"})
	unsub2()
	unsub2() // idempotent
	if err := b.Emit(context.Background(), "products.created", map[string]int{"id": 100}); err != nil {
		t.Fatalf("Emit after unsub = %v", err)
	}
	select {
	case e, ok := <-ch2:
		if ok {
			t.Fatalf("received event after unsubscribe: %+v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("unsubscribed channel was not closed")
	}
}

func TestSinceRing(t *testing.T) {
	_, b := newBus(t)
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	eventhook.SetClock(b, func() time.Time { return now })
	t.Cleanup(func() { eventhook.SetClock(b, nil) })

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

	// Emit 1001st event: ID 1 falls out of the 1000-event ring (which now holds
	// IDs 2..1001), so Since(0) is false (missed ID 1), while Since(1) returns
	// IDs 2..1001 (all 1000 missed events are in the ring).
	if err := b.Emit(context.Background(), "products.updated", map[string]int{"i": 1001}); err != nil {
		t.Fatalf("Emit 1001 = %v", err)
	}
	if _, ok := b.Since(0); ok {
		t.Fatal("Since(0) after 1001 events = true, want false")
	}
	if evs, ok := b.Since(1); !ok || len(evs) != 1000 || evs[0].ID != 2 || evs[999].ID != 1001 {
		t.Fatalf("Since(1) after 1001 events = (len %d, %v), want (1000, true)", len(evs), ok)
	}

	// Advance clock by 5 minutes + 1 second: events 2..1001 expire, so Since(1000)
	// is false (missed 1001, which expired), while a fully caught-up client at
	// Since(1001) missed nothing (returns [], true).
	now = now.Add(5*time.Minute + time.Second)
	if _, ok := b.Since(1000); ok {
		t.Fatal("Since(1000) after 5m1s gap = true, want false")
	}
	if evs, ok := b.Since(1001); !ok || len(evs) != 0 {
		t.Fatalf("Since(1001) when caught up after 5m1s quiet period = (%v, %v), want ([], true)", evs, ok)
	}

	// Emit a new event at the new time (ID 1002): Since(1000) is false because
	// event 1001 expired, while Since(1001) returns [1002] and Since(1002) returns [].
	if err := b.Emit(context.Background(), "products.updated", json.RawMessage(fmt.Sprintf(`{"i":%d}`, 1002))); err != nil {
		t.Fatalf("Emit 1002 = %v", err)
	}
	if _, ok := b.Since(1000); ok {
		t.Fatal("Since(1000) when event 1001 is >5m old = true, want false")
	}
	if evs, ok := b.Since(1001); !ok || len(evs) != 1 || evs[0].ID != 1002 {
		t.Fatalf("Since(1001) when only 1002 is in ring = (%+v, %v), want [1002], true", evs, ok)
	}
	if evs, ok := b.Since(1002); !ok || len(evs) != 0 {
		t.Fatalf("Since(1002) = (%+v, %v), want ([], true)", evs, ok)
	}

	// R2-M2(c): Expired ring slots hold Event{} (ID == 0), so only the one
	// non-expired slot (ID 1002) has a non-zero ID.
	nonZeroSlots := 0
	for _, slotID := range eventhook.RingSlotIDs(b) {
		if slotID != 0 {
			nonZeroSlots++
			if slotID != 1002 {
				t.Fatalf("expired ring slot still holds ID %d", slotID)
			}
		}
	}
	if nonZeroSlots != 1 {
		t.Fatalf("nonZeroSlots after expiry = %d, want 1", nonZeroSlots)
	}

	// R2-M2(b): With the clock stepped backwards, the next event's At is clamped
	// and is not before the previous event's At.
	t1002 := now
	now = now.Add(-10 * time.Minute)
	if err := b.Emit(context.Background(), "products.updated", map[string]int{"i": 1003}); err != nil {
		t.Fatalf("Emit 1003 = %v", err)
	}
	evsClamped, ok := b.Since(1001)
	if !ok || len(evsClamped) != 2 || evsClamped[1].At.Before(t1002) || !evsClamped[1].At.Equal(t1002) {
		t.Fatalf("clamped event At = %v (prev %v), want %v", evsClamped, t1002, t1002)
	}
}

func TestBusConcurrent(t *testing.T) {
	_, b := newBus(t)

	slowCh, slowUnsub := b.Subscribe([]string{"products"})
	defer slowUnsub()

	var wg sync.WaitGroup
	emittersDone := make(chan struct{})
	// 8 goroutines subscribing, reading a few events, and unsubscribing.
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 2 {
				ch, unsub := b.Subscribe([]string{"products"})
				var last uint64
			readLoop:
				for range 5 {
					select {
					case e, ok := <-ch:
						if !ok {
							break readLoop
						}
						if e.ID <= last {
							t.Errorf("subscriber saw non-rising ID %d after %d", e.ID, last)
						}
						last = e.ID
					case <-emittersDone:
						break readLoop
					}
				}
				unsub()
			}
		}()
	}

	// 16 goroutines emitting 100 events each (1600 total).
	var emitWG sync.WaitGroup
	for g := range 16 {
		emitWG.Add(1)
		go func(g int) {
			defer emitWG.Done()
			for i := range 100 {
				if err := b.Emit(context.Background(), "products.updated", map[string]int{"g": g, "i": i}); err != nil {
					t.Errorf("concurrent Emit: %v", err)
				}
			}
		}(g)
	}
	emitWG.Wait()
	close(emittersDone)
	wg.Wait()

	// The slow subscriber received 64 events and was closed.
	// R2-M3: Read with a 1-second deadline so it fails instead of hanging if
	// overflow close breaks.
	slowCount := 0
	slowDeadline := time.After(time.Second)
slowLoop:
	for {
		select {
		case _, ok := <-slowCh:
			if !ok {
				break slowLoop
			}
			slowCount++
		case <-slowDeadline:
			t.Fatal("slowCh was not closed after overflow in TestBusConcurrent")
		}
	}
	if slowCount != 64 {
		t.Fatalf("slow subscriber read %d events, want 64", slowCount)
	}

	// The ring holds the last 1000 events (IDs 601..1600), contiguous with no gaps.
	evs, ok := b.Since(601)
	if !ok || len(evs) != 999 {
		t.Fatalf("Since(601) after 1600 concurrent emits = (len %d, %v), want (999, true)", len(evs), ok)
	}
	for i, e := range evs {
		wantID := uint64(602 + i)
		if e.ID != wantID {
			t.Fatalf("ring[%d].ID = %d, want %d", i, e.ID, wantID)
		}
	}
}
