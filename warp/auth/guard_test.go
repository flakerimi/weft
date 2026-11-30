package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp"
)

func TestCheckMatchesCan(t *testing.T) {
	// Without the auth module, Check returns the error sentence Can uses.
	noAuthReq := httptest.NewRequest(http.MethodGet, "http://warptest.local/api/check", nil)
	if _, err := Check(noAuthReq, "products:read"); err == nil || err.Error() != "auth: a route guarded by auth.Can was asked with no auth module; list auth.Module() in app/modules.go." {
		t.Fatalf("Check without auth module = %v", err)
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
	m.who = func(r *http.Request) (User, error) {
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
	h := app.Handler()

	for _, role := range []string{"", RoleViewer, RoleMember, RoleAdministrator, RoleOwner} {
		activeRole = role
		for _, perm := range perms {
			canW := httptest.NewRecorder()
			h.ServeHTTP(canW, httptest.NewRequest(http.MethodGet, "http://warptest.local/api/can/"+perm, nil))

			checkW := httptest.NewRecorder()
			h.ServeHTTP(checkW, httptest.NewRequest(http.MethodGet, "http://warptest.local/api/check/"+perm, nil))

			if checkW.Code != canW.Code || checkW.Body.String() != canW.Body.String() {
				t.Fatalf("role %q on %s:\nCheck = %d %s\nCan   = %d %s", role, perm, checkW.Code, checkW.Body.String(), canW.Code, canW.Body.String())
			}
		}
	}

	// Ensure PermissionOf(Can("x:read")) is "x:read".
	if got := warp.PermissionOf(Can("x:read")); got != "x:read" {
		t.Fatalf("PermissionOf(Can(x:read)) = %q, want x:read", got)
	}
	_ = errors.New
}
