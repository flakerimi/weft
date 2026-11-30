package events

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/flakerimi/weft/warp"
)

const (
	ringSize  = 1000
	ringTTL   = 5 * time.Minute
	subBuffer = 64
)

var (
	eventNamePattern = regexp.MustCompile(`^[a-z0-9_]+\.[a-z0-9_]+$`)
	topicNamePattern = regexp.MustCompile(`^[a-z0-9_]+$`)
)

// Event is one event delivered by a Bus. Topic is Name up to its first dot.
type Event struct {
	ID    uint64
	Name  string
	Topic string
	Data  json.RawMessage
	At    time.Time
}

type handler struct {
	pattern string
	fn      func(ctx context.Context, e Event)
}

func (h handler) matches(e Event) bool {
	if h.pattern == "*" || h.pattern == e.Name {
		return true
	}
	if topic, ok := strings.CutSuffix(h.pattern, ".*"); ok {
		return topic == e.Topic
	}
	return false
}

type subscriber struct {
	topics map[string]bool
	ch     chan Event
	closed bool
}

// Bus is an in-process event bus that delivers after commit. Every method on
// a nil *Bus does nothing.
type Bus struct {
	app *warp.App

	mu          sync.Mutex
	clock       func() time.Time
	nextID      uint64
	ring        [ringSize]Event
	ringHead    int
	ringCount   int
	topics      map[string]string
	handlers    []handler
	subscribers map[*subscriber]struct{}
}

type eventsModule struct {
	bus *Bus
}

// Module returns the events module, named "events". It has no settings.
func Module() warp.Module { return &eventsModule{} }

func (m *eventsModule) Name() string { return "events" }

func (m *eventsModule) Register(app *warp.App) error {
	m.bus = &Bus{
		app:         app,
		topics:      map[string]string{},
		subscribers: map[*subscriber]struct{}{},
	}
	warp.Provide(app, m.bus)
	return nil
}

// For returns the app's event bus, or nil when the app does not list the
// events module.
func For(app *warp.App) *Bus {
	b, _ := warp.Lookup[*Bus](app)
	return b
}

// SetClock replaces the clock the bus stamps events and measures the ring's
// 5-minute window by, for a test; nil is the real one.
func (b *Bus) SetClock(now func() time.Time) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.clock = now
	b.mu.Unlock()
}

func (b *Bus) now() time.Time {
	b.mu.Lock()
	clock := b.clock
	b.mu.Unlock()
	if clock == nil {
		clock = time.Now
	}
	return clock().UTC()
}

// Emit marshals data and schedules the event to be delivered after the
// transaction on ctx commits, or at once when ctx carries no transaction.
func (b *Bus) Emit(ctx context.Context, name string, data any) error {
	if !eventNamePattern.MatchString(name) {
		return fmt.Errorf("events: %q is not a valid event name; write <topic>.<action> in lower-case letters, digits and _, such as products.created.", name)
	}
	if b == nil {
		return nil
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("events: cannot marshal data for %q (%w); pass a JSON-serializable value.", name, err)
	}
	topic, _, _ := strings.Cut(name, ".")
	warp.AfterCommit(ctx, func(hookCtx context.Context) {
		b.deliver(hookCtx, name, topic, json.RawMessage(raw))
	})
	return nil
}

// EmitFor marshals data and schedules the event to be delivered after the
// transaction for owner on ctx commits, or at once when ctx carries no
// transaction for owner.
func (b *Bus) EmitFor(ctx context.Context, owner any, name string, data any) error {
	if !eventNamePattern.MatchString(name) {
		return fmt.Errorf("events: %q is not a valid event name; write <topic>.<action> in lower-case letters, digits and _, such as products.created.", name)
	}
	if b == nil {
		return nil
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("events: cannot marshal data for %q (%w); pass a JSON-serializable value.", name, err)
	}
	topic, _, _ := strings.Cut(name, ".")
	warp.AfterCommitFor(ctx, owner, func(hookCtx context.Context) {
		b.deliver(hookCtx, name, topic, json.RawMessage(raw))
	})
	return nil
}

func (b *Bus) deliver(ctx context.Context, name, topic string, raw json.RawMessage) {
	at := b.now()
	b.mu.Lock()
	b.nextID++
	e := Event{
		ID:    b.nextID,
		Name:  name,
		Topic: topic,
		Data:  raw,
		At:    at,
	}
	idx := (b.ringHead + b.ringCount) % ringSize
	if b.ringCount == ringSize {
		b.ring[b.ringHead] = e
		b.ringHead = (b.ringHead + 1) % ringSize
	} else {
		b.ring[idx] = e
		b.ringCount++
	}
	handlers := slices.Clone(b.handlers)
	for sub := range b.subscribers {
		if sub.closed || !sub.topics[topic] {
			continue
		}
		select {
		case sub.ch <- e:
		default:
			sub.closed = true
			close(sub.ch)
			delete(b.subscribers, sub)
		}
	}
	b.mu.Unlock()

	for _, h := range handlers {
		if h.matches(e) {
			runHandler(ctx, h.fn, e)
		}
	}
}

func runHandler(ctx context.Context, fn func(ctx context.Context, e Event), e Event) {
	defer func() {
		if v := recover(); v != nil {
			slog.Error("events: an On handler panicked", "event", e.Name, "panic", v, "stack", string(debug.Stack()))
		}
	}()
	fn(ctx, e)
}

// On registers fn to run after commit for every event matching pattern (an
// exact name, "<topic>.*", or "*"). An invalid pattern records a registration
// mistake on the app.
func (b *Bus) On(pattern string, fn func(ctx context.Context, e Event)) {
	if b == nil || fn == nil {
		return
	}
	if !validPattern(pattern) {
		if b.app != nil {
			b.app.Mistake("events: %q is not a valid On pattern; write <topic>.<action>, <topic>.* or *.", pattern)
		}
		return
	}
	b.mu.Lock()
	b.handlers = append(b.handlers, handler{pattern: pattern, fn: fn})
	b.mu.Unlock()
}

func validPattern(pattern string) bool {
	if pattern == "*" || eventNamePattern.MatchString(pattern) {
		return true
	}
	topic, ok := strings.CutSuffix(pattern, ".*")
	return ok && topicNamePattern.MatchString(topic)
}

// Topic declares the permission required to subscribe to topic. Declaring a
// topic twice with different permissions records a registration mistake on the
// app.
func (b *Bus) Topic(topic, permission string) {
	if b == nil {
		return
	}
	if !topicNamePattern.MatchString(topic) {
		if b.app != nil {
			b.app.Mistake("events: topic %q is not valid; use lower-case letters, digits and _.", topic)
		}
		return
	}
	b.mu.Lock()
	prev, exists := b.topics[topic]
	if !exists {
		b.topics[topic] = permission
	}
	b.mu.Unlock()
	if exists && prev != permission && b.app != nil {
		b.app.Mistake("events: topic %q was declared with permission %q and again with %q; declare each topic with one permission.", topic, prev, permission)
	}
}

// Permission returns the permission declared for topic, and whether topic was
// declared.
func (b *Bus) Permission(topic string) (string, bool) {
	if b == nil {
		return "", false
	}
	b.mu.Lock()
	perm, ok := b.topics[topic]
	b.mu.Unlock()
	return perm, ok
}

// Subscribe returns a 64-event channel receiving events for topics, and a
// function to unsubscribe. The channel is closed if the subscriber falls 64
// events behind.
func (b *Bus) Subscribe(topics []string) (<-chan Event, func()) {
	if b == nil {
		return nil, func() {}
	}
	topicMap := make(map[string]bool, len(topics))
	for _, t := range topics {
		topicMap[t] = true
	}
	sub := &subscriber{
		topics: topicMap,
		ch:     make(chan Event, subBuffer),
	}
	b.mu.Lock()
	b.subscribers[sub] = struct{}{}
	b.mu.Unlock()
	unsub := func() {
		b.mu.Lock()
		if !sub.closed {
			sub.closed = true
			close(sub.ch)
			delete(b.subscribers, sub)
		}
		b.mu.Unlock()
	}
	return sub.ch, unsub
}

// Since returns the ring's events with ID > id, and true when id is still
// within the ring (the last 1000 events or 5 minutes, whichever is fewer).
func (b *Bus) Since(id uint64) ([]Event, bool) {
	if b == nil {
		return nil, false
	}
	now := b.now()
	cutoff := now.Add(-ringTTL)
	b.mu.Lock()
	defer b.mu.Unlock()
	if id > b.nextID {
		return nil, false
	}
	// Collect active (not older than 5 minutes) events in the ring.
	var active []Event
	expiredOrDropped := b.nextID - uint64(b.ringCount)
	for i := 0; i < b.ringCount; i++ {
		e := b.ring[(b.ringHead+i)%ringSize]
		if e.At.Before(cutoff) {
			expiredOrDropped = e.ID
			continue
		}
		active = append(active, e)
	}
	if id == 0 {
		if expiredOrDropped > 0 {
			return nil, false
		}
		return active, true
	}
	if len(active) == 0 || id < active[0].ID {
		return nil, false
	}
	var out []Event
	for _, e := range active {
		if e.ID > id {
			out = append(out, e)
		}
	}
	return out, true
}
