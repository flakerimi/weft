package middleware

import (
	"context"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/warptest"
)

// securityHeaders are the headers every answer carries over HTTP.
var securityHeaders = map[string]string{
	"X-Content-Type-Options":     "nosniff",
	"Referrer-Policy":            "same-origin",
	"X-Frame-Options":            "DENY",
	"Content-Security-Policy":    "frame-ancestors 'none'; base-uri 'self'; object-src 'none'; form-action 'self'",
	"Cross-Origin-Opener-Policy": "same-origin",
}

// site is a page build of a single-page app: index.html and a file.
var site = fstest.MapFS{"index.html": {Data: []byte("<p>page</p>")}, "robots.txt": {Data: []byte("User-agent: *\n")}}

// run serves app and dist through Run on a port of its own until the test
// ends, and returns its address.
func run(t *testing.T, app *warp.App, dist fs.FS) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- app.Run(ctx, ln, dist) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Run: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("Run did not return")
		}
	})
	return "http://" + ln.Addr().String()
}

// get sends a request and returns the answer, its body read.
func get(t *testing.T, method, url string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp
}

// apiApp is an app with the middleware module and a route at /api/x.
func apiApp(vars map[string]string, opts ...Option) *warp.App {
	app := warp.New(warp.ConfigFrom(vars))
	app.Use(Module(append([]Option{LogTo(io.Discard)}, opts...)...))
	app.Handle("GET /x", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "x") }))
	app.Handle("GET /framed", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		io.WriteString(w, "framed")
	}))
	return app
}

func TestHeadersOnEveryAnswer(t *testing.T) {
	url := run(t, apiApp(nil), site)
	for _, c := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/", 200}, {"GET", "/robots.txt", 200}, {"GET", "/api/x", 200},
		{"GET", "/api/nothing", 404}, {"POST", "/api/x", 405},
	} {
		resp := get(t, c.method, url+c.path)
		if resp.StatusCode != c.status {
			t.Errorf("%s %s answered %d, want %d", c.method, c.path, resp.StatusCode, c.status)
		}
		for k, v := range securityHeaders {
			if got := resp.Header.Get(k); got != v {
				t.Errorf("%s %s has %s %q, want %q", c.method, c.path, k, got, v)
			}
		}
		if hsts := resp.Header.Get("Strict-Transport-Security"); hsts != "" {
			t.Errorf("%s %s over HTTP has Strict-Transport-Security %q", c.method, c.path, hsts)
		}
	}
}

func TestHSTSOnlyOverHTTPS(t *testing.T) {
	plain := warptest.New(t, nil, Module(LogTo(io.Discard)))
	if h := plain.Get("/api/nothing").Header.Get("Strict-Transport-Security"); h != "" {
		t.Errorf("over HTTP the answer has Strict-Transport-Security %q", h)
	}
	// Without TRUST_PROXY, X-Forwarded-Proto is not believed.
	r := httptest.NewRequest("GET", "http://warptest.local/api/nothing", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	if h := plain.Do(r).Header.Get("Strict-Transport-Security"); h != "" {
		t.Errorf("an X-Forwarded-Proto not trusted gives Strict-Transport-Security %q", h)
	}

	proxied := warptest.New(t, map[string]string{"TRUST_PROXY": "on"}, Module(LogTo(io.Discard)))
	r = httptest.NewRequest("GET", "http://warptest.local/api/nothing", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	if h := proxied.Do(r).Header.Get("Strict-Transport-Security"); h != "max-age=31536000" {
		t.Errorf("over HTTPS through a trusted proxy Strict-Transport-Security is %q, want max-age=31536000", h)
	}
}

func TestHandlerMayReplaceAHeader(t *testing.T) {
	url := run(t, apiApp(nil), nil)
	resp := get(t, "GET", url+"/api/framed")
	if got := resp.Header.Values("X-Frame-Options"); len(got) != 1 || got[0] != "SAMEORIGIN" {
		t.Errorf("X-Frame-Options is %q, want the handler's SAMEORIGIN alone", got)
	}
	if got := resp.Header.Get("Referrer-Policy"); got != "same-origin" {
		t.Errorf("Referrer-Policy is %q beside the handler's header", got)
	}
}

func TestOffCostsNothing(t *testing.T) {
	app := warp.New(warp.ConfigFrom(nil))
	app.Handle("GET /x", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "x") }))
	url := run(t, app, site)
	for _, path := range []string{"/", "/robots.txt", "/api/x", "/api/nothing"} {
		resp := get(t, "GET", url+path)
		for k := range securityHeaders {
			if got := resp.Header.Get(k); got != "" {
				t.Errorf("without the module %s has %s %q", path, k, got)
			}
		}
	}
}

func TestModuleName(t *testing.T) {
	if n := Module().Name(); n != "middleware" {
		t.Errorf("Name = %q, want middleware", n)
	}
}

func TestStreamingRouteHasNoTimeout(t *testing.T) {
	was := requestTimeout
	requestTimeout = time.Second
	t.Cleanup(func() { requestTimeout = was })

	app := warp.New(warp.ConfigFrom(map[string]string{"LOG": "off", "RATE_LIMIT": "off"}))
	app.Use(Module(LogTo(io.Discard)))
	app.Handle("GET /stream", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		for range 3 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(time.Second):
			}
			io.WriteString(w, "x")
			rc.Flush()
		}
	}), warp.Streaming())
	warp.Get(app, "/ordinary", func(ctx context.Context, _ warp.None) (string, error) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(2 * time.Second):
			return "ok", nil
		}
	})
	url := run(t, app, nil)

	// Minor 3: An ordinary route that exceeds REQUEST_TIMEOUT answers 503 with
	// the sentence "the request took longer than 1 s; try again, or ask for less at once."
	resp, err := http.Get(url + "/api/ordinary")
	if err != nil {
		t.Fatal(err)
	}
	bOrd, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("ordinary route past 1s timeout answered %d, want 503", resp.StatusCode)
	}
	if !strings.Contains(string(bOrd), "took longer than 1 s; try again, or ask for less at once.") {
		t.Fatalf("ordinary route timeout body = %q", bOrd)
	}

	// A Streaming route still writes at 3 s, and HEAD on it is also exempt.
	sResp, err := http.Get(url + "/api/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer sResp.Body.Close()
	b, _ := io.ReadAll(sResp.Body)
	if sResp.StatusCode != 200 || string(b) != "xxx" {
		t.Fatalf("Streaming route at 3s = %d %q, want 200 \"xxx\"", sResp.StatusCode, b)
	}
	headResp := get(t, "HEAD", url+"/api/stream")
	if headResp.StatusCode != 200 {
		t.Fatalf("HEAD on Streaming GET route = %d, want 200", headResp.StatusCode)
	}

	// REQUEST_TIMEOUT setting is parsed and validated at Start.
	for _, bad := range []string{"0s", "-5s", "3601s", "5m", "30", "fast"} {
		badApp := warp.New(warp.ConfigFrom(map[string]string{"LOG": "off", "RATE_LIMIT": "off", "REQUEST_TIMEOUT": bad}))
		badApp.Use(Module(LogTo(io.Discard)))
		if err := badApp.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "REQUEST_TIMEOUT") {
			t.Fatalf("REQUEST_TIMEOUT=%q Start = %v, want REQUEST_TIMEOUT mistake", bad, err)
		}
	}

	// N2: Test what REQUEST_TIMEOUT's configured value and "off" actually do at runtime.
	// 1. REQUEST_TIMEOUT=2s overrides requestTimeout (1s) so a 1.3s handler succeeds
	//    and a 2.5s handler is cut with 503.
	app2s := warp.New(warp.ConfigFrom(map[string]string{"LOG": "off", "RATE_LIMIT": "off", "REQUEST_TIMEOUT": "2s"}))
	app2s.Use(Module(LogTo(io.Discard)))
	warp.Get(app2s, "/medium", func(ctx context.Context, _ warp.None) (string, error) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(1300 * time.Millisecond):
			return "ok", nil
		}
	})
	warp.Get(app2s, "/too_slow", func(ctx context.Context, _ warp.None) (string, error) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(2500 * time.Millisecond):
			return "ok", nil
		}
	})
	url2s := run(t, app2s, nil)
	if rMed := get(t, "GET", url2s+"/api/medium"); rMed.StatusCode != http.StatusOK {
		t.Fatalf("1.3s handler under REQUEST_TIMEOUT=2s answered %d, want 200", rMed.StatusCode)
	}
	if rSlow := get(t, "GET", url2s+"/api/too_slow"); rSlow.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("2.5s handler under REQUEST_TIMEOUT=2s answered %d, want 503", rSlow.StatusCode)
	}

	// 2. REQUEST_TIMEOUT=off disables the timeout so a 1.3s handler (past requestTimeout=1s) succeeds.
	appOff := warp.New(warp.ConfigFrom(map[string]string{"LOG": "off", "RATE_LIMIT": "off", "REQUEST_TIMEOUT": "off"}))
	appOff.Use(Module(LogTo(io.Discard)))
	warp.Get(appOff, "/past_default", func(ctx context.Context, _ warp.None) (string, error) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(1300 * time.Millisecond):
			return "ok", nil
		}
	})
	urlOff := run(t, appOff, nil)
	if rOff := get(t, "GET", urlOff+"/api/past_default"); rOff.StatusCode != http.StatusOK {
		t.Fatalf("1.3s handler under REQUEST_TIMEOUT=off answered %d, want 200", rOff.StatusCode)
	}
}
