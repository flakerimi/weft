// Package middleware is what a Warp app puts around its requests when the
// middleware module is listed: security headers on every answer, one log
// line per request, a per-request timeout on non-streaming routes, and a
// rate limit per client on the API.
//
// It is configured in .env, read when the app starts: LOG is text (the
// default), json or off, the format of the request log and, once the app
// has started, of every line slog's default and the standard logger write;
// RATE_LIMIT is how many API requests a client may send, as 300/m (the
// default), 20/s or 5000/h, or off; REQUEST_TIMEOUT is how long a
// non-streaming request may run, as 30s (the default) from 1s to 3600s, or
// off.
package middleware

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/flakerimi/weft/warp"
)

// Option changes the middleware module.
type Option func(*module)

// Module is the middleware module, named "middleware", which needs no other.
// Registering puts the security headers, the request log and the request
// timeout around every request the app answers, its pages and files as well
// as its API, and the rate limit around the API alone, and reads nothing; its
// Start reads LOG, RATE_LIMIT and REQUEST_TIMEOUT. List it first in
// app/modules.go, so the lines the other modules write at their start are in
// its format too.
func Module(opts ...Option) warp.Module {
	m := newModule(time.Now)
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// newModule is a module whose rate limit reads the clock now.
func newModule(now func() time.Time) *module { return &module{out: os.Stderr, now: now} }

type module struct {
	app *warp.App
	out io.Writer        // where the log goes
	now func() time.Time // the rate limit's clock

	// Set by Start.
	requests   *slog.Logger  // nil while there is no request log
	limit      *limiter      // nil while there is no rate limit
	timeout    time.Duration // 0 when Start has not run or REQUEST_TIMEOUT=off
	timeoutSet bool          // true once Start has set timeout
}

// The per-request timeout middleware puts on every request that is not on a
// route marked with warp.Streaming when REQUEST_TIMEOUT is unset; a test
// shortens it.
var requestTimeout = 30 * time.Second

func (m *module) Name() string { return "middleware" }

func (m *module) Register(app *warp.App) error {
	m.app = app
	app.WrapAll(m.headers)
	app.WrapAll(m.logRequests)
	app.WrapAll(m.timeoutRequests)
	app.Wrap(m.limitRequests)
	return nil
}

// timeoutRequests gives a request that is not on a Streaming route a context
// that ends after REQUEST_TIMEOUT (default requestTimeout).
func (m *module) timeoutRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if warp.IsStreamingRequest(r) {
			next.ServeHTTP(w, r)
			return
		}
		d := requestTimeout
		if m.timeoutSet {
			d = m.timeout
		}
		if d <= 0 {
			next.ServeHTTP(w, r)
			return
		}
		secs := max(1, int(d/time.Second))
		cause := warp.Unavailable(fmt.Sprintf("The request took longer than %d s; try again, or ask for less at once.", secs))
		ctx, cancel := context.WithTimeoutCause(r.Context(), d, cause)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func readTimeout(v string) (time.Duration, error) {
	s := strings.ToLower(strings.TrimSpace(v))
	switch s {
	case "":
		return requestTimeout, nil
	case "off":
		return 0, nil
	}
	bad := fmt.Errorf("REQUEST_TIMEOUT is %q; set it in seconds from 1s to 3600s, such as 30s, or off in .env.", v)
	num, ok := strings.CutSuffix(s, "s")
	n, err := strconv.Atoi(num)
	if !ok || err != nil || strconv.Itoa(n) != num || n < 1 || n > 3600 {
		return 0, bad
	}
	return time.Duration(n) * time.Second, nil
}

// Start reads LOG, RATE_LIMIT and REQUEST_TIMEOUT, a mistake in each its own
// sentence, and, unless LOG is off, makes the request log and slog's default
// that format, on the same writer.
func (m *module) Start(ctx context.Context) error {
	cfg := m.app.Config()
	format, errLog := readLog(cfg.Get("LOG"))
	r, errRate := readRate(cfg.Get("RATE_LIMIT"))
	d, errTimeout := readTimeout(cfg.Get("REQUEST_TIMEOUT"))
	if err := errors.Join(errLog, errRate, errTimeout); err != nil {
		return err
	}
	if r != nil {
		m.limit = newLimiter(m.now, *r)
	}
	m.timeout = d
	m.timeoutSet = true
	if format != "off" {
		m.requests = logger(format, m.out)
		takeDefault(m.requests)
	}
	return nil
}

// Stop gives slog's default to the newest app still running, or, when none
// is, puts it and the standard logger back as the first Start found them.
func (m *module) Stop(ctx context.Context) error {
	if m.requests != nil {
		giveBack(m.requests)
	}
	return nil
}
