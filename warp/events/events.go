// Package events is an in-process event bus that delivers events after a
// transaction commits, and keeps a short ring of recent events for reconnecting
// live streams.
package events

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flakerimi/weft/internal/eventhook"
	"github.com/flakerimi/weft/warp"
)

const (
	ringSize       = 1000
	ringTTL        = 5 * time.Minute
	subBuffer      = 64
	maxPayloadSize = 64 * 1024
	maxEmitDepth   = 64

	// Public is the permission passed to Topic to declare a topic that anyone
	// may subscribe to without signing in.
	Public = "public"
)

var (
	eventNamePattern  = regexp.MustCompile(`^[a-z0-9_]+\.[a-z0-9_]+$`)
	topicNamePattern  = regexp.MustCompile(`^[a-z0-9_]+$`)
	permissionPattern = regexp.MustCompile(`^([a-z0-9_-]+|\*):([a-z0-9_-]+|\*)$`)
)

// Event is one event delivered by a Bus. Topic is Name up to its first dot,
// and Boot is the bus's 8-hex-character boot identifier.
type Event struct {
	ID    uint64
	Boot  string
	Name  string
	Topic string
	Data  json.RawMessage
	At    time.Time
}

// WireID returns the event's wire identifier "<boot>-<id>", used as the SSE id.
func (e Event) WireID() string {
	return e.Boot + "-" + strconv.FormatUint(e.ID, 10)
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

// DeclareResourceTopic records a resource store's topic and list permission on
// app, regardless of whether events.Module() is listed before or after the
// resource module, or not at all. An empty permission is recorded as Public.
func DeclareResourceTopic(app *warp.App, topic, permission string) {
	if app == nil {
		return
	}
	if permission == "" {
		permission = Public
	}
	if b := For(app); b != nil {
		b.declareTopic(topic, permission, true)
		return
	}
	eventhook.AddPendingTopic(app, topic, permission)
}

// Bus is an in-process event bus that delivers after commit. Every method on a
// nil *Bus is a safe no-op, except Emit and EmitFor, which still check the
// event name and payload size.
type Bus struct {
	app  *warp.App
	boot string

	mu          sync.Mutex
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

func init() {
	eventhook.SetRingInspector(func(b any) []uint64 {
		bus, _ := b.(*Bus)
		if bus == nil {
			return nil
		}
		return bus.ringSlotIDs()
	})
}

func (m *eventsModule) Register(app *warp.App) error {
	m.bus = &Bus{
		app:         app,
		boot:        newBootID(),
		topics:      map[string]string{},
		subscribers: map[*subscriber]struct{}{},
	}
	warp.Provide(app, m.bus)
	m.bus.drainPending()
	return nil
}

func (b *Bus) ringSlotIDs() []uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]uint64, len(b.ring))
	for i, e := range b.ring {
		out[i] = e.ID
	}
	return out
}

func (m *eventsModule) Start(ctx context.Context) error {
	m.bus.drainPending()
	return nil
}

func (b *Bus) drainPending() {
	if b == nil || b.app == nil {
		return
	}
	for _, d := range eventhook.DrainPendingTopics(b.app) {
		b.declareTopic(d[0], d[1], true)
	}
}

func newBootID() string {
	var buf [4]byte
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}

// For returns the app's event bus, or nil when the app does not list the
// events module.
func For(app *warp.App) *Bus {
	b, _ := warp.Lookup[*Bus](app)
	return b
}

// Boot returns the bus's 8-hex-character boot identifier, or "" on a nil *Bus.
func (b *Bus) Boot() string {
	if b == nil {
		return ""
	}
	return b.boot
}

// Head returns the ID of the most recently recorded event on b (0 when none
// has been emitted yet, or on a nil *Bus).
func (b *Bus) Head() uint64 {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.nextID
}

// HeadWireID returns "<boot>-<head>" for the current head event ID (or
// "<boot>-0" when no event has been emitted yet, or "" on a nil *Bus).
func (b *Bus) HeadWireID() string {
	if b == nil {
		return ""
	}
	return b.boot + "-" + strconv.FormatUint(b.Head(), 10)
}

// ParseWireID parses a "<boot>-<id>" wire identifier and reports whether its
// boot matches the bus's current boot identifier and its id is a positive whole
// number (or 0).
func (b *Bus) ParseWireID(wire string) (uint64, bool) {
	if b == nil {
		return 0, false
	}
	boot, num, ok := strings.Cut(strings.TrimSpace(wire), "-")
	if !ok || boot != b.boot || num == "" {
		return 0, false
	}
	id, err := strconv.ParseUint(num, 10, 64)
	if err != nil {
		return 0, false
	}
	return id, true
}

func (b *Bus) now() time.Time {
	if clock := eventhook.Clock(b); clock != nil {
		return clock().UTC()
	}
	return time.Now().UTC()
}

type dispatchQueueKey struct{}

type queuedEvent struct {
	ctx   context.Context
	name  string
	topic string
	raw   json.RawMessage
	depth int
}

type dispatchQueue struct {
	mu    sync.Mutex
	open  bool
	depth int
	items []queuedEvent
}

// Emit marshals data (at most 64 KB) and schedules the event to be delivered
// after the innermost active transaction on ctx commits, or at once when ctx
// carries no transaction. When called with an On handler's ctx while that
// event's handlers are still running (including after a transaction begun
// inside the handler commits before the handler returns), the event is queued
// and delivered breadth-first after the current event's handlers finish; an
// Emit from a goroutine after the handler has returned is delivered as a new
// top-level emit.
func (b *Bus) Emit(ctx context.Context, name string, data any) error {
	return b.EmitFor(ctx, nil, name, data)
}

// EmitFor marshals data (at most 64 KB) and schedules the event to be delivered
// after the active transaction for owner on ctx commits, or at once when ctx
// carries no transaction for owner (or after the innermost transaction when
// owner is nil).
func (b *Bus) EmitFor(ctx context.Context, owner any, name string, data any) error {
	if !eventNamePattern.MatchString(name) {
		return fmt.Errorf("events: %q is not a valid event name; write <topic>.<action> in lower-case letters, digits and _, such as products.created.", name)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("events: cannot marshal data for %q (%w); pass a JSON-serializable value.", name, err)
	}
	if len(raw) > maxPayloadSize {
		return fmt.Errorf("events: the payload for %q is %d bytes, over the 64 KB limit; events are hints, so send ids rather than full records.", name, len(raw))
	}
	if b == nil {
		return nil
	}
	topic, _, _ := strings.Cut(name, ".")
	schedule := func(hookCtx context.Context) {
		if q, ok := ctx.Value(dispatchQueueKey{}).(*dispatchQueue); ok {
			q.mu.Lock()
			if q.open {
				if q.depth >= maxEmitDepth {
					q.mu.Unlock()
					slog.Error("events: an On handler emitted past the 64-event recursion limit; break the handler loop.", "event", name)
					return
				}
				q.items = append(q.items, queuedEvent{
					ctx:   hookCtx,
					name:  name,
					topic: topic,
					raw:   json.RawMessage(raw),
					depth: q.depth + 1,
				})
				q.mu.Unlock()
				return
			}
			q.mu.Unlock()
		}
		b.deliverBreadthFirst(hookCtx, name, topic, json.RawMessage(raw))
	}
	if owner == nil {
		warp.AfterCommit(ctx, schedule)
	} else {
		warp.AfterCommitFor(ctx, owner, schedule)
	}
	return nil
}

func (b *Bus) deliverBreadthFirst(ctx context.Context, name, topic string, raw json.RawMessage) {
	queue := []queuedEvent{{ctx: ctx, name: name, topic: topic, raw: raw, depth: 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		e, handlers := b.recordAndFanOut(cur.name, cur.topic, cur.raw)
		q := &dispatchQueue{open: true, depth: cur.depth}
		hCtx := context.WithValue(cur.ctx, dispatchQueueKey{}, q)
		for _, h := range handlers {
			if h.matches(e) {
				runHandler(hCtx, h.fn, e)
			}
		}
		q.mu.Lock()
		q.open = false
		items := q.items
		q.items = nil
		q.mu.Unlock()
		if len(items) > 0 {
			queue = append(queue, items...)
		}
	}
}

func (b *Bus) recordAndFanOut(name, topic string, raw json.RawMessage) (Event, []handler) {
	b.mu.Lock()
	defer b.mu.Unlock()
	at := b.now()
	if b.ringCount > 0 {
		lastAt := b.ring[(b.ringHead+b.ringCount-1)%ringSize].At
		if at.Before(lastAt) {
			at = lastAt
		}
	}
	b.nextID++
	e := Event{
		ID:    b.nextID,
		Boot:  b.boot,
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
	return e, handlers
}

func runHandler(ctx context.Context, fn func(ctx context.Context, e Event), e Event) {
	defer func() {
		if v := recover(); v != nil {
			slog.Error(fmt.Sprintf("events: an On handler for %s panicked (%v); fix the handler, the other handlers still ran.\n%s", e.Name, v, debug.Stack()))
		}
	}()
	fn(ctx, e)
}

// On registers fn to run synchronously in the emitter's goroutine after commit
// for every event matching pattern (an exact "<topic>.<action>", "<topic>.*",
// or "*"), in registration order. Handlers receive the outermost transaction's
// base context (with request values and without any active transaction, so fn
// may open a transaction of its own). Handlers of different requests run
// concurrently and must be safe for concurrent use. Events emitted with fn's
// ctx while the current event's handlers are running (including after a
// transaction inside fn commits before fn returns) are queued and delivered
// breadth-first after the current event's handlers finish; events emitted from
// a goroutine after fn returns are delivered as a new top-level emit. An
// invalid pattern or a nil fn records a registration mistake on the app.
func (b *Bus) On(pattern string, fn func(ctx context.Context, e Event)) {
	if b == nil {
		return
	}
	if fn == nil {
		if b.app != nil {
			b.app.Mistake("events.On for %q was given a nil handler; pass a function.", pattern)
		}
		return
	}
	if !validPattern(pattern) {
		if b.app != nil {
			b.app.Mistake("events.On was given the pattern %q; write <topic>.<action>, <topic>.* or *.", pattern)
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

// Topic declares the permission required to subscribe to topic: a
// "resource:action" permission in lower case, or events.Public for a topic
// anyone may subscribe to. An empty or malformed permission, or declaring a
// topic twice with different permissions, records a registration mistake on the
// app.
func (b *Bus) Topic(topic, permission string) {
	if b == nil {
		return
	}
	b.declareTopic(topic, permission, false)
}

func (b *Bus) declareTopic(topic, permission string, fromRes bool) {
	if !topicNamePattern.MatchString(topic) {
		if b.app != nil {
			b.app.Mistake("events.Topic was given the topic %q; use lower-case letters, digits and _.", topic)
		}
		return
	}
	if permission != Public && !permissionPattern.MatchString(permission) {
		if b.app != nil {
			b.app.Mistake("events.Topic for %q has the permission %q; write resource:action in lower case, such as products:read, or events.Public.", topic, permission)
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
		if fromRes {
			b.app.Mistake("data.Resource declared the topic %q with permission %q and again with %q; give the resources on that table the same list permission.", topic, prev, permission)
		} else {
			b.app.Mistake("events.Topic declared the topic %q with permission %q and again with %q; declare each topic with one permission.", topic, prev, permission)
		}
	}
}

// Permission returns the permission declared for topic (or events.Public), and
// whether topic was declared.
func (b *Bus) Permission(topic string) (string, bool) {
	if b == nil {
		return "", false
	}
	b.drainPending()
	b.mu.Lock()
	perm, ok := b.topics[topic]
	b.mu.Unlock()
	return perm, ok
}

// Subscribe returns a 64-event channel receiving events for topics, and an
// idempotent function to unsubscribe, which closes the channel and removes the
// subscriber. The channel is also closed if the subscriber falls 64 events
// behind.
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
// Expired slots are cleared from the head of the ring.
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
	for b.ringCount > 0 {
		oldest := b.ring[b.ringHead]
		if !oldest.At.Before(cutoff) {
			break
		}
		b.ring[b.ringHead] = Event{}
		b.ringHead = (b.ringHead + 1) % ringSize
		b.ringCount--
	}
	expiredOrDropped := b.nextID - uint64(b.ringCount)
	if id == 0 {
		if expiredOrDropped > 0 {
			return nil, false
		}
		out := make([]Event, b.ringCount)
		for i := 0; i < b.ringCount; i++ {
			out[i] = b.ring[(b.ringHead+i)%ringSize]
		}
		return out, true
	}
	if id < expiredOrDropped {
		return nil, false
	}
	var out []Event
	for i := 0; i < b.ringCount; i++ {
		e := b.ring[(b.ringHead+i)%ringSize]
		if e.ID > id {
			out = append(out, e)
		}
	}
	return out, true
}
