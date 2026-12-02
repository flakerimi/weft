package dbtest

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/flakerimi/weft/internal/eventhook"
	"github.com/flakerimi/weft/internal/livehook"
	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/auth"
	"github.com/flakerimi/weft/warp/auth/authtest"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/events"
	"github.com/flakerimi/weft/warp/live"
	"github.com/flakerimi/weft/warp/mail"
	"github.com/flakerimi/weft/warp/middleware"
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
		sc.Buffer(make([]byte, 64*1024), 256*1024)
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
	addr     string
	stop     func() error
}

func startLiveServer(t *testing.T, vars map[string]string, extra map[string]string) *runningLive {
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
		live.Module(),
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
	t.Cleanup(func() {
		livehook.SetHeartbeat(app, 0)
		livehook.SetWriteDeadline(app, 0)
		_ = stopFn()
	})
	return &runningLive{
		app:      app,
		db:       data.For(app),
		bus:      events.For(app),
		products: products,
		baseURL:  "http://" + ln.Addr().String(),
		addr:     ln.Addr().String(),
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

		boot := rl.bus.Boot()
		headWire := rl.bus.HeadWireID()
		frames := readFrames(resp.Body)
		first := <-frames
		if first.retry != "3000" || first.id != headWire || first.event != "ready" || first.data != "{}" {
			t.Fatalf("first frame = %+v, want retry: 3000, id: %s, event: ready, data: {}", first, headWire)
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
		if len(got) != 3 ||
			got[0].event != "products.created" || got[0].data != `{"id":1}` || !strings.HasPrefix(got[0].id, boot+"-") ||
			got[1].event != "products.updated" || got[1].data != `{"id":1}` || !strings.HasPrefix(got[1].id, boot+"-") ||
			got[2].event != "products.deleted" || got[2].data != `{"id":1}` || !strings.HasPrefix(got[2].id, boot+"-") {
			t.Fatalf("streamed frames = %+v, want products.created/updated/deleted with boot prefix %s-", got, boot)
		}

		// I1: A fresh stream that connects before any new events receives
		// id: <boot>-<head> in its first frame, so if it disconnects and an event
		// commits while it is reconnecting, its reconnect with that Last-Event-ID
		// replays the event committed during the gap.
		freshResp, err := viewerCl.Get(rl.baseURL + "/api/live?topic=products")
		if err != nil {
			t.Fatal(err)
		}
		freshFrames := readFrames(freshResp.Body)
		freshFirst := <-freshFrames
		freshResp.Body.Close()
		if freshFirst.id == "" || freshFirst.event != "ready" || freshFirst.data != "{}" {
			t.Fatalf("fresh stream first frame = %+v, want non-empty id, event: ready, data: {}", freshFirst)
		}
		// While disconnected, commit a new product.
		pGap := Product{Name: "DuringReconnect", Price: 30, Status: "live"}
		if err := rl.products.Create(ctx, &pGap); err != nil {
			t.Fatal(err)
		}
		reconnReq, _ := http.NewRequest(http.MethodGet, rl.baseURL+"/api/live?topic=products", nil)
		reconnReq.Header.Set("Last-Event-ID", freshFirst.id)
		reconnResp, err := viewerCl.Do(reconnReq)
		if err != nil {
			t.Fatal(err)
		}
		reconnFrames := readFrames(reconnResp.Body)
		<-reconnFrames // retry: 3000
		gapEvent := <-reconnFrames
		reconnResp.Body.Close()
		wantGapData := fmt.Sprintf(`{"id":%d}`, pGap.ID)
		if gapEvent.event != "products.created" || gapEvent.data != wantGapData {
			t.Fatalf("event committed during reconnect gap = %+v, want products.created %s", gapEvent, wantGapData)
		}
	})
}

func TestLiveRefusesUndeclaredAndForbidden(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		rl := startLiveServer(t, vars, map[string]string{"LIVE_MAX_STREAMS": "1", "API_KEYS": "on"})
		ownerCl, viewerCl, _ := seedOwnerAndViewer(t, rl)

		// m5: No topic or undeclared topic -> 404 with actionable sentence.
		for _, tc := range []struct {
			q    string
			want string
		}{
			{"", "add ?topic=<name> to /api/live."},
			{"?topic=unknown", `ask for one the app declares, such as a resource's table.`},
			{"?topic=products&topic=unknown", `ask for one the app declares, such as a resource's table.`},
		} {
			resp, err := ownerCl.Get(rl.baseURL + "/api/live" + tc.q)
			if err != nil {
				t.Fatal(err)
			}
			var errShape struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&errShape)
			resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound || !strings.Contains(errShape.Error.Message, tc.want) {
				t.Fatalf("GET /api/live%s = %d %q, want 404 containing %q", tc.q, resp.StatusCode, errShape.Error.Message, tc.want)
			}
		}

		// A request is bounded before any topic is looked up: at most 32
		// topics, each at most 128 bytes.
		many := "?topic=products"
		for i := 0; i < 32; i++ {
			many += fmt.Sprintf("&topic=t%d", i)
		}
		for _, q := range []string{many, "?topic=" + strings.Repeat("a", 129)} {
			resp, err := ownerCl.Get(rl.baseURL + "/api/live" + q)
			if err != nil {
				t.Fatal(err)
			}
			var errShape struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&errShape)
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest || errShape.Error.Message != "Ask /api/live for at most 32 topics, each at most 128 characters long." {
				t.Fatalf("GET /api/live with too much asked = %d %q, want 400", resp.StatusCode, errShape.Error.Message)
			}
		}

		// Signed-out -> 401 on a permission-guarded topic, 401 when mixing public + protected, 200 on an events.Public topic.
		for _, q := range []string{"?topic=products", "?topic=public_news&topic=products"} {
			anonResp, err := http.Get(rl.baseURL + "/api/live" + q)
			if err != nil {
				t.Fatal(err)
			}
			anonResp.Body.Close()
			if anonResp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("signed-out GET /api/live%s = %d, want 401", q, anonResp.StatusCode)
			}
		}
		pubResp, err := http.Get(rl.baseURL + "/api/live?topic=public_news")
		if err != nil {
			t.Fatal(err)
		}
		pubResp.Body.Close()
		if pubResp.StatusCode != http.StatusOK {
			t.Fatalf("signed-out GET /api/live?topic=public_news = %d, want 200", pubResp.StatusCode)
		}

		// Viewer -> 403 on secret (users:read) and 403 when asking for products + secret together (m2).
		for _, q := range []string{"?topic=secret", "?topic=products&topic=secret"} {
			forbidResp, err := viewerCl.Get(rl.baseURL + "/api/live" + q)
			if err != nil {
				t.Fatal(err)
			}
			forbidResp.Body.Close()
			if forbidResp.StatusCode != http.StatusForbidden {
				t.Fatalf("viewer GET /api/live%s = %d, want 403", q, forbidResp.StatusCode)
			}
		}

		// m2: An API key with viewer role can open /api/live?topic=products (200) and is refused topic=secret (403).
		keyReq, _ := http.NewRequest(http.MethodPost, rl.baseURL+"/api/auth/keys", strings.NewReader(`{"name":"live-cli","role":"viewer"}`))
		keyReq.Header.Set("Content-Type", "application/json")
		keyResp, err := ownerCl.Do(keyReq)
		if err != nil {
			t.Fatal(err)
		}
		var createdKey struct {
			ID     int64  `json:"id"`
			Secret string `json:"secret"`
		}
		if err := json.NewDecoder(keyResp.Body).Decode(&createdKey); err != nil {
			t.Fatal(err)
		}
		keyResp.Body.Close()
		if keyResp.StatusCode != http.StatusCreated || createdKey.Secret == "" {
			t.Fatalf("create API key = %d %+v", keyResp.StatusCode, createdKey)
		}

		apiForbiddenReq, _ := http.NewRequest(http.MethodGet, rl.baseURL+"/api/live?topic=secret", nil)
		apiForbiddenReq.Header.Set("Authorization", "Bearer "+createdKey.Secret)
		apiForbiddenResp, err := http.DefaultClient.Do(apiForbiddenReq)
		if err != nil {
			t.Fatal(err)
		}
		apiForbiddenResp.Body.Close()
		if apiForbiddenResp.StatusCode != http.StatusForbidden {
			t.Fatalf("viewer API key GET /api/live?topic=secret = %d, want 403", apiForbiddenResp.StatusCode)
		}

		apiOKReq, _ := http.NewRequest(http.MethodGet, rl.baseURL+"/api/live?topic=products", nil)
		apiOKReq.Header.Set("Authorization", "Bearer "+createdKey.Secret)
		apiOKResp, err := http.DefaultClient.Do(apiOKReq)
		if err != nil {
			t.Fatal(err)
		}
		apiOKResp.Body.Close()
		if apiOKResp.StatusCode != http.StatusOK {
			t.Fatalf("viewer API key GET /api/live?topic=products = %d, want 200", apiOKResp.StatusCode)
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

		var wireIDs []string
		rl.bus.On("products.created", func(_ context.Context, e events.Event) {
			wireIDs = append(wireIDs, e.WireID())
		})
		p1 := Product{Name: "One", Price: 1, Status: "live"}
		p2 := Product{Name: "Two", Price: 2, Status: "live"}
		p3 := Product{Name: "Three", Price: 3, Status: "live"}
		for _, p := range []*Product{&p1, &p2, &p3} {
			if err := rl.products.Create(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		if len(wireIDs) != 3 {
			t.Fatalf("captured wireIDs = %v, want 3", wireIDs)
		}
		firstWireID := wireIDs[0]
		secondWireID := wireIDs[1]

		// 1. Inside the ring (last=firstWireID): the first frame carries the client's
		// own cursor (firstWireID), so if the connection is cut right after the first
		// frame before the replayed events arrive, reconnecting with that id still
		// replays p2 and p3 in order.
		cutResp, err := viewerCl.Get(rl.baseURL + "/api/live?topic=products&last=" + firstWireID)
		if err != nil {
			t.Fatal(err)
		}
		cutFrames := readFrames(cutResp.Body)
		cutFirst := <-cutFrames
		cutResp.Body.Close()
		if cutFirst.retry != "3000" || cutFirst.id != firstWireID || cutFirst.event != "ready" || cutFirst.data != "{}" {
			t.Fatalf("first frame when replaying from %s = %+v, want retry: 3000, id: %s, event: ready, data: {}", firstWireID, cutFirst, firstWireID)
		}

		// Reconnect using the id from that cut first frame (cutFirst.id == firstWireID):
		// both missed events (p2 and p3) arrive in order.
		reconnCutReq, err := http.NewRequest(http.MethodGet, rl.baseURL+"/api/live?topic=products&last="+firstWireID, nil)
		if err != nil {
			t.Fatal(err)
		}
		reconnCutReq.Header.Set("Last-Event-ID", cutFirst.id)
		resp, err := viewerCl.Do(reconnCutReq)
		if err != nil {
			t.Fatal(err)
		}
		frames := readFrames(resp.Body)
		if f := <-frames; f.retry != "3000" || f.id != firstWireID || f.event != "ready" || f.data != "{}" {
			t.Fatalf("first frame = %+v, want retry: 3000, id: %s, event: ready, data: {}", f, firstWireID)
		}
		f1 := <-frames
		f2 := <-frames
		if f1.event != "products.created" || f1.data != `{"id":2}` || f2.event != "products.created" || f2.data != `{"id":3}` {
			resp.Body.Close()
			t.Fatalf("replayed frames = %+v, %+v; want products 2 and 3", f1, f2)
		}
		// Emit a new event and assert it is the very next frame on the stream (proving p2 and p3 arrived once each).
		if err := rl.bus.Emit(ctx, "products.after_replay", map[string]int{"n": 4}); err != nil {
			t.Fatal(err)
		}
		f3 := <-frames
		resp.Body.Close()
		if f3.event != "products.after_replay" || f3.data != `{"n":4}` {
			t.Fatalf("frame after replayed p2 and p3 = %+v, want products.after_replay {\"n\":4} (no duplicate replay)", f3)
		}

		// I2: Last-Event-ID header takes precedence over an older ?last= in the URL.
		reqPreferHeader, err := http.NewRequest(http.MethodGet, rl.baseURL+"/api/live?topic=products&last="+firstWireID, nil)
		if err != nil {
			t.Fatal(err)
		}
		reqPreferHeader.Header.Set("Last-Event-ID", secondWireID)
		respPrefer, err := viewerCl.Do(reqPreferHeader)
		if err != nil {
			t.Fatal(err)
		}
		preferFrames := readFrames(respPrefer.Body)
		<-preferFrames // retry: 3000
		onlyThird := <-preferFrames
		respPrefer.Body.Close()
		if onlyThird.event != "products.created" || onlyThird.data != `{"id":3}` {
			t.Fatalf("with Last-Event-ID=%s and last=%s, first replayed frame = %+v, want product 3 only", secondWireID, firstWireID, onlyThird)
		}

		// 2. Outside the ring (different boot ID, malformed ID, or expired):
		// sends retry: 3000, then *exactly one* event: reset with data: {} and id: <boot>-<head>,
		// followed by live events (no second reset).
		headWire := rl.bus.HeadWireID()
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
			if f := <-framesStale; f.retry != "3000" || f.id != headWire {
				t.Fatalf("staleID %q first frame = %+v, want retry: 3000 and id: %s", staleID, f, headWire)
			}
			resetFrame := <-framesStale
			if resetFrame.event != "reset" || resetFrame.data != "{}" || resetFrame.id != headWire {
				respStale.Body.Close()
				t.Fatalf("staleID %q frame = %+v, want event: reset, data: {}, id: %s", staleID, resetFrame, headWire)
			}
			// Emit a live event and verify it arrives next (proving exactly one reset was sent).
			if err := rl.bus.Emit(ctx, "products.ping", map[string]int{"ok": 1}); err != nil {
				t.Fatal(err)
			}
			nextFrame := <-framesStale
			respStale.Body.Close()
			if nextFrame.event != "products.ping" {
				t.Fatalf("frame after reset = %+v, want products.ping (exactly one reset)", nextFrame)
			}
			headWire = rl.bus.HeadWireID()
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
		if resetFrame.event != "reset" || resetFrame.data != "{}" || resetFrame.id == "" {
			t.Fatalf("outside ring frame = %+v, want event: reset, data: {}, non-empty id", resetFrame)
		}
	})
}

func TestLiveClosesWhenRoleLowered(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		rl := startLiveServer(t, vars, nil)
		const hb = 120 * time.Millisecond
		livehook.SetHeartbeat(rl.app, hb)
		_, _, _ = seedOwnerAndViewer(t, rl)

		assertClosesWithinHeartbeat := func(name string, frames <-chan sseFrame) {
			t.Helper()
			// m1: Bound the wait to one heartbeat plus a small margin (350ms for a 120ms heartbeat).
			deadline := time.After(3 * hb)
			for {
				select {
				case _, ok := <-frames:
					if !ok {
						return
					}
				case <-deadline:
					t.Fatalf("%s: stream did not close within one heartbeat (%v)", name, hb)
				}
			}
		}

		// Case 1: Role lowered in the database (using admin.ID, never hard-coded).
		admin, err := auth.AddUser(ctx, rl.app, "admin@example.com", authtest.Password, auth.RoleAdministrator)
		if err != nil {
			t.Fatal(err)
		}
		adminCl := signInHTTP(t, rl, "admin@example.com", authtest.Password)
		resp1, err := adminCl.Get(rl.baseURL + "/api/live?topic=secret")
		if err != nil {
			t.Fatal(err)
		}
		defer resp1.Body.Close()
		frames1 := readFrames(resp1.Body)
		if f := <-frames1; f.retry != "3000" {
			t.Fatalf("first frame = %+v, want retry: 3000", f)
		}
		if f := <-frames1; f.comment != "ping" {
			t.Fatalf("second frame = %+v, want : ping", f)
		}
		if _, err := rl.db.Exec(ctx, "UPDATE users SET role = 'viewer' WHERE id = "+strconv.FormatInt(admin.ID, 10)); err != nil {
			t.Fatalf("lowering role for user %d: %v", admin.ID, err)
		}
		assertClosesWithinHeartbeat("role lowered", frames1)

		// Case 2 (Review Focus 3): User signs out in another tab (POST /api/auth/logout with the session cookie).
		member, err := auth.AddUser(ctx, rl.app, "member@example.com", authtest.Password, auth.RoleMember)
		if err != nil {
			t.Fatal(err)
		}
		_ = member
		memberCl := signInHTTP(t, rl, "member@example.com", authtest.Password)
		resp2, err := memberCl.Get(rl.baseURL + "/api/live?topic=products")
		if err != nil {
			t.Fatal(err)
		}
		defer resp2.Body.Close()
		frames2 := readFrames(resp2.Body)
		<-frames2 // retry: 3000
		logoutReq, _ := http.NewRequest(http.MethodPost, rl.baseURL+"/api/auth/logout", nil)
		logoutResp, err := memberCl.Do(logoutReq)
		if err != nil {
			t.Fatal(err)
		}
		logoutResp.Body.Close()
		if logoutResp.StatusCode != http.StatusNoContent {
			t.Fatalf("logout status = %d, want 204", logoutResp.StatusCode)
		}
		assertClosesWithinHeartbeat("signed out in another tab", frames2)

		// Case 3: User is removed while stream is open.
		doomed, err := auth.AddUser(ctx, rl.app, "doomed@example.com", authtest.Password, auth.RoleViewer)
		if err != nil {
			t.Fatal(err)
		}
		doomedCl := signInHTTP(t, rl, "doomed@example.com", authtest.Password)
		resp3, err := doomedCl.Get(rl.baseURL + "/api/live?topic=products")
		if err != nil {
			t.Fatal(err)
		}
		defer resp3.Body.Close()
		frames3 := readFrames(resp3.Body)
		<-frames3 // retry: 3000
		if err := auth.RemoveUser(ctx, rl.app, doomed.ID); err != nil {
			t.Fatalf("RemoveUser: %v", err)
		}
		assertClosesWithinHeartbeat("removed user", frames3)
	})
}

func TestLiveOverflowAndWriteDeadline(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		// R2-I1 (overflow half): Leave the write deadline at its 10 s default.
		// A client that never reads while events are emitted overflows its 64-event
		// buffer and is closed by the server (response ended with chunked terminator
		// or EOF and fewer events than were emitted), while a reading client on the
		// same topic receives every event, and the stream cap slot is freed.
		rl := startLiveServer(t, vars, map[string]string{"LIVE_MAX_STREAMS": "2"})
		_, viewerCl, _ := seedOwnerAndViewer(t, rl)

		// Open a reading stream on public_news.
		goodResp, err := http.Get(rl.baseURL + "/api/live?topic=public_news")
		if err != nil {
			t.Fatal(err)
		}
		defer goodResp.Body.Close()
		goodFrames := readFrames(goodResp.Body)
		<-goodFrames // retry: 3000

		// Open a raw TCP stream on public_news that reads the HTTP response headers
		// and initial retry frame, then stops reading until all 300 events have been emitted.
		rawConn, err := net.Dial("tcp", rl.addr)
		if err != nil {
			t.Fatal(err)
		}
		defer rawConn.Close()
		_, _ = io.WriteString(rawConn, "GET /api/live?topic=public_news HTTP/1.1\r\nHost: "+rl.addr+"\r\n\r\n")
		br := bufio.NewReader(rawConn)
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				t.Fatalf("reading stalled stream headers: %v", err)
			}
			if line == "\r\n" {
				break
			}
		}
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				t.Fatalf("reading stalled stream retry frame: %v", err)
			}
			if line == "\n" || line == "\r\n" {
				break
			}
		}

		const totalEvents = 300
		bigPad := strings.Repeat("x", 60*1024)
		emitDone := make(chan struct{})
		go func() {
			defer close(emitDone)
			for i := 1; i <= totalEvents; i++ {
				if err := rl.bus.Emit(ctx, "public_news.item", map[string]any{"i": i, "pad": bigPad}); err != nil {
					t.Errorf("Emit %d: %v", i, err)
					return
				}
				if i%16 == 0 {
					time.Sleep(5 * time.Millisecond)
				}
			}
		}()

		// The reading stream receives all 300 events in order.
		for i := 1; i <= totalEvents; i++ {
			select {
			case f, ok := <-goodFrames:
				if !ok {
					t.Fatalf("good stream closed early at event %d", i)
				}
				var got struct {
					I int `json:"i"`
				}
				if err := json.Unmarshal([]byte(f.data), &got); err != nil || f.event != "public_news.item" || got.I != i {
					t.Fatalf("good stream event %d = %+v, want i=%d", i, f, i)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("good stream timed out at event %d", i)
			}
		}
		<-emitDone

		// Now let the stalled client read what was buffered: because the overflow
		// closed its subscriber channel and the handler returned, the server has
		// ended the HTTP response (chunked terminator 0\r\n\r\n or EOF) well before
		// the 10 s write deadline, with fewer than totalEvents events.
		_ = rawConn.SetReadDeadline(time.Now().Add(2 * time.Second))
		stalledEvents := 0
		responseEnded := false
		for {
			line, err := br.ReadString('\n')
			if strings.HasPrefix(line, "event: public_news.item") {
				stalledEvents++
			}
			if line == "0\r\n" {
				_, _ = br.ReadString('\n')
				responseEnded = true
				break
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					responseEnded = true
				}
				break
			}
		}
		if !responseEnded {
			t.Fatalf("overflowed stream response did not end within 2s (stalledEvents=%d)", stalledEvents)
		}
		if stalledEvents >= totalEvents {
			t.Fatalf("overflowed stream received %d events, want fewer than %d", stalledEvents, totalEvents)
		}

		// And while rawConn is still open, LIVE_MAX_STREAMS (2) has the slot back!
		slotBackResp, err := viewerCl.Get(rl.baseURL + "/api/live?topic=products")
		if err != nil {
			t.Fatal(err)
		}
		slotBackResp.Body.Close()
		if slotBackResp.StatusCode != http.StatusOK {
			t.Fatalf("opening stream after overflow close got %d, want 200 (slot not freed)", slotBackResp.StatusCode)
		}
		_ = rawConn.Close()

		// R2-I1 (write-deadline half): Only the per-write deadline can free the slot
		// when fewer than 64 events are emitted (so the 64-event subscriber buffer
		// never overflows), and stallConn is kept open without reading.
		livehook.SetWriteDeadline(rl.app, 50*time.Millisecond)
		defer livehook.SetWriteDeadline(rl.app, 0)
		stallConn, err := net.Dial("tcp", rl.addr)
		if err != nil {
			t.Fatal(err)
		}
		defer stallConn.Close()
		if tcp, ok := stallConn.(*net.TCPConn); ok {
			_ = tcp.SetReadBuffer(4096)
		}
		_, _ = io.WriteString(stallConn, "GET /api/live?topic=public_news HTTP/1.1\r\nHost: "+rl.addr+"\r\n\r\n")
		stallBR := bufio.NewReader(stallConn)
		if _, err := stallBR.ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		// Emit 45 events of 60 KB (under the 64-event channel capacity so overflow
		// never triggers, but ~2.7 MB is enough to fill the socket buffer so writeChunk
		// blocks and hits the 50 ms write deadline).
		bigPayload := map[string]string{"pad": strings.Repeat("x", 60*1024)}
		for range 45 {
			_ = rl.bus.Emit(ctx, "public_news.big", bigPayload)
		}
		// Drain the reading stream's 45 events so it stays healthy.
		for range 45 {
			select {
			case <-goodFrames:
			case <-time.After(5 * time.Second):
				t.Fatal("timed out draining goodFrames in write-deadline check")
			}
		}
		// Keep stallConn open and never read from it; poll up to 1 s for the 50 ms
		// write deadline to abort the stalled handler and free the second stream slot.
		var freed bool
		for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			rCheck, err := viewerCl.Get(rl.baseURL + "/api/live?topic=products")
			if err != nil {
				t.Fatal(err)
			}
			rCheck.Body.Close()
			if rCheck.StatusCode == http.StatusOK {
				freed = true
				break
			}
		}
		if !freed {
			t.Fatal("stream slot was not freed by the per-write deadline while stallConn stayed open")
		}
	})
}

func TestLiveReplayDedupe(t *testing.T) {
	// R2-m1: Emit an event right after Subscribe and before Since(lastID) via
	// livehook.SetAfterSubscribe so the event is present in BOTH the replay slice
	// and the subscriber channel, and verify e.ID <= maxReplayed delivers it once.
	app := warp.New(warp.Config{})
	app.Use(events.Module(), live.Module())
	b := events.For(app)
	b.Topic("public_news", events.Public)

	if err := b.Emit(ctx, "public_news.item", map[string]int{"i": 1}); err != nil {
		t.Fatal(err)
	}
	firstWire := b.HeadWireID()

	livehook.SetAfterSubscribe(app, func() {
		if err := b.Emit(ctx, "public_news.item", map[string]int{"i": 2}); err != nil {
			t.Errorf("Emit in AfterSubscribe: %v", err)
		}
	})

	ln := listenTCP(t)
	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- app.Run(runCtx, ln, nil) }()
	defer func() {
		cancel()
		<-done
	}()
	waitForServer(t, ln.Addr().String())
	baseURL := "http://" + ln.Addr().String()

	resp, err := http.Get(baseURL + "/api/live?topic=public_news&last=" + firstWire)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	frames := readFrames(resp.Body)
	<-frames // retry: 3000

	// Event 2 was emitted between Subscribe and Since, so it is in both replayed
	// and ch; then emit Event 3 and assert Event 2 arrives once followed by Event 3.
	if err := b.Emit(ctx, "public_news.item", map[string]int{"i": 3}); err != nil {
		t.Fatal(err)
	}
	f2 := <-frames
	f3 := <-frames
	if f2.data != `{"i":2}` || f3.data != `{"i":3}` {
		t.Fatalf("frames after replay+live overlap = %+v then %+v, want {\"i\":2} then {\"i\":3} with no duplicate", f2, f3)
	}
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

		// m2: Wait 3 s (past the 1 s REQUEST_TIMEOUT, per plan) and then create a product:
		// the stream is still open at 3 s and receives the event.
		time.Sleep(3 * time.Second)
		if err := rl.products.Create(ctx, &Product{Name: "Late", Price: 10, Status: "live"}); err != nil {
			t.Fatal(err)
		}
		select {
		case f, ok := <-frames:
			if !ok || f.event != "products.created" {
				t.Fatalf("frame after 3s = (%+v, %v), want products.created", f, ok)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("stream did not receive event after 3s")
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
