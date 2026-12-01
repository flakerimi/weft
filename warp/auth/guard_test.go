package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp"
)

func TestCheckMatchesCan(t *testing.T) {
	// Minor 6: Check(nil, ...) gets its own sentence.
	if _, err := Check(nil, "products:read"); err == nil || !strings.Contains(err.Error(), "nil request") || !strings.HasSuffix(err.Error(), ".") {
		t.Fatalf("Check(nil) = %v, want nil request sentence", err)
	}

	// Without the auth module, Check returns the error sentence Can uses.
	noAuthReq := httptest.NewRequest(http.MethodGet, "http://warptest.local/api/check", nil)
	if _, err := Check(noAuthReq, "products:read"); err == nil || err.Error() != "auth: a route guarded by auth.Can was asked with no auth module; list auth.Module() in app/modules.go." {
		t.Fatalf("Check without auth module = %v", err)
	}

	// I1: Can("") or an invalid permission is a registration mistake on the app.
	badApp := warp.New(warp.Config{})
	badApp.Use(newModule(time.Now))
	badApp.Handle("GET /empty", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}), Can(""))
	if err := badApp.Err(); err == nil || !strings.Contains(err.Error(), "auth.Can") {
		t.Fatalf("Can(\"\") app.Err() = %v, want registration mistake", err)
	}

	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	m := newModule(func() time.Time { return now })
	m.secret = []byte("a secret of at least thirty-two bytes, for tests")
	m.roles, _ = newRoles([]grant{{role: RoleAdministrator, permissions: []string{"reports:export"}}})

	usersByRole := map[string]User{
		RoleViewer:        {Email: "viewer@example.com", Role: RoleViewer},
		RoleMember:        {Email: "member@example.com", Role: RoleMember},
		RoleAdministrator: {Email: "admin@example.com", Role: RoleAdministrator},
		RoleOwner:         {Email: "owner@example.com", Role: RoleOwner},
	}

	var activeRole string
	var whoErr error
	m.who = func(r *http.Request) (User, error) {
		if whoErr != nil {
			return User{}, whoErr
		}
		if activeRole == "" {
			return User{}, warp.Unauthorized(errNoSession)
		}
		u, ok := usersByRole[activeRole]
		if !ok {
			return User{}, warp.Unauthorized(errNoSession)
		}
		return u, nil
	}

	app := warp.New(warp.Config{})
	app.Wrap(m.carry)
	perms := []string{"products:read", "products:create", "users:read", "reports:export"}
	for _, perm := range perms {
		p := perm
		app.Handle("GET /can/"+p, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := UserOf(r.Context())
			if !ok {
				t.Errorf("missing user in Can route for %s", p)
			}
			warp.WriteJSON(w, http.StatusOK, u)
		}), Can(p), warp.Name("can_"+p))

		app.Handle("GET /check/"+p, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, err := Check(r, p)
			if err != nil {
				warp.WriteError(w, r, err)
				return
			}
			warp.WriteJSON(w, http.StatusOK, u)
		}), warp.Name("check_"+p))
	}
	app.Handle("GET /check_empty", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := Check(r, "")
		if err == nil {
			t.Error("Check(r, \"\") = nil, want error")
		}
		warp.WriteError(w, r, err)
	}), warp.Name("check_empty"))
	h := app.Handler()

	// Minor 2: Fixed table of expected statuses per role and permission, so
	// removing the role check from Check fails this test directly.
	expected := map[string]map[string]int{
		"": {
			"products:read":   http.StatusUnauthorized,
			"products:create": http.StatusUnauthorized,
			"users:read":      http.StatusUnauthorized,
			"reports:export":  http.StatusUnauthorized,
		},
		RoleViewer: {
			"products:read":   http.StatusOK,
			"products:create": http.StatusForbidden,
			"users:read":      http.StatusForbidden,
			"reports:export":  http.StatusForbidden,
		},
		RoleMember: {
			"products:read":   http.StatusOK,
			"products:create": http.StatusOK,
			"users:read":      http.StatusForbidden,
			"reports:export":  http.StatusForbidden,
		},
		RoleAdministrator: {
			"products:read":   http.StatusOK,
			"products:create": http.StatusOK,
			"users:read":      http.StatusOK,
			"reports:export":  http.StatusOK,
		},
		RoleOwner: {
			"products:read":   http.StatusOK,
			"products:create": http.StatusOK,
			"users:read":      http.StatusOK,
			"reports:export":  http.StatusOK,
		},
	}

	for _, role := range []string{"", RoleViewer, RoleMember, RoleAdministrator, RoleOwner} {
		activeRole = role
		for _, perm := range perms {
			wantCode := expected[role][perm]

			canW := httptest.NewRecorder()
			h.ServeHTTP(canW, httptest.NewRequest(http.MethodGet, "http://warptest.local/api/can/"+perm, nil))

			checkW := httptest.NewRecorder()
			h.ServeHTTP(checkW, httptest.NewRequest(http.MethodGet, "http://warptest.local/api/check/"+perm, nil))

			if checkW.Code != wantCode || canW.Code != wantCode || checkW.Body.String() != canW.Body.String() {
				t.Fatalf("role %q on %s: want %d\nCheck = %d %s\nCan   = %d %s", role, perm, wantCode, checkW.Code, checkW.Body.String(), canW.Code, canW.Body.String())
			}
		}

		// I1: Check(r, "") is always an error, even for the owner.
		emptyW := httptest.NewRecorder()
		h.ServeHTTP(emptyW, httptest.NewRequest(http.MethodGet, "http://warptest.local/api/check_empty", nil))
		if emptyW.Code == http.StatusOK {
			t.Fatalf("Check(r, \"\") for role %q answered 200", role)
		}
	}

	// I1: A database error in Check is never "allowed".
	activeRole = RoleOwner
	whoErr = errors.New("database is unavailable")
	dbErrW := httptest.NewRecorder()
	h.ServeHTTP(dbErrW, httptest.NewRequest(http.MethodGet, "http://warptest.local/api/check/products:read", nil))
	if dbErrW.Code != http.StatusInternalServerError {
		t.Fatalf("Check with database error answered %d, want 500", dbErrW.Code)
	}
	whoErr = nil

	// Ensure PermissionOf(Can("x:read")) is "x:read".
	if got := warp.PermissionOf(Can("x:read")); got != "x:read" {
		t.Fatalf("PermissionOf(Can(x:read)) = %q, want x:read", got)
	}
}
