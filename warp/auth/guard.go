package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/flakerimi/weft/internal/datahook"
	"github.com/flakerimi/weft/warp"
)

func init() {
	resolveFromReq := func(r *http.Request) (int64, bool) {
		if r == nil {
			return 0, false
		}
		if u, ok := UserOf(r.Context()); ok && u.ID > 0 {
			return u.ID, true
		}
		if m, _ := r.Context().Value(moduleKey{}).(*module); m != nil && m.who != nil {
			if u, err := m.who(r); err == nil && u.ID > 0 {
				return u.ID, true
			}
		}
		return 0, false
	}
	datahook.SetRequestUserIDLookup(resolveFromReq)
	datahook.SetUserIDLookup(func(ctx context.Context) (int64, bool) {
		if u, ok := UserOf(ctx); ok && u.ID > 0 {
			return u.ID, true
		}
		if r := warp.Request(ctx); r != nil {
			return resolveFromReq(r)
		}
		return 0, false
	})
}

// The guard's answers.
const (
	errNoSession = "Sign in to do that."
	errCannot    = "Your account cannot do that."
)

type moduleKey struct{}

type userKey struct{}

// carry puts the module on the context of every API request, for Can's guard
// to find, since a route option is made before any app exists.
func (m *module) carry(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), moduleKey{}, m)))
	})
}

// Can is the route option that records permission on the route and guards
// it: a request without a session or a good API key is answered 401, and one
// whose role lacks the permission 403. A request with Authorization: Bearer
// is read as a key, acting with the lower of its role and its user's, and
// never as a cookie. The user is read from the users table on every
// request, so a removed user is out at once and a changed role counts at
// once; UserOf gives it to the handler. What a role is allowed is Allows's
// answer. An app that lists no auth module, or gives Can a permission that is
// not resource:action, has a registration mistake that says so.
func Can(permission string) warp.RouteOption {
	var opts []warp.RouteOption
	if !permissionForm.MatchString(permission) {
		opts = append(opts, warp.MistakeOption(fmt.Sprintf("auth.Can has the permission %q; write it as resource:action in lower case, such as products:read.", permission)))
	}
	opts = append(opts, warp.Permission(permission), warp.Requires("auth", "auth.Module()"), warp.With(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, err := Check(r, permission)
			if err != nil {
				warp.WriteError(w, r, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
		})
	}))
	return warp.Options(opts...)
}

// Check makes Can's decision for a request outside a route option: it returns
// the signed-in or key-authenticated user when allowed, or the same 401 or 403
// error that Can answers (warp.WriteError writes it). An empty or malformed
// permission, a nil request, or a request without the auth module returns an
// error sentence.
func Check(r *http.Request, permission string) (User, error) {
	if r == nil {
		return User{}, errors.New("auth: Check was given a nil request; pass the handler's *http.Request.")
	}
	m, _ := r.Context().Value(moduleKey{}).(*module)
	if m == nil {
		return User{}, errors.New("auth: a route guarded by auth.Can was asked with no auth module; list auth.Module() in app/modules.go.")
	}
	if !permissionForm.MatchString(permission) {
		return User{}, fmt.Errorf("auth: Check has the permission %q; write it as resource:action in lower case, such as products:read.", permission)
	}
	u, err := m.who(r)
	if err != nil {
		return User{}, err
	}
	if !m.roles.allowed(u.Role, permission) {
		return User{}, warp.Forbidden(errCannot)
	}
	return u, nil
}

// UserOf returns the signed-in user of a route guarded by Can, read when the
// request came in.
func UserOf(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(userKey{}).(User)
	return u, ok
}

// Per gives a resource a permission per action, for data.Resource: list and
// show need <resource>:read, create <resource>:create, update
// <resource>:edit and remove <resource>:delete; any other action
// <resource>:<action>.
func Per(resource string) func(action string) []warp.RouteOption {
	return func(action string) []warp.RouteOption {
		verb := action
		switch action {
		case "list", "show":
			verb = "read"
		case "update":
			verb = "edit"
		case "remove":
			verb = "delete"
		}
		return []warp.RouteOption{Can(resource + ":" + verb)}
	}
}
