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
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/auth"
	"github.com/flakerimi/weft/warp/events"
)

const (
	defaultMaxStreams = 1000
	maxAllowedStreams = 100_000
	defaultHeartbeat  = 25 * time.Second
	writeDeadline     = 10 * time.Second
)

// Option configures the live module.
type Option func(*module)

// Heartbeat sets the interval between ": ping" heartbeats and permission
// re-checks, for a test; values <= 0 use the 25-second default.
func Heartbeat(d time.Duration) Option {
	return func(m *module) {
		if d > 0 {
			m.heartbeat = d
		}
	}
}

type module struct {
	app        *warp.App
	bus        *events.Bus
	heartbeat  time.Duration
	maxStreams int64
	active     atomic.Int64
}

// Module returns the live module, named "live", which needs the events module.
func Module(opts ...Option) warp.Module {
	m := &module{
		heartbeat:  defaultHeartbeat,
		maxStreams: defaultMaxStreams,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	return m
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

func (m *module) checkTopics(r *http.Request, topics []string) error {
	if len(topics) == 0 {
		return warp.NotFound("No topic was asked for.")
	}
	for _, t := range topics {
		perm, ok := m.bus.Permission(t)
		if !ok {
			return warp.NotFound(fmt.Sprintf("No topic is named %q.", t))
		}
		if perm != events.Public {
			if _, err := auth.Check(r, perm); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *module) parseLastID(r *http.Request) (id uint64, hasLast, valid bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("last"))
	if raw == "" {
		raw = strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	}
	if raw == "" {
		return 0, false, false
	}
	id, ok := m.bus.ParseWireID(raw)
	return id, true, ok
}

func (m *module) serve(w http.ResponseWriter, r *http.Request) {
	rawTopics := r.URL.Query()["topic"]
	var topics []string
	for _, t := range rawTopics {
		t = strings.TrimSpace(t)
		if t != "" && !slices.Contains(topics, t) {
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

	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	writeChunk := func(s string) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(writeDeadline))
		if _, err := io.WriteString(w, s); err != nil {
			return false
		}
		if err := rc.Flush(); err != nil {
			return false
		}
		_ = rc.SetWriteDeadline(time.Time{})
		return true
	}

	if !writeChunk("retry: 3000\n\n") {
		return
	}
	if sendReset {
		if !writeChunk("event: reset\ndata: {}\n\n") {
			return
		}
	} else {
		for _, e := range replayed {
			if !writeChunk(formatEvent(e)) {
				return
			}
		}
	}

	hb := m.heartbeat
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
