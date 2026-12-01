package live_test

import (
	"context"
	"strings"
	"testing"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/events"
	"github.com/flakerimi/weft/warp/live"
)

func TestLiveModuleNeedsEventsAndChecksSettings(t *testing.T) {
	// Missing events.Module() records a registration mistake.
	noEvents := warp.New(warp.Config{})
	noEvents.Use(live.Module())
	if err := noEvents.Err(); err == nil || !strings.Contains(err.Error(), `"live" needs the "events" module`) {
		t.Fatalf("live without events: Err() = %v, want missing events module mistake", err)
	}

	// Bad LIVE setting fails at Start.
	for _, bad := range []string{"yes", "true", "1", "disabled"} {
		app := warp.New(warp.ConfigFrom(map[string]string{"LIVE": bad}))
		app.Use(events.Module(), live.Module())
		if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "LIVE") {
			t.Fatalf("LIVE=%q Start = %v, want LIVE error", bad, err)
		}
	}

	// Bad LIVE_MAX_STREAMS setting fails at Start.
	for _, bad := range []string{"0", "-1", "abc", "100001"} {
		app := warp.New(warp.ConfigFrom(map[string]string{"LIVE_MAX_STREAMS": bad}))
		app.Use(events.Module(), live.Module())
		if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "LIVE_MAX_STREAMS") {
			t.Fatalf("LIVE_MAX_STREAMS=%q Start = %v, want LIVE_MAX_STREAMS error", bad, err)
		}
	}

	// Good settings succeed.
	app := warp.New(warp.ConfigFrom(map[string]string{"LIVE": "on", "LIVE_MAX_STREAMS": "50"}))
	app.Use(events.Module(), live.Module())
	if err := app.Start(context.Background()); err != nil {
		t.Fatalf("valid live Start = %v", err)
	}
	_ = app.Stop(context.Background())
}
