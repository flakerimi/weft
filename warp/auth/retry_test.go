package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/flakerimi/weft/warp"
)

// Work after the answer runs again while the database is busy, and only
// then: a deadlock on MySQL rolls one transaction back whole.
func TestRetryBusy(t *testing.T) {
	busy := warp.Unavailable("The database is busy; try again in a moment.") // data's 503
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		fails []error
		runs  int
		want  error
	}{
		{"busy twice", []error{busy, busy}, 3, nil},
		{"busy always", []error{busy, busy, busy, busy, busy, busy, busy}, busyTries, busy},
		{"another error", []error{errors.New("no mail")}, 1, errors.New("no mail")},
		{"another 503", []error{warp.Unavailable(errMailBusy)}, 1, warp.Unavailable(errMailBusy)},
	} {
		runs := 0
		err := retryBusy(ctx, func(context.Context) error {
			runs++
			if runs <= len(c.fails) {
				return c.fails[runs-1]
			}
			return nil
		})
		if runs != c.runs || (err == nil) != (c.want == nil) || (err != nil && err.Error() != c.want.Error()) {
			t.Errorf("%s: ran %d times and returned %v, want %d and %v", c.name, runs, err, c.runs, c.want)
		}
	}
	// A context that has ended stops the waiting.
	ended, cancel := context.WithCancel(ctx)
	cancel()
	runs := 0
	if err := retryBusy(ended, func(context.Context) error { runs++; return busy }); err != busy || runs != 1 {
		t.Errorf("with an ended context: ran %d times, returned %v", runs, err)
	}
}
