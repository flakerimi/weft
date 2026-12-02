---
title: Live data
description: The events and live modules - after-commit events on an in-process bus, server-sent events at GET /api/live with permission checks and replay, and useLive, useLiveSeries and DataTable's live prop in Vue.
side: warp
order: 31
---

On this page you learn how an app streams changes to the browser as they happen: `warp/events` is an in-process bus that delivers events only after a transaction commits, stores emit to it automatically, `warp/live` streams subscribed topics over server-sent events at `GET /api/live` checked against the session's permissions, and in Vue `DataTable`, `useLive` and `useLiveSeries` share one `EventSource` per page.

## Setting it up

An app `weft create` makes lists `events.Module()` before `auth.Module()`, and `live.Module()` after it, in `app/modules.go`. `events` has no settings; `live` reads two from `.env`:

| Key | What it is | Default |
| --- | --- | --- |
| `LIVE` | `on` serves `GET /api/live`; `off` registers no route | `on` |
| `LIVE_MAX_STREAMS` | Maximum open streams at once (`1` to `100000`); more answer 503 | `1000` |

## The event bus (`warp/events`)

Every store created with `data.NewStore` emits to the app's bus after its transaction commits:

- `<table>.created`, `<table>.updated` and `<table>.deleted` (including soft delete on `data.SoftRecord`) with `{"id": n}`;
- `<table>.changed` with `{"count": n}` after `DeleteBy` or `DeleteBefore` deletes rows.

A transaction that rolls back emits nothing. `data.Resource` declares its store's table as a topic on the bus with the permission of its `list` route (`"products:read"`, or `events.Public` when `list` has no permission), whether `events.Module()` is listed before or after the resource.

Your own modules can declare topics, emit events and subscribe in Go through `events.For(app)`:

```go
func (module) Register(app *warp.App) error {
	bus := events.For(app)
	bus.Topic("sales", "sales:read") // or events.Public
	bus.On("sales.*", func(ctx context.Context, e events.Event) {
		// runs after commit; panics are recovered and logged
	})
	return nil
}

// inside a handler or a db.Tx transaction:
err := events.For(app).Emit(ctx, "sales.recorded", map[string]any{"total": 42.5})
```

- **Names and topics:** an event name is `<topic>.<action>` (`^[a-z0-9_]+\.[a-z0-9_]+$`), and its topic is the prefix before the dot. A payload marshals to at most 64 KB of JSON.
- **Permissions:** `bus.Topic(topic, permission)` declares a topic in `Register`, taking a `"resource:action"` permission or `events.Public`. Declaring a topic twice with different permissions, or calling `Topic` or `On` after `Start`, records a registration mistake on `app`.
- **After commit:** `Emit` inside `db.Tx` waits until the outer transaction commits; `EmitFor(ctx, owner, name, data)` defers to a specific commit-hook owner. A handler registered with `On` (matching `"*"`, `"<topic>.*"` or `"<topic>.<action>"`) runs synchronously on commit with the outer context (no transaction), and events emitted from inside a handler are queued in breadth-first order up to depth 64.
- **The replay ring:** the bus keeps a random 8-hex-character boot id and a ring of the last 1000 events or 5 minutes, whichever is fewer. Wire event ids are `<boot>-<id>`. Events are hints, not a durable log, and are never replayed from the database.

## Server-sent events (`GET /api/live`)

`live.Module()` mounts `GET /api/live?topic=<name>&last=<boot>-<id>` with `warp.Streaming()`, exempting it from `middleware`'s 30 s request timeout and ending open streams at once when the app stops:

- **Checks at open:** a request for more than 32 topics, or one longer than 128 characters, answers 400 before anything is looked up; with no `topic=`, or a topic the bus did not declare, it answers 404. For every non-public topic it calls `auth.Check(r, perm)`, answering 401 or 403 in the error shape before opening the stream. Past `LIVE_MAX_STREAMS` it answers 503.
- **Initial cursor and replay:** the stream begins with `retry: 3000`, `id: <boot>-<cursor>`, `event: ready` and `data: {}`. When the client sends `Last-Event-ID` (preferred) or `last=<boot>-<id>`, and `<boot>` matches and `<id>` is still in the ring, missed events for the requested topics are replayed in order. When `<boot>` differs (the server restarted) or `<id>` fell out of the ring, the server sends one `event: reset` (`data: {}`) at the current head so the client re-reads its data.
- **Heartbeats and revocation:** every 25 seconds the stream writes `: ping\n\n` and re-runs `auth.Check` for every subscribed topic. If the user signed out in another tab, or their role was lowered so they no longer hold a topic's permission, the stream closes within one heartbeat. A subscriber whose 64-event buffer overflows, or whose write takes longer than 10 seconds, is closed too.

## In Vue

Every component on a page that uses live data shares one `EventSource` to `/api/live` for the union of their topics, opened a microtask after mount and closed when the last subscriber unmounts.

On a `DataTable`, pass `live` (which `weft scaffold` writes automatically):

```vue
<DataTable :resource="api.products" perm="products" live="products" :schema="schema.ProductInput" :columns="columns" />
```

When `products.created`, `.updated`, `.deleted`, `.changed` or `reset` arrives, the table re-reads its current page quietly (`refresh({ quiet: true })`), throttled to once per 300 ms, keeping its page, sort, search, filters and selection without dimming the rows.

For custom islands and charts, import `useLive` or `useLiveSeries` from `@weft/ui`:

```ts
import { useLive, useLiveSeries } from '@weft/ui'

// Any store topic ('products') or single event ('sales.recorded'), or an array of them:
const { connected } = useLive('products', (e) => {
  console.log(e.id, e.name, e.data)
}, {
  onReset: () => { /* re-read initial data after a server restart or gap */ },
})

// A rolling series of the newest max (default 100) { t, v } points:
const { points } = useLiveSeries('sales.recorded', (e) => (e.data as { total: number }).total, { max: 60 })
```

If `/api/live` answers 401 or 403, `useLive` calls `sessionEnded()` and stops reconnecting; on 404 it logs a warning and stops; on 503 or a network drop it reconnects with `last=<boot>-<id>` after 1, 2, 4, then 8 seconds.

## Everything they export

```go
package events // github.com/flakerimi/weft/warp/events

const Public = "public"

type Event struct {
	ID    uint64
	Boot  string
	Name  string
	Topic string
	Data  json.RawMessage
	At    time.Time
}
func (e Event) WireID() string

type Bus struct{ /* unexported */ }
func Module() warp.Module
func For(app *warp.App) *Bus
func DeclareResourceTopic(app *warp.App, topic, permission string)
func (b *Bus) Topic(topic, permission string)
func (b *Bus) On(pattern string, fn func(ctx context.Context, e Event))
func (b *Bus) Emit(ctx context.Context, name string, data any) error
func (b *Bus) EmitFor(ctx context.Context, owner any, name string, data any) error
func (b *Bus) Subscribe(topics []string) (ch <-chan Event, cancel func())
func (b *Bus) Since(lastID uint64) (events []Event, ok bool)
func (b *Bus) Permission(topic string) (perm string, ok bool)
func (b *Bus) Boot() string
func (b *Bus) Head() uint64
func (b *Bus) HeadWireID() string
func (b *Bus) ParseWireID(wire string) (uint64, bool)

package live // github.com/flakerimi/weft/warp/live

func Module() warp.Module
```
