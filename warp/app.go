package warp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"sync"

	"github.com/flakerimi/weft/internal/datahook"
	"github.com/flakerimi/weft/internal/eventhook"
)

// Module is one part of an app: it registers its routes on the app it is
// given. Modules are listed in the app's modules.go, never registered from an
// init function.
type Module interface {
	Name() string
	Register(app *App) error
}

// Migrator is a module that brings its storage up to date before the app
// starts.
type Migrator interface {
	Migrate(ctx context.Context) error
}

// Starter is a module with work to start before the app serves.
type Starter interface {
	Start(ctx context.Context) error
}

// Stopper is a module with work to stop after the app has stopped serving.
type Stopper interface {
	Stop(ctx context.Context) error
}

// Differ is a module that compares its storage with the app's registered models
// when WARP_DB_DIFF=1 is set, without migrating or starting.
type Differ interface {
	Diff(ctx context.Context, w io.Writer) (matched bool, err error)
}

// Route describes one registered route. Module is the name of the module
// whose Register added it, empty for a route added outside one. Name is the
// one Name gave, or one made from the method and path. Path has /api in
// front; In and Out are nil for a route registered with Handle. Permission
// is the one Permission recorded.
type Route struct {
	Module, Name, Method, Path string
	In, Out                    reflect.Type
	Status                     int
	Permission                 string
}

// RouteOption changes one route.
type RouteOption func(*routeConfig)

type routeConfig struct {
	status     int
	statusSet  bool // Status was given
	name       string
	nameSet    bool // Name was given
	permission string
	streaming  bool
	wraps      []func(http.Handler) http.Handler
	requires   []required
	mistakes   []string
}

// MistakeOption returns a RouteOption that records a registration mistake on
// the route when it is registered.
func MistakeOption(message string) RouteOption {
	return func(c *routeConfig) { c.mistakes = append(c.mistakes, message) }
}

// required is a module a route needs, and what makes it, for the sentence.
type required struct{ module, constructor string }

// Requires records that the route needs the module named module, made by
// constructor (as "auth.Module()"), for an option that guards a route with a
// module's help, such as auth.Can, which is made before any app exists. An
// app that lists no module of that name, when Err is asked, has a mistake:
// route "GET /x" needs the "auth" module; list auth.Module() in
// app/modules.go.
func Requires(module, constructor string) RouteOption {
	return func(c *routeConfig) { c.requires = append(c.requires, required{module, constructor}) }
}

// Name names the route within its module, in place of the name made from its
// method and path. Two routes of one module with one name are a mistake,
// reported by Err; routes added outside a module are not checked.
func Name(name string) RouteOption {
	return func(c *routeConfig) { c.name, c.nameSet = name, true }
}

// Permission records the permission the route needs, for Routes to report.
// It does not guard the route: the module that enforces permissions supplies
// an option that does, built with Options.
func Permission(permission string) RouteOption {
	return func(c *routeConfig) { c.permission = permission }
}

// PermissionOf returns the permission Permission recorded among opts, or ""
// when none was given.
func PermissionOf(opts ...RouteOption) string {
	var c routeConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&c)
		}
	}
	return c.permission
}

// Streaming marks a route that streams or takes a large body, exempting it from
// the middleware's and WrapAll's per-request timeout, and ending its requests
// at once when the app begins to stop.
func Streaming() RouteOption {
	return func(c *routeConfig) { c.streaming = true }
}

type streamingKey struct{}

// IsStreamingRequest reports whether r is on a route marked with Streaming.
func IsStreamingRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	ok, _ := r.Context().Value(streamingKey{}).(bool)
	return ok
}

// stopStreams cancels the context of a Streaming route when a.streamStop is
// closed (including when the request begins after a stop has already started).
func (a *App) stopStreams(h http.Handler) http.Handler {
	stopCh := a.streamStop
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		select {
		case <-stopCh:
			cancel()
			h.ServeHTTP(w, r.WithContext(ctx))
			return
		default:
		}
		done := make(chan struct{})
		defer close(done)
		go func() {
			select {
			case <-stopCh:
				cancel()
			case <-done:
			}
		}()
		h.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Options makes one route option out of several, applied in the order given,
// so a package can write an option that, say, records a permission and
// guards the route with With.
func Options(opts ...RouteOption) RouteOption {
	return func(c *routeConfig) {
		for _, opt := range opts {
			opt(c)
		}
	}
}

// With puts mw around this route alone, inside every Wrap. The first With
// given is the outermost.
func With(mw func(http.Handler) http.Handler) RouteOption {
	return func(c *routeConfig) { c.wraps = append(c.wraps, mw) }
}

// Status sets the status a typed route answers with. A route registered with
// Handle answers as its handler does; Routes reports the status given. A code
// outside 200 to 599 is a mistake, reported by Err: a 1xx is not an answer.
func Status(code int) RouteOption {
	return func(c *routeConfig) { c.status, c.statusSet = code, true }
}

// App is a Weft app: its configuration, its modules and its API, which it
// serves under /api.
type App struct {
	cfg Config
	mux *http.ServeMux
	xo  *http.CrossOriginProtection // shared by every request

	mu         sync.Mutex
	modules    []Module
	names      map[string]bool
	current    string               // the module whose Register is running
	routeNames map[string]routeName // a module's name and a route's name to the route
	needs      []routeNeed          // the modules routes need, by Requires
	routes     []Route
	plans      []*plan                           // each route's binding plan, beside routes; nil for Handle
	streaming  map[string]bool                   // exact method+path or path of routes marked with Streaming
	wraps      []func(http.Handler) http.Handler // around the API, by Wrap
	wrapsAll   []func(http.Handler) http.Handler // around everything, by WrapAll
	provided   map[reflect.Type]any
	badConfig  []error // the configuration's problems New found, beside cfg.Err
	mistakes   []error // the registration mistakes
	started    bool
	running    []Module      // the modules Start started, which Stop stops
	streamStop chan struct{} // closed when a stop begins, to end Streaming routes at once
	streamOnce sync.Once
	// Pending resource topic declarations (from data.Resource before events.Module
	// is registered), drained by warp/events.
	pendingTopics [][2]string
}

func init() {
	eventhook.SetPendingTopicHooks(
		func(app any, topic, permission string) {
			if a, _ := app.(*App); a != nil {
				a.mu.Lock()
				a.pendingTopics = append(a.pendingTopics, [2]string{topic, permission})
				a.mu.Unlock()
			}
		},
		func(app any) [][2]string {
			a, _ := app.(*App)
			if a == nil {
				return nil
			}
			a.mu.Lock()
			out := a.pendingTopics
			a.pendingTopics = nil
			a.mu.Unlock()
			return out
		},
	)
	datahook.SetAppModuleHooks(
		func(app any, module, sentence string) {
			if a, _ := app.(*App); a != nil {
				a.requireModule(module, sentence)
			}
		},
		func(app any, name string) bool {
			if a, _ := app.(*App); a != nil {
				return a.hasModule(name)
			}
			return false
		},
	)
}

// New returns an app configured by cfg, with no modules. A mistake in cfg is
// reported by Err, and by Run.
func New(cfg Config) *App {
	xo, bad := cfg.xo, []string(nil)
	if xo == nil || !slices.Equal(cfg.TrustedOrigins, cfg.xoFor) {
		xo, bad = newOriginProtection(cfg.TrustedOrigins) // a Config made by hand, or changed since
	}
	a := &App{
		cfg:        cfg.withDefaults(),
		mux:        http.NewServeMux(),
		xo:         xo,
		names:      map[string]bool{},
		routeNames: map[string]routeName{},
		streaming:  map[string]bool{},
		provided:   map[reflect.Type]any{},
		streamStop: make(chan struct{}),
	}
	for _, o := range bad {
		a.badConfig = append(a.badConfig, fmt.Errorf("warp: TrustedOrigins has %q; write each origin like https://admin.example.com.", o))
	}
	return a
}

// Config returns the app's configuration, with its defaults filled in.
func (a *App) Config() Config { return a.cfg }

// Use registers each module at once, in order. A module's Register may call
// Use itself; while the inner module registers, its routes are its own. A
// mistake is reported by Err.
func (a *App) Use(modules ...Module) {
	for _, m := range modules {
		name := m.Name()
		a.mu.Lock()
		if a.started {
			a.mu.Unlock()
			a.fail("Use was called after the app started; list every module before Serve or Start.")
			return
		}
		if a.names[name] {
			a.mu.Unlock()
			a.fail("two modules are named %q; give one another name.", name)
			continue
		}
		a.names[name] = true
		a.modules = append(a.modules, m)
		a.mu.Unlock()
		if err := a.register(m); err != nil {
			a.fail("module %q could not register: %w", name, err)
		}
	}
}

// routeNeed is a module a route needs.
type routeNeed struct {
	route    string
	sentence string
	required
}

// requireModule records that the app must list the module named module, or
// else report sentence as a registration mistake when Err, Start or Serve is
// called.
func (a *App) requireModule(module, sentence string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, n := range a.needs {
		if n.module == module && n.sentence == sentence {
			return
		}
	}
	a.needs = append(a.needs, routeNeed{sentence: sentence, required: required{module: module}})
}

// needsMissing returns a mistake for each module a route or model needs that
// the app does not list. a.mu is held.
func (a *App) needsMissing() []error {
	var errs []error
	for _, n := range a.needs {
		if !a.names[n.module] {
			if n.sentence != "" {
				errs = append(errs, fmt.Errorf("warp: %s", n.sentence))
			} else {
				errs = append(errs, fmt.Errorf("warp: route %q needs the %q module; list %s in app/modules.go.", n.route, n.module, n.constructor))
			}
		}
	}
	return errs
}

// routeName is the route a module's route name was given to, and whether it
// was given with Name.
type routeName struct {
	route string
	named bool
}

// Module returns the name of the module whose Register is running, or "" when
// none is: the module a route added now belongs to. A package that registers
// routes for a module, as data.Resource does, reads it to name them.
func (a *App) Module() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.current
}

// register runs m's Register with m as the current module.
func (a *App) register(m Module) error {
	a.mu.Lock()
	outer := a.current
	a.current = m.Name()
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.current = outer
		a.mu.Unlock()
	}()
	return m.Register(a)
}

// Provide stores value as the one value of its Go type T, for a later module
// to get with Need. A module calls it from its Register. A second value of
// one type, or a Provide after the app started, is a mistake, reported by
// Err.
func Provide[T any](app *App, value T) {
	t := reflect.TypeFor[T]()
	app.mu.Lock()
	_, taken := app.provided[t]
	started := app.started
	if !started && !taken {
		app.provided[t] = value
	}
	app.mu.Unlock()
	switch {
	case started:
		app.fail("Provide was called after the app started; provide every value in a module's Register.")
	case taken:
		app.fail("two modules provide a %s; list only one of them.", t)
	}
}

// Lookup returns the value of type T that a module provided with Provide, and
// whether one was provided, without recording a mistake when none was.
func Lookup[T any](app *App) (T, bool) {
	if app == nil {
		var zero T
		return zero, false
	}
	t := reflect.TypeFor[T]()
	app.mu.Lock()
	v, ok := app.provided[t]
	app.mu.Unlock()
	if !ok {
		var zero T
		return zero, false
	}
	value, _ := v.(T)
	return value, true
}

// Need returns the value of type T that the module named module provided.
// When there is none it returns the zero T and records a mistake, reported
// by Err, that says to list that module first; after the app started it is
// also logged. A module wraps it in a typed function of its own, such as
// data.For(app).
func Need[T any](app *App, module string) T {
	t := reflect.TypeFor[T]()
	app.mu.Lock()
	v, ok := app.provided[t]
	current := app.current
	app.mu.Unlock()
	if !ok {
		if current != "" {
			app.fail("module %q needs the %q module; list %s.Module() before it in app/modules.go.", current, module, module)
		} else {
			app.fail("the app needs the %q module; list %s.Module() in app/modules.go.", module, module)
		}
		var zero T
		return zero
	}
	value, _ := v.(T) // a nil interface value is stored as nil
	return value
}

// Handle registers h at pattern, which is a method, a space and a path
// without /api in front ("GET /export.csv"), or a path alone for every
// method. A mistake is reported by Err.
func (a *App) Handle(pattern string, h http.Handler, opts ...RouteOption) {
	method, path := "", pattern
	if i := strings.IndexAny(pattern, " \t"); i >= 0 {
		method, path = pattern[:i], strings.TrimLeft(pattern[i:], " \t")
	}
	a.route(method, path, nil, nil, nil, 0, func(int) http.Handler { return h }, opts, nil)
}

// route registers the handler mk makes at /api plus path, for method or, when
// method is empty, for every method. Handle and the typed routes register
// through it; p is a typed route's binding plan, kept for Describe, and nil
// for Handle. mk is given the status the route answers with: status, unless
// a Status option changes it, and 204 when out is None. mistakes are the
// ones the caller found in the route's input; each is reported, after the
// route's own, and any mistake leaves the route unregistered. A route
// registered after the app started reports that alone.
func (a *App) route(method, path string, in, out reflect.Type, p *plan, status int, mk func(status int) http.Handler, opts []RouteOption, mistakes []string) {
	name := strings.TrimSpace(method + " " + path)
	a.mu.Lock()
	started := a.started
	a.mu.Unlock()
	if started {
		a.fail("route %q was registered after the app started; register every route before Serve or Start.", name)
		return
	}
	ok := true
	switch {
	case !strings.HasPrefix(path, "/"):
		a.fail("route %q has a path that does not start with /; write it as %q.", name, strings.TrimSpace(method+" /"+path))
		ok = false
	case strings.HasPrefix(path, "/api/"):
		a.fail("route %q already gets /api in front; write it as %q.", path, strings.TrimPrefix(path, "/api"))
		ok = false
	}
	rc := routeConfig{status: status}
	for _, opt := range opts {
		opt(&rc)
	}
	if rc.statusSet && (rc.status < 200 || rc.status > 599) {
		a.fail("%s: Status(%d) is not a status a route can answer with; use one from 200 to 599.", name, rc.status)
		ok = false
	}
	if rc.nameSet && rc.name == "" {
		a.fail(`Name("") is empty; give the route a name.`)
		ok = false
	}
	if rc.streaming && (strings.Contains(path, "{") || strings.Contains(path, "}") || strings.HasSuffix(path, "/")) {
		a.fail("route %q has Streaming() on a pattern with a wildcard or trailing slash; streaming routes are plain paths.", name)
		ok = false
	}
	for _, m := range rc.mistakes {
		a.fail("%s: %s", name, m)
		ok = false
	}
	for _, m := range mistakes {
		a.fail("%s: %s", name, m)
		ok = false
	}
	if !ok {
		return
	}
	if !rc.nameSet {
		rc.name = defaultName(method, path)
	}
	// Names are unique within a module. The same pattern twice is left to the
	// mux, whose reason says more.
	a.mu.Lock()
	module := a.current
	key := module + "\x00" + rc.name
	other, clash := a.routeNames[key]
	a.mu.Unlock()
	if module != "" && clash && other.route != name {
		if other.named && rc.nameSet {
			a.fail("module %q has two routes named %q (%s and %s); give them different names.", module, rc.name, other.route, name)
		} else {
			a.fail("module %q has two routes named %q (%s and %s); give one a warp.Name.", module, rc.name, other.route, name)
		}
		return
	}
	if out == noneType {
		rc.status = http.StatusNoContent
	}
	h := mk(rc.status)
	for i := len(rc.wraps) - 1; i >= 0; i-- {
		h = rc.wraps[i](h)
	}
	if rc.streaming {
		h = a.stopStreams(h)
	}
	pattern := strings.TrimSpace(method + " /api" + path)
	if err := register(a.mux, pattern, h); err != nil {
		if m := conflictWith.FindStringSubmatch(err.Error()); m != nil {
			a.fail("route %q conflicts with %s, registered before it; give one of them another path.", name, strings.Replace(m[1], " /api/", " /", 1))
		} else {
			a.fail("route %q cannot be registered: %v", name, err)
		}
		return
	}
	a.mu.Lock()
	if rc.streaming {
		a.streaming[pattern] = true
	}
	if module != "" {
		a.routeNames[key] = routeName{name, rc.nameSet}
	}
	for _, req := range rc.requires {
		a.needs = append(a.needs, routeNeed{route: name, required: req})
	}
	if len(a.routes) == 0 {
		appsWithRoutes.Add(1) // the package-level Serve cannot describe it
	}
	a.routes = append(a.routes, Route{
		Module: module, Name: rc.name, Method: method, Path: "/api" + path,
		In: in, Out: out, Status: rc.status, Permission: rc.permission,
	})
	a.plans = append(a.plans, p)
	a.mu.Unlock()
}

// defaultName is the name of a route given no Name: the static segments of
// its path joined by _, in lower case with - turned to _, and the method and
// _ in front unless the method is GET or empty. Wildcards are left out; a path
// of wildcards alone is index under GET, and the method alone otherwise.
func defaultName(method, path string) string {
	var parts []string
	for seg := range strings.SplitSeq(path, "/") {
		if seg == "" || strings.HasPrefix(seg, "{") {
			continue
		}
		parts = append(parts, strings.ReplaceAll(strings.ToLower(seg), "-", "_"))
	}
	if method != "" && method != http.MethodGet {
		parts = append([]string{strings.ToLower(method)}, parts...)
	}
	if len(parts) == 0 {
		return "index"
	}
	return strings.Join(parts, "_")
}

// registeredAt is where the mux says a pattern was registered, which is
// always this file, so it is left out of the mux's reason.
var registeredAt = regexp.MustCompile(` \(registered at [^)]*\)`)

// register adds pattern to mux, turning the mux's panic into an error of one
// line.
// conflictWith reads the other pattern from the mux's reason for refusing
// one that answers some of the same requests.
var conflictWith = regexp.MustCompile(`conflicts with pattern "([^"]+)"`)

func register(mux *http.ServeMux, pattern string, h http.Handler) (err error) {
	defer func() {
		if v := recover(); v != nil {
			reason := registeredAt.ReplaceAllString(fmt.Sprint(v), "")
			err = errors.New(strings.Join(strings.Fields(reason), " "))
		}
	}()
	mux.Handle(pattern, h)
	return nil
}

// Wrap puts mw around every API request. The first Wrap given is the
// outermost. A Wrap after the app started is a mistake, reported by Err.
func (a *App) Wrap(mw func(http.Handler) http.Handler) {
	a.mu.Lock()
	if a.started {
		a.mu.Unlock()
		a.fail("Wrap was called after the app started; wrap before Serve or Start.")
		return
	}
	defer a.mu.Unlock()
	a.wraps = append(a.wraps, mw)
}

// WrapAll puts mw around every request the app answers: its pages, its files
// and its API, the API's 404s and redirects included, so that a header it
// sets is on every answer. The first WrapAll given is the outermost, and
// every WrapAll is outside every Wrap. Handler, the API alone, is inside
// them too. The App's Serve and Run put them around everything; the
// package-level Serve, as in warp.Serve(dist, app.Handler()), has them
// around the API alone, since it wraps only what it is given. A WrapAll
// after the app started is a mistake, reported by Err.
func (a *App) WrapAll(mw func(http.Handler) http.Handler) {
	a.mu.Lock()
	if a.started {
		a.mu.Unlock()
		a.fail("WrapAll was called after the app started; wrap before Serve or Start.")
		return
	}
	defer a.mu.Unlock()
	a.wrapsAll = append(a.wrapsAll, mw)
}

// hasModule reports whether app lists a module named name.
func (a *App) hasModule(name string) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.names[name]
}

// Mistake records a registration mistake found by a package outside the core,
// such as a module that checks its own types: one sentence that names the
// thing and says what to do. It is reported with the others by Err, Start and
// Serve, with "warp: " in front. A mistake recorded after the app started is
// also logged, since nothing reads Err then.
func (a *App) Mistake(format string, args ...any) { a.fail(format, args...) }

// fail records a registration mistake, with warp: in front. One recorded
// after the app started is logged too, since Run has checked Err by then.
func (a *App) fail(format string, args ...any) {
	err := fmt.Errorf("warp: "+format, args...)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.mistakes = append(a.mistakes, err)
	if a.started {
		slog.Error(err.Error())
	}
}

// Err returns every mistake so far, the configuration's first, joined; nil
// when there is none.
func (a *App) Err() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	all := append([]error{a.cfg.Err()}, a.badConfig...)
	return errors.Join(append(append(all, a.mistakes...), a.needsMissing()...)...)
}

// registrationErr returns the registration mistakes alone, joined, leaving
// out the configuration's problems; nil when there is none.
func (a *App) registrationErr() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return errors.Join(append(slices.Clone(a.mistakes), a.needsMissing()...)...)
}

// Routes returns every route, in the order registered.
func (a *App) Routes() []Route {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.routes)
}

// Handler returns the API alone, at /api/..., inside every Wrap given so far,
// and those inside every WrapAll.
// A state-changing request from another site is a 403 before any Wrap runs.
// A path no route has is a 404 and a method a route does not take is a 405,
// both in the error shape, and so is the redirect of a path that is not clean
// (/api/a//b, a {rest...} route asked without its tail) to the clean one,
// with its status and Location. A panic is logged and answered as a 500.
// Every answer carries Cache-Control: no-store, so no cache keeps what a
// session sees, unless the handler sets a Cache-Control of its own.
func (a *App) Handler() http.Handler { return a.aroundAll(a.api()) }

// api is Handler without the WrapAlls, for serve to put them around the
// pages and the API at once.
func (a *App) api() http.Handler {
	a.mu.Lock()
	wraps := slices.Clone(a.wraps)
	a.mu.Unlock()
	var h http.Handler = http.HandlerFunc(a.dispatch)
	for i := len(wraps) - 1; i >= 0; i-- {
		h = wraps[i](h)
	}
	return noStore(recoverPanics(refuseCrossSite(a.xo, h)))
}

// aroundAll puts every WrapAll around h, the first outermost, and marks
// requests matching a Streaming route before any WrapAll runs, using a fixed
// read-only matcher built once from the registered Streaming patterns.
func (a *App) aroundAll(h http.Handler) http.Handler {
	a.mu.Lock()
	wraps := slices.Clone(a.wrapsAll)
	patterns := make([]string, 0, len(a.streaming))
	for p := range a.streaming {
		patterns = append(patterns, p)
	}
	explicitHead := make(map[string]bool)
	for _, rt := range a.routes {
		if rt.Method == http.MethodHead {
			explicitHead[rt.Path] = true
		}
	}
	a.mu.Unlock()
	for i := len(wraps) - 1; i >= 0; i-- {
		h = wraps[i](h)
	}
	if len(patterns) == 0 {
		return h
	}
	exact := make(map[string]bool, len(patterns)+1)
	for _, p := range patterns {
		exact[p] = true
		if rest, ok := strings.CutPrefix(p, "GET "); ok && !explicitHead[rest] {
			exact["HEAD "+rest] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if exact[r.Method+" "+r.URL.Path] || exact[r.URL.Path] {
			r = r.WithContext(context.WithValue(r.Context(), streamingKey{}, true))
		}
		h.ServeHTTP(w, r)
	})
}

// noStore sets Cache-Control: no-store on the answer before h runs, which h
// may replace.
func noStore(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if w.Header().Get("Cache-Control") == "" {
			w.Header().Set("Cache-Control", "no-store")
		}
		h.ServeHTTP(w, r)
	})
}

// dispatch serves a request through the mux, answering its own 404 and 405
// in the error shape.
func (a *App) dispatch(w http.ResponseWriter, r *http.Request) {
	h, pattern := a.mux.Handler(r)
	if pattern != "" && !muxRedirect(h) {
		a.mux.ServeHTTP(w, r)
		return
	}
	p := &probe{header: http.Header{}}
	h.ServeHTTP(p, r)
	switch p.status {
	case http.StatusMethodNotAllowed:
		allow := p.header.Get("Allow")
		w.Header().Set("Allow", allow)
		WriteError(w, r, &Error{
			Status:  http.StatusMethodNotAllowed,
			Code:    "method_not_allowed",
			Message: fmt.Sprintf("%s does not take %s; use %s.", r.URL.Path, r.Method, allowedList(allow)),
		})
	case http.StatusNotFound:
		WriteError(w, r, NotFound(fmt.Sprintf("Nothing is at %s.", r.URL.Path)))
	case http.StatusMovedPermanently, http.StatusTemporaryRedirect, http.StatusPermanentRedirect, http.StatusFound:
		// The mux's redirect to the clean path, with its body in the error
		// shape.
		to := p.header.Get("Location")
		w.Header().Set("Location", to)
		WriteJSON(w, p.status, errorBody{&Error{Status: p.status, Code: "moved", Message: fmt.Sprintf("This is at %s; ask there.", to)}})
	default:
		h.ServeHTTP(w, r)
	}
}

// redirectType is the type of the handler http.ServeMux returns to send a
// path that is not clean, or a {rest...} or folder route asked without its
// last slash, to the one it serves: http.RedirectHandler's.
var redirectType = reflect.TypeOf(http.RedirectHandler("/", http.StatusMovedPermanently))

// muxRedirect reports whether h is that redirect, which runs no route, so
// dispatch may run it on a probe and answer it in the error shape.
func muxRedirect(h http.Handler) bool { return reflect.TypeOf(h) == redirectType }

// allowedList writes the mux's Allow header as words: "GET, HEAD, POST" is
// "GET or POST". HEAD and OPTIONS are left out when another method is there.
func allowedList(allow string) string {
	var all, named []string
	for m := range strings.SplitSeq(allow, ",") {
		if m = strings.TrimSpace(m); m == "" {
			continue
		}
		all = append(all, m)
		if m != http.MethodHead && m != http.MethodOptions {
			named = append(named, m)
		}
	}
	if len(named) == 0 {
		named = all
	}
	if len(named) < 2 {
		return strings.Join(named, "")
	}
	return strings.Join(named[:len(named)-1], ", ") + " or " + named[len(named)-1]
}

// probe is a ResponseWriter that keeps only the status and the header, to
// read what the mux would answer.
type probe struct {
	header http.Header
	status int
}

func (p *probe) Header() http.Header { return p.header }

func (p *probe) WriteHeader(code int) {
	if p.status == 0 {
		p.status = code
	}
}

func (p *probe) Write(b []byte) (int, error) {
	p.WriteHeader(http.StatusOK)
	return len(b), nil
}

// recoverPanics answers a panic in h as a 500 and logs it with its stack.
func recoverPanics(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			// After the handler wrote, the 500 goes after what it sent, and the body is broken.
			WriteError(w, r, fmt.Errorf("panic: %v\n%s", v, debug.Stack()))
		}()
		h.ServeHTTP(w, r)
	})
}
