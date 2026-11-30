// Package eventhook holds the clock and inspection hooks warp/events calls in tests.
// It is internal, so only github.com/flakerimi/weft and the modules under that
// path (such as dbtest) can import it, and an app never can.
package eventhook

import (
	"sync"
	"time"
)

var (
	mu       sync.Mutex
	clocks   = map[any]func() time.Time{}
	ringIDs  = map[any]func() []uint64{}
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

// RegisterRingIDs registers a test inspection callback returning the IDs in
// every slot of the bus's backing ring array.
func RegisterRingIDs(b any, fn func() []uint64) {
	mu.Lock()
	defer mu.Unlock()
	if fn == nil {
		delete(ringIDs, b)
		return
	}
	ringIDs[b] = fn
}

// RingSlotIDs returns the IDs in every slot of b's backing ring array.
func RingSlotIDs(b any) []uint64 {
	mu.Lock()
	fn := ringIDs[b]
	mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn()
}
