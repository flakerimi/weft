package data

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/flakerimi/weft/warp"
)

// Busy is true for the 503 a busy database answers, wrapped or not, and for
// nothing else, another 503 included.
func TestBusyReportsTheDatabases503(t *testing.T) {
	busy := unavailable(context.Background(), sqlite{}, errors.New("database is locked"))
	for _, c := range []struct {
		err  error
		want bool
	}{
		{busy, true},
		{fmt.Errorf("auth: %w", busy), true},
		{nil, false},
		{errors.New("database is locked"), false}, // the driver's own, not yet the 503
		{warp.Unavailable("The server is busy sending mail; try again in a moment."), false},
		{errStopping, false},
	} {
		if got := Busy(c.err); got != c.want {
			t.Errorf("Busy(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}
