package dbtest

import (
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp/auth"
	"github.com/flakerimi/weft/warp/auth/authtest"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/mail/mailtest"
	"github.com/flakerimi/weft/warp/warptest"
)

// The login on each engine: what its tables and queries do with the
// engine's types, clock and locks.

// A reset ends every session and deletes every API key of the user, and
// only the user's.
func TestResetEndsSessionsAndKeys(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c := startShop(t, keysOn(t, vars))
		k := makeKey(t, c, "Script", auth.RoleOwner, 30)
		elsewhere := c.Fork()
		login(elsewhere, ownerEmail, authtest.Password).Want(200)
		other, member := authtest.As(t, c, auth.RoleMember)
		makeKey(t, other, "Theirs", auth.RoleMember, 30)
		if n := rows(t, c, `WHERE "user_id" = 1`); n != 2 {
			t.Fatalf("%d sessions of the owner before the reset, want 2", n)
		}

		c.Fork().Post("/api/auth/forgot", map[string]string{"email": ownerEmail}).Want(204)
		setPassword(c.Fork(), mailtest.Token(t, mailtest.Last(t, c.App, ownerEmail)), newPassword).Want(200)

		if n := rows(t, c, `WHERE "user_id" = 1`); n != 1 {
			t.Fatalf("%d sessions of the owner after the reset, want the reset's own", n)
		}
		if n := rows(t, c, `WHERE "user_id" = ?`, member.ID); n != 1 {
			t.Fatalf("%d sessions of the member after the owner's reset, want 1", n)
		}
		c.Get("/api/auth/me").Want(401)
		elsewhere.Get("/api/auth/me").Want(401)
		other.Get("/api/auth/me").Want(200)
		wantError(t, bearer(c, k.Secret, http.MethodGet, "/api/things", nil), 401, "unauthorized", keyNotValid)
		if n := rowsIn(t, c, "api_keys"); n != 1 {
			t.Fatalf("%d keys after the reset, want the member's alone", n)
		}
	})
}

// An invitation's link makes one account, however many use it at once.
func TestInvitationUsedOnce(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		authtest.Owner(t, c)
		const email = "asked@example.com"
		c.Post("/api/auth/invitations", map[string]string{"email": email, "role": "member"}).Want(201)
		token := mailtest.Token(t, mailtest.Last(t, c.App, email))
		const tries = 8
		answers := make([]*warptest.Response, tries)
		var wg sync.WaitGroup
		for i := range tries {
			f := c.Fork()
			wg.Go(func() { answers[i] = setPassword(f, token, newPassword) })
		}
		wg.Wait()
		made := 0
		for _, res := range answers {
			switch res.Status {
			case 200:
				made++
			case 403:
				wantError(t, res, 403, "forbidden", linkGone)
			default:
				t.Errorf("a use of the invitation answered %d %s", res.Status, res.Body)
			}
		}
		if made != 1 {
			t.Fatalf("%d uses of one invitation made an account, want 1", made)
		}
		if n := rowsIn(t, c, "users"); n != 2 {
			t.Fatalf("%d users, want the owner and the one invited", n)
		}
		if n := rowsIn(t, c, "invitations"); n != 0 {
			t.Fatalf("%d invitations kept after the link was used", n)
		}
		login(c.Fork(), email, newPassword).Want(200)
	})
}

// Two sign-ins at once to one account each get a session of their own.
func TestConcurrentLogins(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		authtest.Owner(t, c)
		const tries = 6
		clients := make([]*warptest.Client, tries)
		answers := make([]*warptest.Response, tries)
		var wg sync.WaitGroup
		for i := range tries {
			clients[i] = c.Fork()
			remote := "192.0.2." + strconv.Itoa(10+i) + ":1000" // each from its own address, under the limit per address
			wg.Go(func() {
				answers[i] = clients[i].Do(request(http.MethodPost, "/api/auth/login", map[string]string{"email": ownerEmail, "password": authtest.Password}, remote))
			})
		}
		wg.Wait()
		for i, res := range answers {
			res.Want(200)
			clients[i].Get("/api/auth/me").Want(200)
		}
		if n := rows(t, c, `WHERE "user_id" = 1`); n != tries+1 {
			t.Fatalf("%d sessions, want %d", n, tries+1)
		}
		// And failed ones at once are each counted against the account.
		for i := range tries {
			f := c.Fork()
			wg.Go(func() {
				f.Do(request(http.MethodPost, "/api/auth/login", map[string]string{"email": ownerEmail, "password": "wrong, for tests"}, "203.0.113."+strconv.Itoa(1+i)+":1000")).Want(401)
			})
		}
		wg.Wait()
		for i := range 10 - tries - 1 {
			c.Fork().Do(request(http.MethodPost, "/api/auth/login", map[string]string{"email": ownerEmail, "password": "wrong, for tests"}, "198.51.100."+strconv.Itoa(1+i)+":1000")).Want(401)
		}
		// The tenth failure was the last the account takes.
		c.Fork().Do(request(http.MethodPost, "/api/auth/login", map[string]string{"email": ownerEmail, "password": "wrong, for tests"}, "192.0.2.77:1000")).Want(401)
		wantError(t, c.Fork().Do(request(http.MethodPost, "/api/auth/login", map[string]string{"email": ownerEmail, "password": authtest.Password}, "192.0.2.78:1000")), 429, "rate_limited", tooManyForAccount)
	})
}

// The database's Now is the engine's own clock, in UTC, to the microsecond
// it keeps, and a time written by it reads back and compares as it was.
func TestNowAgainstTheEngineClock(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, _ := startAuth(t, authEnv(t, vars))
		db := data.For(c.App)
		now := db.Now()
		if now.Location() != time.UTC || now.Nanosecond()%1000 != 0 {
			t.Fatalf("Now = %v, want UTC to the microsecond", now)
		}
		clockSQL := map[string]string{
			"sqlite":   `SELECT strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`,
			"postgres": `SELECT CURRENT_TIMESTAMP`,
			"mysql":    `SELECT UTC_TIMESTAMP(6)`,
		}[vars["DB_DRIVER"]]
		var engine storedTime
		if err := db.QueryRow(ctx, clockSQL).Scan(&engine); err != nil {
			t.Fatal(err)
		}
		if d := engine.Sub(now); d < -5*time.Second || d > 5*time.Second {
			t.Fatalf("the engine's clock says %v, Now %v", engine.Time, now)
		}
		// A session made now expires in 30 days by the engine's clock too.
		authtest.Owner(t, c)
		var ends storedTime
		if err := db.QueryRow(ctx, onEngine(c, `SELECT "expires_at" FROM "sessions" WHERE "user_id" = 1`)).Scan(&ends); err != nil {
			t.Fatal(err)
		}
		if d := ends.Sub(engine.Add(30 * 24 * time.Hour)); d < -5*time.Second || d > 5*time.Second {
			t.Fatalf("the session ends %v, want 30 days from %v", ends.Time, engine.Time)
		}
		// Moved clocks move every time the login keeps: a session past its
		// end by the moved clock is out, and the next sign-in removes it.
		at := &clock{now: ends.Time}
		db.SetClock(at.Now)
		c.Get("/api/auth/me").Want(401)
		login(c.Fork(), ownerEmail, authtest.Password).Want(200)
		if n := rows(t, c, `WHERE "user_id" = 1`); n != 1 || rows(t, c, `WHERE "expires_at" = ?`, stampFor(c, ends.Time)) != 0 {
			t.Fatalf("%d sessions after a sign-in, want the new one alone", n)
		}
	})
}
