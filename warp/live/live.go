// Package live streams an app's events to the browser as server-sent events at
// GET /api/live, checked against the session's permissions when opened and at
// every heartbeat.
package live

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/flakerimi/weft/internal/livehook"
	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/auth"
	"github.com/flakerimi/weft/warp/events"
)

const (
	defaultMaxStreams    = 1000
	maxAllowedStreams    = 100_000
	defaultHeartbeat     = 25 * time.Second
	defaultWriteDeadline = 10 * time.Second
)

type module struct {
	app        *warp.App
	bus        *events.Bus
	maxStreams int64
	active     atomic.Int64
}

// Module returns the live module, named "live", which needs the events module
// before it.
//
// Settings in .env:
//   - LIVE: "on" (the default when unset) or "off" (registers no route).
//   - LIVE_MAX_STREAMS: maximum open streams at once (default 1000, from 1 to 100000);
//     requests past the cap answer 503.
//
// Route:
//   - GET /api/live?topic=<name>&last=<boot>-<id> (or with the Last-Event-ID header,
//     which takes precedence over last=). It answers 404 when no topic is asked for
//     or a topic is undeclared, 401 or 403 when auth.Check refuses any topic, and
//     503 past LIVE_MAX_STREAMS. Otherwise it streams text/event-stream:
//     "retry: 3000\nid: <boot>-<cursor>\n\n" first (where <cursor> is the client's
//     own last id when replaying from inside the ring, or the current head id
//     otherwise), missed events in order or one
//     "id: <boot>-<head>\nevent: reset\ndata: {}\n\n" when the last ID is from
//     another boot or outside the ring, live events as "id: <boot>-<id>\nevent: <name>\ndata: <json>\n\n",
//     and ": ping\n\n" every 25 seconds. A stream closes when a heartbeat's
//     permission check fails, when the subscriber's 64-event buffer overflows,
//     when a write exceeds its 10-second deadline, or at once when the app stops.
func Module() warp.Module {
	return &module{
		maxStreams: defaultMaxStreams,
	}
}

func (m *module) Name() string { return "live" }

func (m *module) Register(app *warp.App) error {
	m.app = app
	m.bus = warp.Need[*events.Bus](app, "events")
	if strings.EqualFold(strings.TrimSpace(app.Config().Get("LIVE")), "off") {
		return nil
	}
	app.Handle("GET /live", http.HandlerFunc(m.serve), warp.Name("stream"), warp.Streaming())
	return nil
}

func (m *module) Start(ctx context.Context) error {
	cfg := m.app.Config()
	errLive := readLive(cfg.Get("LIVE"))
	maxS, errMax := readMaxStreams(cfg.Get("LIVE_MAX_STREAMS"))
	if err := errors.Join(errLive, errMax); err != nil {
		return err
	}
	m.maxStreams = int64(maxS)
	return nil
}

func readLive(v string) error {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "on", "off":
		return nil
	}
	return fmt.Errorf("LIVE is %q; set it to on or off in .env.", v)
}

func readMaxStreams(v string) (int, error) {
	s := strings.TrimSpace(v)
	if s == "" {
		return defaultMaxStreams, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || strconv.Itoa(n) != s || n < 1 || n > maxAllowedStreams {
		return 0, fmt.Errorf("LIVE_MAX_STREAMS is %q; set it to a whole number from 1 to %d, such as 1000, in .env.", v, maxAllowedStreams)
	}
	return n, nil
}

// What one request to /api/live may ask for.
const (
	maxTopics    = 32
	maxTopicLen  = 128
	tooMuchAsked = "Ask /api/live for at most 32 topics, each at most 128 characters long."
)

func (m *module) checkTopics(r *http.Request, topics []string) error {
	if len(topics) == 0 {
		return warp.NotFound("No topic was asked for; add ?topic=<name> to /api/live.")
	}
	for _, t := range topics {
		perm, ok := m.bus.Permission(t)
		if !ok {
			return warp.NotFound(fmt.Sprintf("No topic is named %q; ask for one the app declares, such as a resource's table.", t))
		}
		if perm != events.Public {
			if _, err := auth.Check(r, perm); err != nil {
				return err
			}
		}
	}
	return nil
}

// parseLastID reads the last seen wire event ID, preferring the Last-Event-ID
// header sent by a browser's automatic reconnect over the ?last= query
// parameter used when opening a fresh EventSource.
func (m *module) parseLastID(r *http.Request) (id uint64, hasLast, valid bool) {
	raw := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("last"))
	}
	if raw == "" {
		return 0, false, false
	}
	id, ok := m.bus.ParseWireID(raw)
	return id, true, ok
}

func (m *module) serve(w http.ResponseWriter, r *http.Request) {
	// Bounded before any topic is looked up or any permission checked: a
	// request may not make the server do unbounded work for one stream.
	rawTopics := r.URL.Query()["topic"]
	if len(rawTopics) > maxTopics {
		warp.WriteError(w, r, warp.BadRequest(tooMuchAsked))
		return
	}
	var topics []string
	seen := make(map[string]bool, len(rawTopics))
	for _, t := range rawTopics {
		t = strings.TrimSpace(t)
		if len(t) > maxTopicLen {
			warp.WriteError(w, r, warp.BadRequest(tooMuchAsked))
			return
		}
		if t != "" && !seen[t] {
			seen[t] = true
			topics = append(topics, t)
		}
	}
	if err := m.checkTopics(r, topics); err != nil {
		warp.WriteError(w, r, err)
		return
	}

	limit := m.maxStreams
	if limit <= 0 {
		limit = defaultMaxStreams
	}
	cur := m.active.Add(1)
	defer m.active.Add(-1)
	if cur > limit {
		warp.WriteError(w, r, warp.Unavailable("Too many live streams are open; try again in a moment."))
		return
	}

	ch, unsub := m.bus.Subscribe(topics)
	defer unsub()
	livehook.RunAfterSubscribe(m.app)

	headWire := m.bus.HeadWireID()
	firstWire := headWire
	lastID, hasLast, validLast := m.parseLastID(r)
	var replayed []events.Event
	sendReset := false
	var maxReplayed uint64
	if hasLast {
		if !validLast {
			sendReset = true
		} else {
			evs, ok := m.bus.Since(lastID)
			if !ok {
				sendReset = true
			} else {
				if boot := m.bus.Boot(); boot != "" {
					firstWire = boot + "-" + strconv.FormatUint(lastID, 10)
				}
				topicSet := make(map[string]bool, len(topics))
				for _, t := range topics {
					topicSet[t] = true
				}
				for _, e := range evs {
					if topicSet[e.Topic] {
						replayed = append(replayed, e)
					}
					if e.ID > maxReplayed {
						maxReplayed = e.ID
					}
				}
			}
		}
	}

	wd := livehook.WriteDeadline(m.app)
	if wd <= 0 {
		wd = defaultWriteDeadline
	}

	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	writeChunk := func(s string) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(wd))
		if _, err := io.WriteString(w, s); err != nil {
			return false
		}
		if err := rc.Flush(); err != nil {
			return false
		}
		_ = rc.SetWriteDeadline(time.Time{})
		return true
	}

	firstFrame := "retry: 3000\n"
	if firstWire != "" {
		firstFrame += "id: " + firstWire + "\n"
	}
	firstFrame += "event: ready\ndata: {}\n\n"
	if !writeChunk(firstFrame) {
		return
	}
	if sendReset {
		resetWire := m.bus.HeadWireID()
		resetFrame := ""
		if resetWire != "" {
			resetFrame += "id: " + resetWire + "\n"
		}
		resetFrame += "event: reset\ndata: {}\n\n"
		if !writeChunk(resetFrame) {
			return
		}
	} else {
		for _, e := range replayed {
			if !writeChunk(formatEvent(e)) {
				return
			}
		}
	}

	hb := livehook.Heartbeat(m.app)
	if hb <= 0 {
		hb = defaultHeartbeat
	}
	ticker := time.NewTicker(hb)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-ch:
			if !ok {
				return
			}
			if !sendReset && e.ID <= maxReplayed {
				continue
			}
			if !writeChunk(formatEvent(e)) {
				return
			}
		case <-ticker.C:
			if err := m.checkTopics(r, topics); err != nil {
				return
			}
			if !writeChunk(": ping\n\n") {
				return
			}
		}
	}
}

func formatEvent(e events.Event) string {
	return "id: " + e.WireID() + "\nevent: " + e.Name + "\ndata: " + string(e.Data) + "\n\n"
}
