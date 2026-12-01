// Package livehook holds the heartbeat and write-deadline hooks warp/live
// calls in tests. It is internal, so only github.com/flakerimi/weft and the
// modules under that path (such as dbtest) can import it, and an app never can.
package livehook

import (
	"sync"
	"time"
)

var (
	mu              sync.Mutex
	heartbeats      = map[any]time.Duration{}
	writeDeadlines  = map[any]time.Duration{}
	afterSubscribes = map[any]func(){}
)

// SetHeartbeat replaces the heartbeat interval on app (a *warp.App); values <= 0
// clear it so the 25-second default is used.
func SetHeartbeat(app any, d time.Duration) {
	mu.Lock()
	defer mu.Unlock()
	if d <= 0 {
		delete(heartbeats, app)
		return
	}
	heartbeats[app] = d
}

// Heartbeat returns the heartbeat interval SetHeartbeat set for app, or 0.
func Heartbeat(app any) time.Duration {
	mu.Lock()
	defer mu.Unlock()
	return heartbeats[app]
}

// SetWriteDeadline replaces the per-write deadline on app (a *warp.App); values
// <= 0 clear it so the 10-second default is used.
func SetWriteDeadline(app any, d time.Duration) {
	mu.Lock()
	defer mu.Unlock()
	if d <= 0 {
		delete(writeDeadlines, app)
		return
	}
	writeDeadlines[app] = d
}

// WriteDeadline returns the per-write deadline SetWriteDeadline set for app, or 0.
func WriteDeadline(app any) time.Duration {
	mu.Lock()
	defer mu.Unlock()
	return writeDeadlines[app]
}

// SetAfterSubscribe registers a test hook on app (a *warp.App) that runs once
// right after a stream subscribes to the event bus and before it reads Since.
func SetAfterSubscribe(app any, fn func()) {
	mu.Lock()
	defer mu.Unlock()
	if fn == nil {
		delete(afterSubscribes, app)
		return
	}
	afterSubscribes[app] = fn
}

// RunAfterSubscribe runs and clears the hook SetAfterSubscribe registered for app.
func RunAfterSubscribe(app any) {
	mu.Lock()
	fn := afterSubscribes[app]
	delete(afterSubscribes, app)
	mu.Unlock()
	if fn != nil {
		fn()
	}
}
