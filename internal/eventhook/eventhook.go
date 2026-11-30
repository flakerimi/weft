// Package eventhook holds the clock hook warp/events calls in tests.
// It is internal, so only github.com/flakerimi/weft and the modules under that
// path (such as dbtest) can import it, and an app never can.
package eventhook

import (
	"sync"
	"time"
)

var (
	mu     sync.Mutex
	clocks = map[any]func() time.Time{}
)

// SetClock replaces the clock the bus b (an *events.Bus) stamps events and
// measures its ring's 5-minute window by; nil clears it.
func SetClock(b any, now func() time.Time) {
	mu.Lock()
	defer mu.Unlock()
	if now == nil {
		delete(clocks, b)
		return
	}
	clocks[b] = now
}

// Clock returns the clock SetClock set for b, or nil.
func Clock(b any) func() time.Time {
	mu.Lock()
	defer mu.Unlock()
	return clocks[b]
}
