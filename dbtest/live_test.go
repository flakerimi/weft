package dbtest

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/flakerimi/weft/internal/eventhook"
	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/auth"
	"github.com/flakerimi/weft/warp/auth/authtest"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/events"
	"github.com/flakerimi/weft/warp/live"
	"github.com/flakerimi/weft/warp/mail"
	"github.com/flakerimi/weft/warp/middleware"
	"github.com/flakerimi/weft/warp/warptest"
)

type sseFrame struct {
	id      string
	event   string
	data    string
	retry   string
	comment string
}

// readFrames reads SSE frames from r onto ch until EOF or error.
func readFrames(r io.Reader) <-chan sseFrame {
	ch := make(chan sseFrame, 128)
	go func() {
		defer close(ch)
		sc := bufio.NewScanner(r)
		var cur sseFrame
		hasFields := false
		for sc.Scan() {
			line := sc.Text()
			if line == "" {
				if hasFields {
					ch <- cur
					cur = sseFrame{}
					hasFields = false
				}
				continue
			}
			if comment, ok := strings.CutPrefix(line, ":"); ok {
				ch <- sseFrame{comment: strings.TrimSpace(comment)}
				continue
			}
			field, val, _ := strings.Cut(line, ":")
			val = strings.TrimPrefix(val, " ")
			switch field {
			case "id":
				cur.id = val
				hasFields = true
			case "event":
				cur.event = val
				hasFields = true
			case "data":
				cur.data = val
				hasFields = true
			case "retry":
				cur.retry = val
				hasFields = true
			}
		}
		if hasFields {
			ch <- cur
		}
	}()
	return ch
}

type runningLive struct {
	app      *warp.App
	db       *data.DB
	bus      *events.Bus
	products *data.Store[Product]
	baseURL  string
	stop     func() error
}

func startLiveServer(t *testing.T, vars map[string]string, extra map[string]string, liveOpts ...live.Option) *runningLive {
	t.Helper()
	av := authEnv(t, vars)
	for k, v := range extra {
		av[k] = v
	}
	app := warp.New(warp.ConfigFrom(av))
	var products *data.Store[Product]
	app.Use(
		middleware.Module(middleware.LogTo(io.Discard)),
		data.Module(),
		mail.Module(),
		events.Module(),
		auth.Module(auth.Grant(auth.RoleAdministrator, "users:read")),
		live.Module(liveOpts...),
		moduleFunc{"products", func(a *warp.App) {
			db := data.For(a)
			products = data.NewStore[Product](db, "products")
			data.Resource(a, "/products", products, data.PerAction(auth.Per("products")))
			events.For(a).Topic("secret", "users:read")
			events.For(a).Topic("public_news", events.Public)
		}},
	)
	ln := listenTCP(t)
	runCtx, cancelRun := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- app.Run(runCtx, ln, nil) }()
	waitForServer(t, ln.Addr().String())
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if data.For(app).SQL() != nil {
			break
		}
	}
	if data.For(app).SQL() == nil {
		t.Fatal("app did not finish migrating within 15s")
	}
	stopped := false
	stopFn := func() error {
		if stopped {
			return nil
		}
		stopped = true
		cancelRun()
		return <-runDone
	}
	t.Cleanup(func() { _ = stopFn() })
	return &runningLive{
		app:      app,
		db:       data.For(app),
		bus:      events.For(app),
		products: products,
		baseURL:  "http://" + ln.Addr().String(),
		stop:     stopFn,
	}
}

func signInHTTP(t *testing.T, rl *runningLive, email, password string) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	cl := &http.Client{Jar: jar}
	body := strings.NewReader(`{"email":"` + email + `","password":"` + password + `"}`)
	req, err := http.NewRequest(http.MethodPost, rl.baseURL+"/api/auth/login", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("HTTP login for %s answered %d", email, resp.StatusCode)
	}
	return cl
}

func seedOwnerAndViewer(t *testing.T, rl *runningLive) (ownerClient, viewerClient *http.Client, viewerUser auth.User) {
	t.Helper()
	owner, err := auth.AddUser(ctx, rl.app, ownerEmail, authtest.Password, auth.RoleOwner)
	if err != nil {
		t.Fatalf("AddUser owner: %v", err)
	}
	_ = owner
	viewer, err := auth.AddUser(ctx, rl.app, "viewer@example.com", authtest.Password, auth.RoleViewer)
	if err != nil {
		t.Fatalf("AddUser viewer: %v", err)
	}
	return signInHTTP(t, rl, ownerEmail, authtest.Password), signInHTTP(t, rl, "viewer@example.com", authtest.Password), viewer
}

func TestLiveStreamsCommittedEvents(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		rl := startLiveServer(t, vars, nil)
		_, viewerCl, _ := seedOwnerAndViewer(t, rl)

		resp, err := viewerCl.Get(rl.baseURL + "/api/live?topic=products")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/live status = %d, want 200", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
			t.Fatalf("Content-Type = %q, want text/event-stream", ct)
		}

		frames := readFrames(resp.Body)
		first := <-frames
		if first.retry != "3000" {
			t.Fatalf("first frame = %+v, want retry: 3000", first)
		}

		p := Product{Name: "Lamp", Price: 15, Status: "live"}
		if err := rl.products.Create(ctx, &p); err != nil {
			t.Fatal(err)
		}
		if _, err := rl.products.Update(ctx, p.ID, &Product{Price: 20}, []string{"price"}); err != nil {
			t.Fatal(err)
		}
		if err := rl.products.Delete(ctx, p.ID); err != nil {
			t.Fatal(err)
		}

		var got []sseFrame
		for range 3 {
			select {
			case f := <-frames:
				got = append(got, f)
			case <-time.After(3 * time.Second):
				t.Fatalf("timed out waiting for event frames; got %+v", got)
			}
		}
		boot := rl.bus.Boot()
		if len(got) != 3 ||
			got[0].event != "products.created" || got[0].data != `{"id":1}` || !strings.HasPrefix(got[0].id, boot+"-") ||
			got[1].event != "products.updated" || got[1].data != `{"id":1}` || !strings.HasPrefix(got[1].id, boot+"-") ||
			got[2].event != "products.deleted" || got[2].data != `{"id":1}` || !strings.HasPrefix(got[2].id, boot+"-") {
			t.Fatalf("streamed frames = %+v, want products.created/updated/deleted with boot prefix %s-", got, boot)
		}
	})
}

func TestLiveRefusesUndeclaredAndForbidden(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		rl := startLiveServer(t, vars, map[string]string{"LIVE_MAX_STREAMS": "1"})
		ownerCl, viewerCl, _ := seedOwnerAndViewer(t, rl)

		// No topic or undeclared topic -> 404.
		for _, q := range []string{"", "?topic=unknown", "?topic=products&topic=unknown"} {
			resp, err := ownerCl.Get(rl.baseURL + "/api/live" + q)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("GET /api/live%s = %d, want 404", q, resp.StatusCode)
			}
		}

		// Signed-out -> 401 on a permission-guarded topic, 200 on an events.Public topic.
		anonResp, err := http.Get(rl.baseURL + "/api/live?topic=products")
		if err != nil {
			t.Fatal(err)
		}
		anonResp.Body.Close()
		if anonResp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("signed-out GET /api/live?topic=products = %d, want 401", anonResp.StatusCode)
		}
		pubResp, err := http.Get(rl.baseURL + "/api/live?topic=public_news")
		if err != nil {
			t.Fatal(err)
		}
		pubResp.Body.Close()
		if pubResp.StatusCode != http.StatusOK {
			t.Fatalf("signed-out GET /api/live?topic=public_news = %d, want 200", pubResp.StatusCode)
		}

		// Viewer -> 403 on secret (users:read), 200 on products (products:read).
		forbidResp, err := viewerCl.Get(rl.baseURL + "/api/live?topic=secret")
		if err != nil {
			t.Fatal(err)
		}
		forbidResp.Body.Close()
		if forbidResp.StatusCode != http.StatusForbidden {
			t.Fatalf("viewer GET /api/live?topic=secret = %d, want 403", forbidResp.StatusCode)
		}

		openResp, err := viewerCl.Get(rl.baseURL + "/api/live?topic=products")
		if err != nil {
			t.Fatal(err)
		}
		defer openResp.Body.Close()
		if openResp.StatusCode != http.StatusOK {
			t.Fatalf("viewer GET /api/live?topic=products = %d, want 200", openResp.StatusCode)
		}

		// Past LIVE_MAX_STREAMS (1) -> 503.
		capResp, err := ownerCl.Get(rl.baseURL + "/api/live?topic=products")
		if err != nil {
			t.Fatal(err)
		}
		capResp.Body.Close()
		if capResp.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("second stream past cap = %d, want 503", capResp.StatusCode)
		}
	})
}

func TestLiveReplaysOrResets(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	engines(t, func(t *testing.T, vars map[string]string) {
		rl := startLiveServer(t, vars, nil)
		eventhook.SetClock(rl.bus, func() time.Time { return now })
		t.Cleanup(func() { eventhook.SetClock(rl.bus, nil) })
		_, viewerCl, _ := seedOwnerAndViewer(t, rl)

		var firstWireID string
		rl.bus.On("products.created", func(_ context.Context, e events.Event) {
			if firstWireID == "" {
				firstWireID = e.WireID()
			}
		})
		p1 := Product{Name: "One", Price: 1, Status: "live"}
		p2 := Product{Name: "Two", Price: 2, Status: "live"}
		p3 := Product{Name: "Three", Price: 3, Status: "live"}
		for _, p := range []*Product{&p1, &p2, &p3} {
			if err := rl.products.Create(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		if firstWireID == "" {
			t.Fatal("On handler did not capture firstWireID")
		}

		// 1. Inside the ring (last=firstWireID): missed events for p2 and p3 come in order.
		resp, err := viewerCl.Get(rl.baseURL + "/api/live?topic=products&last=" + firstWireID)
		if err != nil {
			t.Fatal(err)
		}
		frames := readFrames(resp.Body)
		if f := <-frames; f.retry != "3000" {
			t.Fatalf("first frame = %+v, want retry: 3000", f)
		}
		f1 := <-frames
		f2 := <-frames
		resp.Body.Close()
		if f1.event != "products.created" || f1.data != `{"id":2}` || f2.event != "products.created" || f2.data != `{"id":3}` {
			t.Fatalf("replayed frames = %+v, %+v; want products 2 and 3", f1, f2)
		}

		// 2. Outside the ring (advance clock past 5m, or ask with a different boot ID):
		// sends exactly one event: reset with data: {}.
		for _, staleID := range []string{"00000000-1", "not-an-id"} {
			req, err := http.NewRequest(http.MethodGet, rl.baseURL+"/api/live?topic=products", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Last-Event-ID", staleID)
			respStale, err := viewerCl.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			framesStale := readFrames(respStale.Body)
			if f := <-framesStale; f.retry != "3000" {
				t.Fatalf("staleID %q first frame = %+v, want retry: 3000", staleID, f)
			}
			resetFrame := <-framesStale
			respStale.Body.Close()
			if resetFrame.event != "reset" || resetFrame.data != "{}" {
				t.Fatalf("staleID %q frame = %+v, want event: reset, data: {}", staleID, resetFrame)
			}
		}

		now = now.Add(6 * time.Minute)
		req, err := http.NewRequest(http.MethodGet, rl.baseURL+"/api/live?topic=products", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Last-Event-ID", firstWireID)
		resp2, err := viewerCl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		frames2 := readFrames(resp2.Body)
		if f := <-frames2; f.retry != "3000" {
			t.Fatalf("first frame = %+v, want retry: 3000", f)
		}
		resetFrame := <-frames2
		resp2.Body.Close()
		if resetFrame.event != "reset" || resetFrame.data != "{}" {
			t.Fatalf("outside ring frame = %+v, want event: reset, data: {}", resetFrame)
		}
	})
}

func TestLiveClosesWhenRoleLowered(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		rl := startLiveServer(t, vars, nil, live.Heartbeat(150*time.Millisecond))
		_, _, _ = seedOwnerAndViewer(t, rl)
		admin, err := auth.AddUser(ctx, rl.app, "admin@example.com", authtest.Password, auth.RoleAdministrator)
		if err != nil {
			t.Fatal(err)
		}
		adminCl := signInHTTP(t, rl, "admin@example.com", authtest.Password)

		// Admin opens stream on "secret" (requires users:read, granted to administrator).
		resp, err := adminCl.Get(rl.baseURL + "/api/live?topic=secret")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("admin GET /api/live?topic=secret = %d, want 200", resp.StatusCode)
		}
		frames := readFrames(resp.Body)
		// Wait for retry and at least one heartbeat ping while still admin.
		if f := <-frames; f.retry != "3000" {
			t.Fatalf("first frame = %+v, want retry: 3000", f)
		}
		if f := <-frames; f.comment != "ping" {
			t.Fatalf("second frame = %+v, want : ping", f)
		}

		// Lower admin's role to viewer in the users table.
		if _, err := rl.db.Exec(ctx, "UPDATE users SET role = 'viewer' WHERE id = 3"); err != nil {
			t.Fatalf("lowering role for user %d: %v", admin.ID, err)
		}

		// The stream must close within one heartbeat.
		deadline := time.After(2 * time.Second)
		for {
			select {
			case _, ok := <-frames:
				if !ok {
					return
				}
			case <-deadline:
				t.Fatal("stream did not close after user's role was lowered")
			}
		}
	})
}

func TestLiveOutlivesRequestTimeout(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		rl := startLiveServer(t, vars, map[string]string{"REQUEST_TIMEOUT": "1s"})
		_, viewerCl, _ := seedOwnerAndViewer(t, rl)

		resp, err := viewerCl.Get(rl.baseURL + "/api/live?topic=products")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		frames := readFrames(resp.Body)
		if f := <-frames; f.retry != "3000" {
			t.Fatalf("first frame = %+v, want retry: 3000", f)
		}

		// Wait 1.5 s (past the 1 s REQUEST_TIMEOUT) and then create a product:
		// the stream is still open and receives the event.
		time.Sleep(1500 * time.Millisecond)
		if err := rl.products.Create(ctx, &Product{Name: "Late", Price: 10, Status: "live"}); err != nil {
			t.Fatal(err)
		}
		select {
		case f, ok := <-frames:
			if !ok || f.event != "products.created" {
				t.Fatalf("frame after 1.5s = (%+v, %v), want products.created", f, ok)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("stream did not receive event after 1.5s")
		}
	})
}

func TestStopEndsStreams(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		rl := startLiveServer(t, vars, nil)
		ownerCl, viewerCl, _ := seedOwnerAndViewer(t, rl)

		r1, err := ownerCl.Get(rl.baseURL + "/api/live?topic=products")
		if err != nil {
			t.Fatal(err)
		}
		defer r1.Body.Close()
		r2, err := viewerCl.Get(rl.baseURL + "/api/live?topic=products")
		if err != nil {
			t.Fatal(err)
		}
		defer r2.Body.Close()

		f1 := readFrames(r1.Body)
		f2 := readFrames(r2.Body)
		<-f1
		<-f2

		began := time.Now()
		if err := rl.stop(); err != nil {
			t.Fatalf("stop with two streams open = %v", err)
		}
		if took := time.Since(began); took >= 2*time.Second {
			t.Fatalf("stop with two streams open took %v, want under 2s", took)
		}
	})
}

func TestRollbackSendsNothing(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		rl := startLiveServer(t, vars, nil)
		_, viewerCl, _ := seedOwnerAndViewer(t, rl)

		resp, err := viewerCl.Get(rl.baseURL + "/api/live?topic=products")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		frames := readFrames(resp.Body)
		<-frames // retry: 3000

		boom := errors.New("rollback tx")
		_ = rl.db.Tx(ctx, func(txCtx context.Context) error {
			if err := rl.products.Create(txCtx, &Product{Name: "Ghost", Price: 99, Status: "live"}); err != nil {
				return err
			}
			if err := rl.bus.Emit(txCtx, "products.custom", map[string]int{"id": 99}); err != nil {
				return err
			}
			return boom
		})

		// Commit a real product afterwards and confirm it is the first event on the stream.
		realP := Product{Name: "Real", Price: 10, Status: "live"}
		if err := rl.products.Create(ctx, &realP); err != nil {
			t.Fatal(err)
		}
		select {
		case f := <-frames:
			wantData := `{"id":` + strconv.FormatInt(realP.ID, 10) + `}`
			if f.event != "products.created" || f.data != wantData {
				t.Fatalf("first event after rollback = %+v, want products.created with %s", f, wantData)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for committed event")
		}
	})
}

func TestLiveOff(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		rl := startLiveServer(t, vars, map[string]string{"LIVE": "off"})
		ownerCl, _, _ := seedOwnerAndViewer(t, rl)

		resp, err := ownerCl.Get(rl.baseURL + "/api/live?topic=products")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("GET /api/live with LIVE=off = %d, want 404", resp.StatusCode)
		}
	})
}

var _ = warptest.New
