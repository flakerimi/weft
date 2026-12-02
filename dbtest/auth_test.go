package dbtest

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/auth"
	"github.com/flakerimi/weft/warp/auth/authtest"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/mail"
	"github.com/flakerimi/weft/warp/warptest"
)

const (
	ownerEmail = "owner@example.com"
	secret     = "a secret of at least thirty-two bytes, for tests"
)

// things is a module with one route guarded by auth.Can, which answers the
// signed-in user's email.
type things struct{}

func (things) Name() string { return "things" }

func (things) Register(app *warp.App) error {
	warp.Get(app, "/things", func(ctx context.Context, _ warp.None) (map[string]string, error) {
		u, ok := auth.UserOf(ctx)
		if !ok {
			return nil, errors.New("the guard let a request through with no user")
		}
		return map[string]string{"email": u.Email, "role": u.Role}, nil
	}, auth.Can("things:read"))
	warp.Post(app, "/things/purge", func(ctx context.Context, _ warp.None) (warp.None, error) { return warp.None{}, nil }, auth.Can("things:purge"))
	return nil
}

// authEnv is the settings of an app with auth on the database vars names,
// one of engines'.
func authEnv(t *testing.T, vars map[string]string) map[string]string {
	t.Helper()
	return map[string]string{
		"DB_DRIVER":        vars["DB_DRIVER"],
		"DB_URL":           vars["DB_URL"],
		"AUTH_SECRET":      secret,
		"AUTH_OWNER_EMAIL": "  Owner@Example.com ",
		"APP_URL":          "https://shop.example.com",
	}
}

// fresh is another empty database on vars' engine, for a second app in one
// test.
func fresh(t *testing.T, vars map[string]string) map[string]string {
	t.Helper()
	switch vars["DB_DRIVER"] {
	case "postgres":
		return pgEnv(t)
	case "mysql":
		return mysqlEnv(t)
	}
	return env(dbFile(t))
}

// stampFor is a time as a statement of a test's own writes it on the engine
// of c's app: the store's text on SQLite, the time itself on the others.
func stampFor(c *warptest.Client, at time.Time) any {
	if c.App.Config().Get("DB_DRIVER") == "sqlite" {
		return at.UTC().Format("2006-01-02T15:04:05.000000000Z")
	}
	return at.UTC()
}

// storedTime reads a time column as any engine answers it: text on SQLite,
// a time on the others.
type storedTime struct{ time.Time }

func (s *storedTime) Scan(src any) error {
	switch v := src.(type) {
	case time.Time:
		s.Time = v.UTC()
		return nil
	case string:
		t, err := time.Parse(time.RFC3339Nano, v)
		s.Time = t.UTC()
		return err
	case []byte:
		return s.Scan(string(v))
	}
	return fmt.Errorf("a time column answered %T", src)
}

// onEngine is a statement of a test's own, written for SQLite, as the
// engine of c's app reads it: "names" in backquotes on MySQL, and ? numbered
// on PostgreSQL. Only for a statement with no " or ? in its text values.
func onEngine(c *warptest.Client, query string) string {
	switch c.App.Config().Get("DB_DRIVER") {
	case "mysql":
		return strings.ReplaceAll(query, `"`, "`")
	case "postgres":
		var b strings.Builder
		n := 0
		for _, r := range query {
			if r == '?' {
				n++
				b.WriteString("$" + strconv.Itoa(n))
				continue
			}
			b.WriteRune(r)
		}
		return b.String()
	}
	return query
}

// startAuth starts an app with data, mail, auth and things over vars and
// returns its client and what the app logged while starting, without the
// line the mail module's log driver writes at its start.
func startAuth(t *testing.T, vars map[string]string) (*warptest.Client, string) {
	t.Helper()
	var logged bytes.Buffer
	out, flags := log.Writer(), log.Flags()
	log.SetOutput(&logged)
	log.SetFlags(0)
	c := warptest.New(t, vars, data.Module(), mail.Module(), auth.Module(), things{})
	log.SetOutput(out)
	log.SetFlags(flags)
	return c, strings.Replace(logged.String(), "mail is printed, not sent; set MAIL=smtp in .env to send it.\n", "", 1)
}

// ownerSetUp is setup's refusal once an owner exists.
const ownerSetUp = "The owner is set up already; sign in at /login."

var setupLine = regexp.MustCompile(`^Set up the owner at https://shop\.example\.com/setup#token=([A-Za-z0-9_-]{43})\n$`)

// request is a same-site request from the address remote, with a JSON body
// when body is not nil.
func request(method, path string, body any, remote string) *http.Request {
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, "http://warptest.local"+path, bytes.NewReader(b))
	r.Header.Set("Origin", "http://warptest.local")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if remote != "" {
		r.RemoteAddr = remote
	}
	return r
}

func login(c *warptest.Client, email, password string) *warptest.Response {
	return c.Post("/api/auth/login", map[string]string{"email": email, "password": password})
}

func wantError(t *testing.T, res *warptest.Response, status int, code, message string) {
	t.Helper()
	e := res.Want(status).Error()
	if e.Code != code || e.Message != message {
		t.Fatalf("answer = %s %q, want %s %q", e.Code, e.Message, code, message)
	}
}

var sessionCookie = regexp.MustCompile(`^session=(\d+)\.[A-Za-z0-9_-]{43}\.[A-Za-z0-9_-]{43}; Path=/; Max-Age=2592000; HttpOnly; SameSite=Lax$`)

func TestSetupThenLogin(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, logged := startAuth(t, authEnv(t, vars))
		m := setupLine.FindStringSubmatch(logged)
		if m == nil {
			t.Fatalf("the app logged %q, want the setup link alone", logged)
		}
		token := m[1]
		if got := auth.SetupToken(c.App); got != token {
			t.Fatalf("SetupToken = %q, want the logged %q", got, token)
		}

		// No user yet, so no login.
		wantError(t, login(c.Fork(), ownerEmail, authtest.Password), 401, "unauthorized", "That email and password do not match.")

		const notValid = "This setup link is not valid; restart the app to get a new one."
		wantError(t, c.Post("/api/auth/setup", map[string]string{"token": token[:42] + "x", "password": authtest.Password}), 403, "forbidden", notValid)
		wantError(t, c.Post("/api/auth/setup", map[string]string{"token": "", "password": authtest.Password}), 422, "validation", "1 field needs attention.")
		wantError(t, c.Post("/api/auth/setup", map[string]string{"token": token, "password": "short"}), 422, "validation", "1 field needs attention.")

		res := c.Post("/api/auth/setup", map[string]string{"token": token, "password": authtest.Password}).Want(201)
		if bytes.Contains(res.Body, []byte("password")) || bytes.Contains(res.Body, []byte("pbkdf2")) {
			t.Fatalf("setup answered the hash: %s", res.Body)
		}
		var owner auth.User
		res.JSON(&owner)
		if owner.ID != 1 || owner.Email != ownerEmail || owner.Role != "owner" || owner.CreatedAt.IsZero() {
			t.Fatalf("setup made %+v", owner)
		}
		// The link used once says the owner is set up, not to restart, which
		// would print no link while a user exists (final review M4).
		wantError(t, c.Fork().Post("/api/auth/setup", map[string]string{"token": token, "password": authtest.Password}), 403, "forbidden", ownerSetUp)
		cookies := res.Header.Values("Set-Cookie")
		if len(cookies) != 1 {
			t.Fatalf("setup set %d cookies: %q", len(cookies), cookies)
		}
		cm := sessionCookie.FindStringSubmatch(cookies[0])
		if cm == nil {
			t.Fatalf("Set-Cookie = %q", cookies[0])
		}
		if cm[1] != "1" {
			t.Fatalf("the cookie names the session %s, want 1", cm[1])
		}
		var ends storedTime
		if err := data.For(c.App).QueryRow(ctx, onEngine(c, `SELECT "expires_at" FROM "sessions" WHERE "id" = 1 AND "user_id" = 1`)).Scan(&ends); err != nil {
			t.Fatal(err)
		}
		if expiry := ends.Time; time.Until(expiry) < 30*24*time.Hour-time.Minute || time.Until(expiry) > 30*24*time.Hour+time.Minute {
			t.Fatalf("the session ends at %v, want in 30 days", expiry)
		}

		var me auth.User
		c.Get("/api/auth/me").Want(200).JSON(&me)
		if me != owner {
			t.Fatalf("me = %+v, want %+v", me, owner)
		}

		// The token worked once.
		wantError(t, c.Post("/api/auth/setup", map[string]string{"token": token, "password": authtest.Password}), 403, "forbidden", ownerSetUp)
		if got := auth.SetupToken(c.App); got != "" {
			t.Fatalf("SetupToken after setup = %q, want empty", got)
		}

		// The owner signs in, the email compared lower-cased and trimmed.
		other := c.Fork()
		res = login(other, "  OWNER@example.COM", authtest.Password).Want(200)
		if !sessionCookie.MatchString(res.Header.Get("Set-Cookie")) {
			t.Fatalf("login's Set-Cookie = %q", res.Header.Get("Set-Cookie"))
		}
		var signedIn auth.User
		res.JSON(&signedIn)
		if signedIn != owner {
			t.Fatalf("login answered %+v, want %+v", signedIn, owner)
		}
		other.Get("/api/auth/me").Want(200)
		other.Get("/api/things").Want(200)
	})
}

// startErr starts an app with the login and returns why it did not start.
func startErr(t *testing.T, vars map[string]string) string {
	t.Helper()
	app := warp.New(warp.ConfigFrom(vars))
	app.Use(data.Module(), mail.Module(), auth.Module())
	err := app.Start(context.Background())
	if err == nil {
		app.Stop(context.Background())
		return ""
	}
	return strings.TrimPrefix(err.Error(), `warp: module "auth" could not start: `)
}

// settingsOf is what GET /api/auth/settings answers.
func settingsOf(t *testing.T, c *warptest.Client) auth.Settings {
	t.Helper()
	var s auth.Settings
	c.Fork().Get("/api/auth/settings").Want(200).JSON(&s)
	return s
}

// With AUTH_OWNER_PASSWORD in .env an app that has no user makes its owner
// when it starts, so /login works at once and no setup link is logged; once a
// user exists the setting does nothing more.
func TestOwnerMadeFromTheSetting(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		vars = authEnv(t, vars)
		// Without it: the setup link, and the settings say setting up is still to do.
		bare, _ := startAuth(t, authEnv(t, fresh(t, vars)))
		if !settingsOf(t, bare).Setup {
			t.Error("settings.setup is false while no user exists")
		}
		// Mail is printed until MAIL=smtp, and the settings say so, for the pages that promise a link.
		if !settingsOf(t, bare).MailLogged {
			t.Error("settings.mail_logged is false under MAIL=log")
		}

		vars["AUTH_OWNER_PASSWORD"] = "correct horse 9"
		c, logged := startAuth(t, vars)
		if want := "Made the owner owner@example.com with the password AUTH_OWNER_PASSWORD names; sign in at https://shop.example.com/login, then take AUTH_OWNER_PASSWORD out of .env.\n"; logged != want {
			t.Fatalf("the app logged %q, want %q", logged, want)
		}
		if got := auth.SetupToken(c.App); got != "" {
			t.Fatalf("SetupToken = %q, want none: the owner exists", got)
		}
		if settingsOf(t, c).Setup {
			t.Error("settings.setup is true with an owner")
		}
		wantError(t, c.Fork().Post("/api/auth/setup", map[string]string{"token": "x", "password": authtest.Password}), 403, "forbidden", ownerSetUp)
		var me auth.Me
		login(c, ownerEmail, "correct horse 9").Want(200).JSON(&me)
		if me.Email != ownerEmail || me.Role != "owner" {
			t.Fatalf("signed in as %+v", me)
		}
		c.App.Stop(context.Background())

		// A user exists: another password in the setting changes nothing, and nothing is logged.
		vars["AUTH_OWNER_PASSWORD"] = "another password 7"
		again, logged := startAuth(t, vars)
		if logged != "" {
			t.Fatalf("a restart with an owner logged %q", logged)
		}
		wantError(t, login(again.Fork(), ownerEmail, "another password 7"), 401, "unauthorized", "That email and password do not match.")
		login(again, ownerEmail, "correct horse 9").Want(200)
	})
}

// A password too short or too long is refused at start, in one sentence.
// No password is known to every app: weft create makes one for each.
func TestOwnerPasswordRefused(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		short := authEnv(t, fresh(t, vars))
		short["AUTH_OWNER_PASSWORD"] = "seven77"
		if got, want := startErr(t, short), "AUTH_OWNER_PASSWORD is shorter than 8 characters; set a longer one in .env, or take it out and set the owner up by the link the app logs."; got != want {
			t.Errorf("a short password: %q, want %q", got, want)
		}
		long := authEnv(t, fresh(t, vars))
		long["AUTH_OWNER_PASSWORD"] = strings.Repeat("x", 201)
		if got, want := startErr(t, long), "AUTH_OWNER_PASSWORD is longer than 200 characters; set a shorter one in .env."; got != want {
			t.Errorf("a long password: %q, want %q", got, want)
		}
	})
}

// The settings say setting up is still to do only while no user exists: an
// app whose owner another process set up, after this one logged its link,
// stops saying so, and forgets its link.
func TestSettingsSetupFollowsTheUsers(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		vars = authEnv(t, vars)
		first, _ := startAuth(t, vars)
		if !settingsOf(t, first).Setup {
			t.Fatal("settings.setup is false while no user exists")
		}
		// A second process of the app, over the same database, sets the owner up.
		second, _ := startAuth(t, vars)
		authtest.Owner(t, second)
		if settingsOf(t, first).Setup {
			t.Error("settings.setup is still true in the first process once the second set the owner up")
		}
		if got := auth.SetupToken(first.App); got != "" {
			t.Errorf("the first process kept its setup token %q", got)
		}
	})
}

func TestSetupNotOfferedOnceAUserExists(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		vars = authEnv(t, vars)
		c, _ := startAuth(t, vars)
		authtest.Owner(t, c)
		c.App.Stop(context.Background())

		again, logged := startAuth(t, vars)
		if logged != "" {
			t.Fatalf("a restart with an owner logged %q", logged)
		}
		if got := auth.SetupToken(again.App); got != "" {
			t.Fatalf("SetupToken = %q, want empty", got)
		}
		wantError(t, again.Post("/api/auth/setup", map[string]string{"token": "x", "password": authtest.Password}), 403, "forbidden", ownerSetUp)
		login(again, ownerEmail, authtest.Password).Want(200)
	})
}

// Two processes over one database, each started while no user existed, each
// with a token of its own and another owner email: once one has made its
// owner, the other's token is refused, though its email is not taken.
func TestSetupRefusedOnceAnotherMadeAUser(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		vars = authEnv(t, vars)
		first, _ := startAuth(t, vars)
		other := maps.Clone(vars)
		other["AUTH_OWNER_EMAIL"] = "someone.else@example.com"
		second, _ := startAuth(t, other)
		token := auth.SetupToken(first.App)
		if token == "" || auth.SetupToken(second.App) == "" {
			t.Fatal("both apps should have a setup token")
		}
		authtest.Owner(t, second)
		wantError(t, first.Post("/api/auth/setup", map[string]string{"token": token, "password": authtest.Password}), 403, "forbidden", ownerSetUp)
		wantError(t, login(first, ownerEmail, authtest.Password), 401, "unauthorized", "That email and password do not match.")
	})
}

func TestSetupRaceMakesOneOwner(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		token := auth.SetupToken(c.App)
		const n = 8
		statuses := make(chan int, n)
		for range n {
			go func() {
				r := request(http.MethodPost, "/api/auth/setup", map[string]string{"token": token, "password": authtest.Password}, "")
				w := httptest.NewRecorder()
				c.App.Handler().ServeHTTP(w, r)
				statuses <- w.Code
			}()
		}
		made := 0
		for range n {
			switch s := <-statuses; s {
			case 201:
				made++
			case 403:
			default:
				t.Errorf("a racing setup answered %d", s)
			}
		}
		if made != 1 {
			t.Fatalf("%d setups succeeded, want 1", made)
		}
	})
}

func TestLoginWrongIsTheSameAnswer(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		authtest.Owner(t, c)

		timed := func(email string) (*warptest.Response, time.Duration) {
			start := time.Now()
			res := login(c.Fork(), email, "not the password")
			return res, time.Since(start)
		}
		wrong, wrongTook := timed(ownerEmail)
		unknown, unknownTook := timed("nobody@example.com")
		wantError(t, wrong, 401, "unauthorized", "That email and password do not match.")
		if unknown.Status != wrong.Status || !bytes.Equal(unknown.Body, wrong.Body) {
			t.Fatalf("an unknown email answered %d %s, a wrong password %d %s", unknown.Status, unknown.Body, wrong.Status, wrong.Body)
		}
		if !maps.EqualFunc(unknown.Header, wrong.Header, func(a, b []string) bool { return strings.Join(a, "\n") == strings.Join(b, "\n") }) {
			t.Fatalf("headers differ: %v and %v", unknown.Header, wrong.Header)
		}
		if wrong.Header.Get("Set-Cookie") != "" {
			t.Fatalf("a wrong password set a cookie: %q", wrong.Header.Get("Set-Cookie"))
		}
		// Both hashed: a hash at 600,000 iterations takes tens of milliseconds.
		if wrongTook < 20*time.Millisecond || unknownTook < 20*time.Millisecond {
			t.Fatalf("a wrong password took %v and an unknown email %v; both must hash", wrongTook, unknownTook)
		}
	})
}

func TestLoginIsLimited(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		authtest.Owner(t, c)
		try := func(email, password, remote string) *warptest.Response {
			return c.Fork().Do(request(http.MethodPost, "/api/auth/login", map[string]string{"email": email, "password": password}, remote))
		}
		const a, b = "192.0.2.1:1000", "192.0.2.2:1000"
		const tooMany = "Too many tries; wait a minute and try again."

		// Guesses sent at once are counted at once: at most 5 are tried.
		var wg sync.WaitGroup
		statuses := make(chan int, 20)
		for range 20 {
			wg.Go(func() { statuses <- try(ownerEmail, "wrong", a).Status })
		}
		wg.Wait()
		close(statuses)
		answers := map[int]int{}
		for s := range statuses {
			answers[s]++
		}
		if answers[401] > 5 || answers[401]+answers[429] != 20 {
			t.Fatalf("20 guesses at once answered %v, want at most 5 of 401 and the rest 429", answers)
		}
		// The limit was reached, so the right password waits for the minute too.
		wantError(t, try(ownerEmail, authtest.Password, a), 429, "rate_limited", tooMany)
		wantError(t, try(" Owner@Example.com", authtest.Password, "192.0.2.1:2000"), 429, "rate_limited", tooMany)
		// Another email from that address, and that email from another, are not.
		wantError(t, try("other@example.com", "wrong", a), 401, "unauthorized", "That email and password do not match.")
		try(ownerEmail, authtest.Password, b).Want(200)

		// A success clears the email and address's count (another account,
		// since the owner's has spent five of its ten).
		const clerk = "clerk@example.com"
		if _, err := auth.AddUser(ctx, c.App, clerk, "clerk password", auth.RoleMember); err != nil {
			t.Fatal(err)
		}
		for range 4 {
			try(clerk, "wrong", b).Want(401)
		}
		try(clerk, "clerk password", b).Want(200)
		for range 4 {
			try(clerk, "wrong", b).Want(401)
		}
		try(clerk, "clerk password", b).Want(200)
	})
}

func TestGuard(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		const signIn = "Sign in to do that."
		wantError(t, c.Get("/api/things"), 401, "unauthorized", signIn)
		wantError(t, c.Get("/api/auth/me"), 401, "unauthorized", signIn)
		for _, bad := range []string{"garbage", "1.2.3", "1." + strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10) + ".AAAA", strings.Repeat("1", 300)} {
			r := request(http.MethodGet, "/api/things", nil, "")
			r.AddCookie(&http.Cookie{Name: "session", Value: bad})
			wantError(t, c.Do(r), 401, "unauthorized", signIn)
		}

		owner := authtest.Owner(t, c)
		var got map[string]string
		c.Get("/api/things").Want(200).JSON(&got)
		if got["email"] != owner.Email || got["role"] != "owner" {
			t.Fatalf("the guarded route saw %v", got)
		}

		clerk, err := auth.AddUser(context.Background(), c.App, " Clerk@Example.com", "clerk password", "member")
		if err != nil {
			t.Fatal(err)
		}
		if clerk.Email != "clerk@example.com" || clerk.Role != "member" || clerk.ID == 0 {
			t.Fatalf("AddUser made %+v", clerk)
		}
		cc := c.Fork()
		login(cc, "clerk@example.com", "clerk password").Want(200)
		cc.Get("/api/things").Want(200)
		wantError(t, cc.Post("/api/things/purge", nil), 403, "forbidden", "Your account cannot do that.")
		c.Post("/api/things/purge", nil).Want(204)
		var me auth.User
		cc.Get("/api/auth/me").Want(200).JSON(&me)
		if me != clerk {
			t.Fatalf("me = %+v, want %+v", me, clerk)
		}

		for _, r := range c.App.Routes() {
			if r.Path == "/api/things" && r.Permission != "things:read" {
				t.Fatalf("the guarded route records %q", r.Permission)
			}
		}
	})
}

func TestAddUserMistakes(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		authtest.Owner(t, c)
		for _, tc := range []struct{ email, password, role, field, message string }{
			{" OWNER@example.com", "a good password", "owner", "email", "This is already taken."},
			{"not an address", "a good password", "member", "email", "Enter an email address."},
			{"", "a good password", "member", "email", "This is required."},
			{"a@example.com", "short", "member", "password", "Use at least 8 characters."},
			{"a@example.com", strings.Repeat("x", 201), "member", "password", "Use at most 200 characters."},
			{"a@example.com", "a good password", "", "role", "This is required."},
			{"a@example.com", "a good password", "clerk", "role", "Choose one of: owner, administrator, member, viewer."},
			{"a@example.com", "a good password", "Owner", "role", "Choose one of: owner, administrator, member, viewer."},
		} {
			_, err := auth.AddUser(context.Background(), c.App, tc.email, tc.password, tc.role)
			var e *warp.Error
			if !errors.As(err, &e) || e.Status != 422 || e.Fields[tc.field] != tc.message {
				t.Errorf("AddUser(%q, %q, %q) = %v, want 422 with %s: %q", tc.email, tc.password, tc.role, err, tc.field, tc.message)
			} else if len(e.Fields) != 1 {
				t.Errorf("AddUser(%q, %q, %q) names %v", tc.email, tc.password, tc.role, e.Fields)
			}
		}
		if _, err := auth.AddUser(context.Background(), c.App, "a@example.com", strings.Repeat("x", 200), "viewer"); err != nil {
			t.Errorf("a 200-character password: %v", err)
		}
	})
}

func TestRemovedUserIsOut(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		authtest.Owner(t, c)
		second, err := auth.AddUser(context.Background(), c.App, "second@example.com", "second password", "owner")
		if err != nil {
			t.Fatal(err)
		}
		sc := c.Fork()
		login(sc, second.Email, "second password").Want(200)
		sc.Get("/api/things").Want(200)

		if err := auth.RemoveUser(context.Background(), c.App, second.ID); err != nil {
			t.Fatal(err)
		}
		wantError(t, sc.Get("/api/things"), 401, "unauthorized", "Sign in to do that.")
		wantError(t, sc.Get("/api/auth/me"), 401, "unauthorized", "Sign in to do that.")
		c.Get("/api/things").Want(200)
	})
}

func TestLogout(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		authtest.Owner(t, c)
		wantError(t, c.Fork().Post("/api/auth/logout", nil), 401, "unauthorized", "Sign in to do that.")

		res := c.Post("/api/auth/logout", nil).Want(204)
		if got := res.Header.Values("Set-Cookie"); len(got) != 1 || got[0] != "session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax" {
			t.Fatalf("logout's Set-Cookie = %q", got)
		}
		wantError(t, c.Get("/api/auth/me"), 401, "unauthorized", "Sign in to do that.")
		wantError(t, c.Get("/api/things"), 401, "unauthorized", "Sign in to do that.")
	})
}

func TestCrossSiteLogoutRefused(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		authtest.Owner(t, c)
		r := httptest.NewRequest(http.MethodPost, "http://warptest.local/api/auth/logout", nil)
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		r.Header.Set("Origin", "https://evil.example")
		res := c.Do(r)
		wantError(t, res, 403, "forbidden", "This request came from another site.")
		if got := res.Header.Get("Set-Cookie"); got != "" {
			t.Fatalf("the refused logout set %q", got)
		}
		c.Get("/api/auth/me").Want(200)
	})
}

// Under HTTPS the cookie is __Host-session, which a browser takes only with
// Secure, Path=/ and no Domain, so a sibling subdomain cannot plant or shadow
// it; over HTTP it is session. Each scheme reads only its own name.
func TestSecureCookieBehindProxy(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		for _, tc := range []struct {
			proxy  string
			proto  string
			secure bool
		}{
			{"on", "https", true},
			{"on", "http", false},
			{"on", "", false},
			{"", "https", false},
		} {
			vars := authEnv(t, fresh(t, vars))
			vars["TRUST_PROXY"] = tc.proxy
			c, _ := startAuth(t, vars)
			authtest.Owner(t, c)
			send := func(c *warptest.Client, method, path string, body any) *warptest.Response {
				r := request(method, path, body, "")
				if tc.proto != "" {
					r.Header.Set("X-Forwarded-Proto", tc.proto)
				}
				return c.Do(r)
			}
			name, attrs := "session", "; HttpOnly; SameSite=Lax"
			if tc.secure {
				name, attrs = "__Host-session", "; HttpOnly; Secure; SameSite=Lax"
			}
			at := fmt.Sprintf("TRUST_PROXY=%q, X-Forwarded-Proto %q", tc.proxy, tc.proto)
			u := c.Fork()
			cookie := send(u, http.MethodPost, "/api/auth/login", map[string]string{"email": ownerEmail, "password": authtest.Password}).Want(200).Header.Get("Set-Cookie")
			if !strings.HasPrefix(cookie, name+"=2.") || !strings.HasSuffix(cookie, "; Path=/; Max-Age=2592000"+attrs) || strings.Contains(cookie, "Domain") {
				t.Errorf("%s: login's Set-Cookie %q, want %s=… ending %q", at, cookie, name, "; Path=/; Max-Age=2592000"+attrs)
			}
			send(u, http.MethodGet, "/api/auth/me", nil).Want(200)
			cleared := send(u, http.MethodPost, "/api/auth/logout", nil).Want(204).Header.Get("Set-Cookie")
			if want := name + "=; Path=/; Max-Age=0" + attrs; cleared != want {
				t.Errorf("%s: logout's Set-Cookie %q, want %q", at, cleared, want)
			}
			wantError(t, send(u, http.MethodGet, "/api/auth/me", nil), 401, "unauthorized", "Sign in to do that.")
		}

		// Each scheme reads only its own name.
		vars = authEnv(t, vars)
		vars["TRUST_PROXY"] = "on"
		c, _ := startAuth(t, vars)
		authtest.Owner(t, c) // c holds session, made over HTTP
		httpsMe := request(http.MethodGet, "/api/auth/me", nil, "")
		httpsMe.Header.Set("X-Forwarded-Proto", "https")
		wantError(t, c.Do(httpsMe), 401, "unauthorized", "Sign in to do that.")

		h := c.Fork()
		r := request(http.MethodPost, "/api/auth/login", map[string]string{"email": ownerEmail, "password": authtest.Password}, "")
		r.Header.Set("X-Forwarded-Proto", "https")
		h.Do(r).Want(200) // h holds __Host-session alone
		wantError(t, h.Get("/api/auth/me"), 401, "unauthorized", "Sign in to do that.")
		httpsMe = request(http.MethodGet, "/api/auth/me", nil, "")
		httpsMe.Header.Set("X-Forwarded-Proto", "https")
		h.Do(httpsMe).Want(200)
	})
}

// A cookie names a session of its database, so a cookie of another database
// with the same secret, whose session 1 is someone else's, is no session; nor
// is the first form, which named only the id and an expiry.
func TestSessionIsBoundToItsUser(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		first, _ := startAuth(t, authEnv(t, vars))
		authtest.Owner(t, first)
		var held *http.Cookie
		r := request(http.MethodGet, "/api/auth/me", nil, "")
		first.Do(r).Want(200)
		for _, ck := range r.Cookies() {
			if ck.Name == "session" {
				held = ck
			}
		}
		if held == nil {
			t.Fatal("the client sent no session cookie")
		}

		second, _ := startAuth(t, authEnv(t, fresh(t, vars))) // another database, the same secret
		owner := authtest.Owner(t, second)
		if owner.ID != 1 {
			t.Fatalf("the second database's owner has id %d, want 1 for the test to mean anything", owner.ID)
		}
		r = request(http.MethodGet, "/api/auth/me", nil, "")
		r.AddCookie(held)
		wantError(t, second.Fork().Do(r), 401, "unauthorized", "Sign in to do that.")

		// The old form, <id>.<expiry>.<mac>, signed with the right secret.
		signed := "1." + strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(signed))
		r = request(http.MethodGet, "/api/auth/me", nil, "")
		r.AddCookie(&http.Cookie{Name: "session", Value: signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))})
		wantError(t, second.Fork().Do(r), 401, "unauthorized", "Sign in to do that.")
	})
}

// Each limit on what login and setup read, at the limit and one past it.
func TestRequestLimits(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		token := auth.SetupToken(c.App)
		email254 := strings.Repeat("a", 254-len("@example.com")) + "@example.com"
		const notValid = "This setup link is not valid; restart the app to get a new one."
		wantError(t, c.Fork().Post("/api/auth/setup", map[string]string{"token": strings.Repeat("t", 64), "password": authtest.Password}), 403, "forbidden", notValid)
		wantField(t, c.Fork().Post("/api/auth/setup", map[string]string{"token": strings.Repeat("t", 65), "password": authtest.Password}), "token", "Use at most 64 characters.")
		wantField(t, c.Fork().Post("/api/auth/setup", map[string]string{"token": token, "password": strings.Repeat("p", 201)}), "password", "Use at most 200 characters.")
		c.Post("/api/auth/setup", map[string]string{"token": token, "password": strings.Repeat("p", 200)}).Want(201)

		const noMatch = "That email and password do not match."
		wantError(t, login(c.Fork(), email254, "a password"), 401, "unauthorized", noMatch)
		wantField(t, login(c.Fork(), "a"+email254, "a password"), "email", "Use at most 254 characters.")
		login(c.Fork(), ownerEmail, strings.Repeat("p", 200)).Want(200)
		wantField(t, login(c.Fork(), ownerEmail, strings.Repeat("p", 201)), "password", "Use at most 200 characters.")
	})
}

func wantField(t *testing.T, res *warptest.Response, field, message string) {
	t.Helper()
	e := res.Want(422).Error()
	if len(e.Fields) != 1 || e.Fields[field] != message {
		t.Fatalf("422 fields = %v, want %s: %q", e.Fields, field, message)
	}
}

func TestEnvironmentMistakes(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		// Registering reads nothing, so an app with an empty .env describes itself.
		app := warp.New(warp.ConfigFrom(nil))
		app.Use(data.Module(), mail.Module(), auth.Module())
		if err := app.Err(); err != nil {
			t.Fatalf("an empty .env: %v", err)
		}
		if _, err := app.Describe(); err != nil {
			t.Fatalf("Describe with an empty .env: %v", err)
		}

		const prefix = `warp: module "auth" could not start: `
		for _, tc := range []struct {
			key, value, want string
		}{
			{"AUTH_SECRET", "", "AUTH_SECRET is 0 bytes; set it to 32 or more random ones in .env, for example from openssl rand -base64 48."},
			{"AUTH_SECRET", "12345678", "AUTH_SECRET is 8 bytes; set it to 32 or more random ones in .env, for example from openssl rand -base64 48."},
			{"AUTH_SECRET", strings.Repeat("s", 31), "AUTH_SECRET is 31 bytes; set it to 32 or more random ones in .env, for example from openssl rand -base64 48."},
			{"AUTH_SESSION_DAYS", "0", `AUTH_SESSION_DAYS is "0"; set it to a whole number of days from 1 to 365 in .env.`},
			{"AUTH_SESSION_DAYS", "366", `AUTH_SESSION_DAYS is "366"; set it to a whole number of days from 1 to 365 in .env.`},
			{"AUTH_SESSION_DAYS", "a week", `AUTH_SESSION_DAYS is "a week"; set it to a whole number of days from 1 to 365 in .env.`},
			{"AUTH_OWNER_EMAIL", "", "AUTH_OWNER_EMAIL is not set; set it to the address of the person who will own this app."},
			{"AUTH_OWNER_EMAIL", "the owner", `AUTH_OWNER_EMAIL is "the owner"; set it to an email address, such as owner@example.com.`},
		} {
			vars := authEnv(t, fresh(t, vars))
			vars[tc.key] = tc.value
			app := warp.New(warp.ConfigFrom(vars))
			app.Use(data.Module(), mail.Module(), auth.Module())
			if err := app.Err(); err != nil {
				t.Fatalf("%s=%q is a registration mistake: %v", tc.key, tc.value, err)
			}
			err := app.Start(context.Background())
			if err == nil {
				app.Stop(context.Background())
				t.Errorf("%s=%q started", tc.key, tc.value)
				continue
			}
			if err.Error() != prefix+tc.want {
				t.Errorf("%s=%q: %v\nwant %s%s", tc.key, tc.value, err, prefix, tc.want)
			}
		}

		for _, days := range []string{"1", "365"} {
			vars := authEnv(t, fresh(t, vars))
			vars["AUTH_SESSION_DAYS"] = days
			c, _ := startAuth(t, vars)
			authtest.Owner(t, c)
			cookie := login(c.Fork(), ownerEmail, authtest.Password).Want(200).Header.Get("Set-Cookie")
			n, _ := strconv.Atoi(days)
			if !strings.Contains(cookie, "; Max-Age="+strconv.Itoa(n*86400)+";") {
				t.Errorf("AUTH_SESSION_DAYS=%s: Set-Cookie %q", days, cookie)
			}
		}
	})
}

func TestOwnerHelper(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		owner := authtest.Owner(t, c)
		if owner.ID == 0 || owner.Email != ownerEmail || owner.Role != "owner" {
			t.Fatalf("Owner = %+v", owner)
		}
		var me auth.User
		c.Get("/api/auth/me").Want(200).JSON(&me)
		if me != owner {
			t.Fatalf("the client is signed in as %+v, want %+v", me, owner)
		}
		c.Get("/api/things").Want(200)
		login(c.Fork(), ownerEmail, authtest.Password).Want(200)
	})
}

func TestDescribeHidesTheHash(t *testing.T) {
	app := warp.New(warp.ConfigFrom(nil))
	app.Use(data.Module(), mail.Module(), auth.Module())
	d, err := app.Describe()
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"User": "id,created_at,updated_at,email,name,role",
		"Me":   "id,created_at,updated_at,email,name,role,permissions",
	} {
		var ty *warp.TypeInfo
		for i := range d.Types {
			if d.Types[i].Name == name {
				ty = &d.Types[i]
			}
		}
		if ty == nil {
			t.Fatalf("Describe lists no %s: %+v", name, d.Types)
		}
		var names []string
		for _, f := range ty.Fields {
			names = append(names, f.Name)
		}
		if got := strings.Join(names, ","); got != want {
			t.Fatalf("%s has the fields %s, want %s", name, got, want)
		}
	}
	all, _ := json.Marshal(d)
	for _, hidden := range []string{"password_hash", "token_hash", "secret_hash", "userRow", "sessionRow", "tokenRow", "invitationRow", "keyRow"} {
		if bytes.Contains(all, []byte(hidden)) {
			t.Errorf("the description has %q: %s", hidden, all)
		}
	}
	routes := map[string]string{}
	for _, r := range d.Routes {
		if r.Module == "auth" {
			routes[r.Name] = r.Method + " " + r.Path + " " + strconv.Itoa(r.Status)
		}
	}
	want := map[string]string{
		"login":             "POST /api/auth/login 200",
		"logout":            "POST /api/auth/logout 204",
		"logout_everywhere": "POST /api/auth/logout/everywhere 204",
		"me":                "GET /api/auth/me 200",
		"setup":             "POST /api/auth/setup 201",
		"sessions":          "GET /api/auth/sessions 200",
		"end_session":       "DELETE /api/auth/sessions/{id} 204",
		"settings":          "GET /api/auth/settings 200",
		"register":          "POST /api/auth/register 204",
		"forgot":            "POST /api/auth/forgot 204",
		"token":             "POST /api/auth/token 200",
		"password":          "POST /api/auth/password 200",
		"invitations":       "GET /api/auth/invitations 200",
		"invite":            "POST /api/auth/invitations 201",
		"remove_invitation": "DELETE /api/auth/invitations/{id} 204",
		"users":             "GET /api/auth/users 200",
		"update_user":       "PATCH /api/auth/users/{id} 200",
		"remove_user":       "DELETE /api/auth/users/{id} 204",
		"end_user_sessions": "DELETE /api/auth/users/{id}/sessions 204",
		"update_me":         "PATCH /api/auth/me 200",
		"change_password":   "POST /api/auth/password/change 204",
		"keys":              "GET /api/auth/keys 200",
		"create_key":        "POST /api/auth/keys 201",
		"remove_key":        "DELETE /api/auth/keys/{id} 204",
	}
	if !maps.Equal(routes, want) {
		t.Fatalf("auth's routes are %v, want %v", routes, want)
	}
}

func TestRemoveUser(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		authtest.Owner(t, c)
		u, err := auth.AddUser(context.Background(), c.App, "second@example.com", "second password", "owner")
		if err != nil {
			t.Fatal(err)
		}
		if err := auth.RemoveUser(context.Background(), c.App, u.ID); err != nil {
			t.Fatal(err)
		}
		wantError(t, login(c.Fork(), u.Email, "second password"), 401, "unauthorized", "That email and password do not match.")
		var e *warp.Error
		if err := auth.RemoveUser(context.Background(), c.App, u.ID); !errors.As(err, &e) || e.Status != 404 {
			t.Fatalf("removing a user twice = %v, want a 404", err)
		}
		app := warp.New(warp.ConfigFrom(nil))
		if err := auth.RemoveUser(context.Background(), app, 1); err == nil ||
			err.Error() != "auth: RemoveUser was given an app without the auth module; list auth.Module() in app/modules.go." {
			t.Fatalf("RemoveUser without the module = %v", err)
		}
	})
}

// One client is given a whole /64 of IPv6, so its tries are counted by the
// /64, not by the address: a guess from each of five addresses in it spends
// the email's tries for all of them.
func TestLoginIsLimitedByTheIPv6Prefix(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		authtest.Owner(t, c)
		try := func(password, remote string) *warptest.Response {
			return c.Fork().Do(request(http.MethodPost, "/api/auth/login", map[string]string{"email": ownerEmail, "password": password}, remote))
		}
		for i := range 5 {
			try("wrong", fmt.Sprintf("[2001:db8:1:2::%x]:1000", i+1)).Want(401)
		}
		wantError(t, try(authtest.Password, "[2001:db8:1:2:ffff::9]:1000"), 429, "rate_limited", "Too many tries; wait a minute and try again.")
		try(authtest.Password, "[2001:db8:1:3::1]:1000").Want(200)
	})
}

// Setup signs the owner in with the row as the database keeps it: its
// cookie names the stored created_at, which a database that keeps fewer
// digits than Go would round. A trigger stands in for such a database here.
func TestSetupSignsInWithTheStoredRow(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, logged := startAuth(t, authEnv(t, vars))
		token := setupLine.FindStringSubmatch(logged)[1]
		trigger := []string{`CREATE TRIGGER "round" AFTER INSERT ON "users" BEGIN ` +
			`UPDATE "users" SET "created_at" = '2001-02-03T04:05:06.000000000Z' WHERE "id" = NEW."id"; END`}
		switch vars["DB_DRIVER"] {
		case "postgres":
			trigger = []string{
				`CREATE FUNCTION "round"() RETURNS trigger AS $$ BEGIN NEW."created_at" := '2001-02-03T04:05:06Z'; RETURN NEW; END $$ LANGUAGE plpgsql`,
				`CREATE TRIGGER "round" BEFORE INSERT ON "users" FOR EACH ROW EXECUTE FUNCTION "round"()`,
			}
		case "mysql":
			trigger = []string{"CREATE TRIGGER `round` BEFORE INSERT ON `users` FOR EACH ROW SET NEW.`created_at` = '2001-02-03 04:05:06'"}
		}
		for _, stmt := range trigger {
			if _, err := data.For(c.App).Exec(ctx, stmt); err != nil {
				t.Fatal(err)
			}
		}
		var owner auth.User
		c.Post("/api/auth/setup", map[string]string{"token": token, "password": authtest.Password}).Want(201).JSON(&owner)
		if want := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC); !owner.CreatedAt.Equal(want) {
			t.Fatalf("setup answered created_at %v, want the stored %v", owner.CreatedAt, want)
		}
		c.Get("/api/auth/me").Want(200)
	})
}

// The login keeps the table users: an app's own store on it is told that
// the table is the login's and to name another.
func TestTheLoginsTableIsReserved(t *testing.T) {
	type Note struct {
		data.Record
		Body string `json:"body"`
	}
	app := warp.New(warp.Config{})
	app.Use(data.Module(), mail.Module(), auth.Module(), stores{"notes", func(db *data.DB) { data.NewStore[Note](db, "users") }})
	want := `warp: the table users is the login's, which warp/auth keeps its users in; give the store of Note another table.`
	if err := app.Err(); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Err = %v\nwant %s", err, want)
	}
}

// startClocked starts an app as startAuth does, with its owner, the
// database's clock, which the login reads too, set to clock.
func startClocked(t *testing.T, vars map[string]string, clock *clock) *warptest.Client {
	t.Helper()
	c, _ := startAuth(t, vars)
	data.For(c.App).SetClock(clock.Now)
	authtest.Owner(t, c)
	return c
}

const tooManyForAccount = "Too many tries for this account; wait 10 minutes, or reset the password."

// Review Focus 4: ten failed logins for one account from ten addresses
// refuse the eleventh from a fresh address, the right password included,
// until ten minutes have passed.
func TestLoginLimitedPerAccountAcrossAddresses(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		at := &clock{now: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)}
		c := startClocked(t, authEnv(t, vars), at)
		try := func(email, password, remote string) *warptest.Response {
			return c.Fork().Do(request(http.MethodPost, "/api/auth/login", map[string]string{"email": email, "password": password}, remote))
		}
		for i := range 10 {
			wantError(t, try(ownerEmail, "wrong", fmt.Sprintf("192.0.2.%d:1000", i+1)), 401, "unauthorized", "That email and password do not match.")
		}
		wantError(t, try(ownerEmail, authtest.Password, "198.51.100.1:1000"), 429, "rate_limited", tooManyForAccount)
		wantError(t, try(" OWNER@example.com", authtest.Password, "198.51.100.2:1000"), 429, "rate_limited", tooManyForAccount)
		// Another account from the same addresses is not refused.
		if _, err := auth.AddUser(ctx, c.App, "clerk@example.com", "clerk password", auth.RoleMember); err != nil {
			t.Fatal(err)
		}
		try("clerk@example.com", "clerk password", "198.51.100.1:1000").Want(200)
		// The session the owner already has is not touched.
		c.Get("/api/auth/me").Want(200)

		at.set(at.Now().Add(10*time.Minute - time.Second))
		wantError(t, try(ownerEmail, authtest.Password, "198.51.100.3:1000"), 429, "rate_limited", tooManyForAccount)
		at.set(at.Now().Add(time.Second))
		try(ownerEmail, authtest.Password, "198.51.100.3:1000").Want(200)
	})
}

// An email no one has is counted the same way, so the answer says nothing
// of who has an account.
func TestAccountCountForAnEmailWithNoUser(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		at := &clock{now: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)}
		c := startClocked(t, authEnv(t, vars), at)
		try := func(email, remote string) *warptest.Response {
			return c.Fork().Do(request(http.MethodPost, "/api/auth/login", map[string]string{"email": email, "password": "wrong"}, remote))
		}
		for i := range 10 {
			try("nobody@example.com", fmt.Sprintf("192.0.2.%d:1000", i+1)).Want(401)
			try(ownerEmail, fmt.Sprintf("192.0.2.%d:1000", i+1)).Want(401)
		}
		none, owner := try("nobody@example.com", "198.51.100.1:1000"), try(ownerEmail, "198.51.100.1:1000")
		wantError(t, none, 429, "rate_limited", tooManyForAccount)
		if none.Status != owner.Status || !bytes.Equal(none.Body, owner.Body) {
			t.Fatalf("an email with no user answered %d %s, one with a user %d %s", none.Status, none.Body, owner.Status, owner.Body)
		}
	})
}

// Review I4: only failures count against an account. Twenty correct
// sign-ins in a row all succeed; failures mixed among successes still
// count, and the tenth refuses the next.
func TestOnlyFailuresCountAgainstAnAccount(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		at := &clock{now: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)}
		c := startClocked(t, authEnv(t, vars), at)
		try := func(password string, i int) *warptest.Response {
			return c.Fork().Do(request(http.MethodPost, "/api/auth/login", map[string]string{"email": ownerEmail, "password": password}, fmt.Sprintf("192.0.2.%d:1000", i+1)))
		}
		for i := range 20 {
			try(authtest.Password, i).Want(200)
		}
		for i := range 9 {
			try("wrong", 20+i).Want(401)
			try(authtest.Password, 40+i).Want(200)
		}
		try("wrong", 60).Want(401) // the tenth failure
		wantError(t, try(authtest.Password, 61), 429, "rate_limited", tooManyForAccount)
	})
}
