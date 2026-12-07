package contact

import (
	"fmt"
	"testing"
	"time"
)

// One client gets its own few an hour, and many clients together get no more
// than the total: the mail queue the login's links share never takes more.
func TestLimiter(t *testing.T) {
	start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	l := newLimiter(5, 50)
	for i := range 5 {
		if !l.take("a", start) {
			t.Fatalf("enquiry %d from one client was refused, want 5 an hour", i+1)
		}
	}
	if l.take("a", start) {
		t.Fatal("a sixth enquiry from one client in the hour was taken")
	}
	taken := 5
	for i := range 100 {
		if l.take(fmt.Sprintf("client %d", i), start.Add(time.Minute)) {
			taken++
		}
	}
	if taken != 50 {
		t.Fatalf("many clients sent %d enquiries in the hour, want 50 in all", taken)
	}
	if !l.take("someone new", start.Add(time.Hour)) {
		t.Fatal("an enquiry an hour later was refused")
	}
	if !l.take("a", start.Add(time.Hour)) {
		t.Fatal("the first client was still refused an hour later")
	}
}
