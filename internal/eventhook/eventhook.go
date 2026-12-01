// Package eventhook holds the clock and inspection hooks warp/events calls in tests.
// It is internal, so only github.com/flakerimi/weft and the modules under that
// path (such as dbtest) can import it, and an app never can.
package eventhook

import (
	"sync"
	"time"
)

var (
	mu             sync.Mutex
	clocks         = map[any]func() time.Time{}
	ringInspector  func(any) []uint64
	pendingAdder   func(app any, topic, permission string)
	pendingDrainer func(app any) [][2]string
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

// SetRingInspector registers the package-level function that returns the IDs
// in every slot of a bus's backing ring array without retaining any bus.
func SetRingInspector(fn func(b any) []uint64) {
	mu.Lock()
	defer mu.Unlock()
	ringInspector = fn
}

// RingSlotIDs returns the IDs in every slot of b's backing ring array.
func RingSlotIDs(b any) []uint64 {
	mu.Lock()
	fn := ringInspector
	mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(b)
}

// SetPendingTopicHooks registers the functions warp provides to record and
// drain pending resource topic declarations on an *warp.App.
func SetPendingTopicHooks(add func(app any, topic, permission string), drain func(app any) [][2]string) {
	mu.Lock()
	defer mu.Unlock()
	pendingAdder = add
	pendingDrainer = drain
}

// AddPendingTopic records a pending resource topic declaration on app.
func AddPendingTopic(app any, topic, permission string) {
	mu.Lock()
	fn := pendingAdder
	mu.Unlock()
	if fn != nil {
		fn(app, topic, permission)
	}
}

// DrainPendingTopics returns and clears pending resource topic declarations on app.
func DrainPendingTopics(app any) [][2]string {
	mu.Lock()
	fn := pendingDrainer
	mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(app)
}
