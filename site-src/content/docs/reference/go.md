---
title: Go package
description: Everything the warp package exports, with its signature, and the root package's Version.
order: 37
---

Look up here everything `github.com/flakerimi/weft/warp` (standard library only) exports, with its signature and what it does. The packages beside it list theirs in their guides: [data](../guides/data.md#everything-it-exports), [auth and authtest](../guides/login.md#everything-it-exports), [mail and mailtest](../guides/mail.md#everything-it-exports), [middleware](../guides/middleware.md) and [warptest](../guides/warp.md#everything-warptest-exports). See also [Warp](../guides/warp.md), [Typed routes](../guides/routes.md) and [Serving from Go](../guides/go-serving.md).

## App

```go
func New(cfg Config) *App
func (a *App) Config() Config
func (a *App) Use(modules ...Module)
func (a *App) Handle(pattern string, h http.Handler, opts ...RouteOption)
func (a *App) Wrap(mw func(http.Handler) http.Handler)
func (a *App) WrapAll(mw func(http.Handler) http.Handler)
func (a *App) Err() error
func (a *App) Routes() []Route
func (a *App) Handler() http.Handler
func (a *App) Serve(dist fs.FS, opts ...ServeOption) error
func (a *App) Run(ctx context.Context, ln net.Listener, dist fs.FS, opts ...ServeOption) error
func (a *App) Start(ctx context.Context) error
func (a *App) Stop(ctx context.Context) error
func (a *App) Describe() (Description, error)
func (a *App) Mistake(format string, args ...any)
func (a *App) Module() string
func (a *App) ClientIP(r *http.Request) string
func (a *App) ClientKey(r *http.Request) string
func (a *App) IsHTTPS(r *http.Request) bool
```

- `New` makes an app configured by `cfg`, with no modules (zero `Config`: port 8080, 1 MB body limit). `Config` returns the configuration with defaults filled in.
- `Use` calls each module's `Register` at once, in order. Two modules with one name, a `Register` that fails, and a `Use`, `Handle`, `Wrap` or `WrapAll` after the start are mistakes (also logged after start).
- `Handle` mounts `h` at `pattern`: a method, a space and a path without `/api` (`"GET /export.csv"`), or a path alone for every method.
- `Wrap` puts `mw` around every API request, and `WrapAll` around every request (pages, files and API), outside every `Wrap`; the first given is outermost.
- `Err` returns every mistake so far, the configuration's first, joined (nil when none; registration mistakes start `warp: `).
- `Routes` returns every route in registration order. `Describe` returns them with every struct type they take and answer (JSON name, TypeScript type and rules, for `weft gen`); a type it cannot write as TypeScript is a mistake. Its types:

```go
type Description struct {
	Routes []RouteInfo `json:"routes"`
	Types  []TypeInfo  `json:"types"`
}
type RouteInfo struct {
	Module     string            `json:"module"`
	Name       string            `json:"name"`
	Method     string            `json:"method"`
	Path       string            `json:"path"` // with /api in front, as registered: /api/products/{id}
	Status     int               `json:"status"`
	Permission string            `json:"permission"`
	Typed      bool              `json:"typed"`
	PathParams []ParamInfo       `json:"path_params"`
	Query      []ParamInfo       `json:"query"`
	Body       string            `json:"body"`
	Partial    bool              `json:"partial"`
	Output     *OutputInfo       `json:"output"`
	Uploads    map[string]string `json:"uploads,omitempty"`
}
type ParamInfo struct {
	Name     string     `json:"name"`
	TS       string     `json:"ts"`
	Optional bool       `json:"optional"`
	Style    string     `json:"style"`
	Rules    []RuleInfo `json:"rules"`
}
type OutputInfo struct {
	TS   string `json:"ts"`
	List bool   `json:"list"`
}
type TypeInfo struct {
	Name   string      `json:"name"`
	Go     string      `json:"go"`
	Fields []FieldInfo `json:"fields"`
}
type FieldInfo struct {
	Name     string     `json:"name"`
	TS       string     `json:"ts"`
	Optional bool       `json:"optional"`
	Readonly bool       `json:"readonly"`
	Rules    []RuleInfo `json:"rules"`
	Format   string     `json:"format,omitempty"`
	Accept   string     `json:"accept,omitempty"`
	Max      int64      `json:"max,omitempty"`
	Upload   string     `json:"upload,omitempty"`
}
type RuleInfo struct {
	Name string `json:"name"`
	Arg  string `json:"arg"`
}
```
- `Handler` is the API alone (`/api/...`): unknown paths answer 404, wrong methods 405 (`Allow`), unclean paths 3xx (`Location`), and panics 500, all in the error shape, with `Cache-Control: no-store` unless the handler sets its own.
- `Serve` returns `Err()` on a mistake. With `WARP_DESCRIBE=1` it prints `Describe` as JSON and returns without migrating, starting or listening. Otherwise it starts the app (`Start`), listens on `Host` and `Port`, logs `listening on http://localhost:<port>`, and serves (`Run`) until SIGINT or SIGTERM (nil after a clean stop; a second Ctrl-C exits at once; a taken port stops what started: `warp: port 8080 is taken; stop what uses it or set PORT in .env.`). Under `weft dev` (`WEFT_DEV_PARENT=1`) it logs nothing and stops when standard input closes.
- `Run` does the same on `ln` until `ctx` ends: `Migrate`, then `Start`, in order; serves `dist` and the API (`dist` may be nil); when `ctx` ends it ends `Streaming` requests at once, drains other requests for up to 10 seconds, then calls `Stop` in reverse order (10 seconds more). Failed steps stop what started. Timeouts: 10 s headers, 30 s to send the whole request (`Streaming` routes extend their own), 120 s idle. Nil `ln`: `warp: Run needs a listener; call Serve, or pass one from net.Listen.` With `WARP_DESCRIBE=1` it closes `ln` and prints the description (`Start` prints it and exits).
- `Start` runs every `Migrate` and `Start` once without listening; `Stop` stops what started in reverse order within 10 seconds (`warp: module "x" did not stop before the app's time to stop ran out, so the app went on without it; make its Stop return when its context ends.`).
- `Mistake` records a registration mistake with `warp: ` in front. `Module` is the module whose `Register` is running (`""` outside).
- `ClientIP` is the client's address without port, `IsHTTPS` whether it came over HTTPS (`X-Forwarded-For` and `X-Forwarded-Proto` with `TRUST_PROXY` on), and `ClientKey` the IPv4 address or IPv6 /64.

## Module

```go
type Module interface {
	Name() string
	Register(app *App) error
}
type Migrator interface{ Migrate(ctx context.Context) error }
type Starter interface{ Start(ctx context.Context) error }
type Stopper interface{ Stop(ctx context.Context) error }
```

A module registers its routes in `Register`. The three optional interfaces add a step: `Migrate` and `Start` before the app serves, `Stop` after it stops.

```go
func Provide[T any](app *App, value T)
func Need[T any](app *App, module string) T
func Lookup[T any](app *App) (T, bool)
```

`Provide` stores one value of type `T` for the app's lifetime, from a module's `Register`; `Need` returns it, or the zero `T` and a mistake saying to list `module` first; `Lookup` returns it and whether one was provided, without recording a mistake when none was. A second value of one type, or a `Provide` after the start, is a mistake.

## Typed routes

```go
func Get[In, Out any](app *App, path string, fn func(context.Context, In) (Out, error), opts ...RouteOption)
func Post[In, Out any](app *App, path string, fn func(context.Context, In) (Out, error), opts ...RouteOption)
func Put[In, Out any](app *App, path string, fn func(context.Context, In) (Out, error), opts ...RouteOption)
func Patch[In, Out any](app *App, path string, fn func(context.Context, In) (Out, error), opts ...RouteOption)
func Delete[In, Out any](app *App, path string, fn func(context.Context, In) (Out, error), opts ...RouteOption)

type None struct{}

func Request(ctx context.Context) *http.Request
func ResponseHeader(ctx context.Context) http.Header
func Sent(ctx context.Context, key string) bool
func SentKeys(ctx context.Context) []string
```

- Each registers `fn` at `/api` plus `path`. `In` is a struct whose fields are tagged `json`, `query` or `path`, or one field `body:"json"` that takes the whole body, or `None`; it is filled, checked by `Validate`, and given to `fn`. `Out` is answered as JSON: 200, 201 for `Post`, 204 with no body for `None`.
- `Post`, `Put` and `Patch` read a JSON body, at most `MaxBodyBytes`, sent as `application/json` or a `+json` type, and nested at most 64 levels (`The body is nested more than 64 levels deep.`). A wrong value names its field: `price: Send a number.`, `when: Send a time like 2026-11-25T10:00:00Z.`; `null` for a field that cannot be null is `Send a value, not null.`, and a fixed-size array of another length `Send a list of 3 values.` `Get` and `Delete` read none. Taking JSON alone keeps another site from sending a route a body; it does not protect a route that takes none.
- An input that embeds a pointer to a struct, or a struct with a `json` name or `json:"-"`, is a registration mistake.
- `Request` returns the request a typed handler is answering, or nil outside one. On `POST`, `PUT` and `PATCH` its body has already been read.
- `ResponseHeader` returns the headers its answer is sent with, whether it succeeds or fails.
- `Sent` reports whether the JSON body had a top-level key, and `SentKeys` lists them in the body's order. On `Patch` the rules run only on the fields sent, and the body type's own `Validate` method does not run.
- A field with the rule `readonly` is answered and never read, and zero after decoding whatever was sent; on an embedded struct, or inside a type that decodes itself, it is a mistake, and so are two keys of one object that differ only in case; an input or body type with a method `Validate(ctx context.Context) error` has it called once the tag rules pass. A `map[string]string` query field takes `key[name]=value`. An answer holds no `null` list, map or bytes.

## RouteOption

```go
type RouteOption func(*routeConfig)

func With(mw func(http.Handler) http.Handler) RouteOption
func Status(code int) RouteOption
func Name(name string) RouteOption
func Permission(permission string) RouteOption
func PermissionOf(opts ...RouteOption) string
func Streaming() RouteOption
func IsStreamingRequest(r *http.Request) bool
func Options(opts ...RouteOption) RouteOption
func Requires(module, constructor string) RouteOption
func MistakeOption(message string) RouteOption
```

- `With` puts `mw` around one route, inside every `Wrap`; the first given is the outermost.
- `Status` sets the status a typed route answers with, from 200 to 599; any other is a mistake. A route with an output and `Status(204)` or `Status(304)` answers 500 and logs why once.
- `Name` names the route within its module, in place of the name made from its method and path; two routes of one module with one name are a mistake.
- `Permission` records the permission the route needs, and guards nothing; `PermissionOf` returns the permission recorded among `opts`, or `""`.
- `Streaming` marks a route that streams or takes a large body, exempting it from the middleware's per-request timeout and ending it at once on stop; `IsStreamingRequest` reports whether `r` is on one.
- `Options` makes one option of several, in order. `Requires` records that the route needs the module named `module`, made by `constructor`; an app that lists none of that name has a mistake, as `auth.Can` gives one. `MistakeOption` records a registration mistake on the route.

## Commit hooks

```go
func WithCommitHooks(ctx context.Context, owner any) (context.Context, func(committed bool))
func AfterCommit(ctx context.Context, fn func(ctx context.Context))
func AfterCommitFor(ctx context.Context, owner any, fn func(ctx context.Context))
func AfterTx(ctx context.Context, fn func(ctx context.Context, committed bool))
func AfterTxFor(ctx context.Context, owner any, fn func(ctx context.Context, committed bool))
```

- `WithCommitHooks` collects hooks for `owner` (`*data.DB`) and returns a finish function that runs them in registration order when the transaction ends. Each hook receives the outermost transaction's base context (without any transaction). A panic in a hook is recovered and logged, and the rest still run. A nested call on the same owner shares the outer list.
- `AfterCommit` and `AfterCommitFor` run `fn` only when the transaction commits (or at once outside one). `AfterTx` and `AfterTxFor` run `fn` when the transaction ends with `committed` true or false (or at once with `committed=true` outside one).

## Route

```go
type Route struct {
	Module, Name, Method, Path string
	In, Out                    reflect.Type
	Status                     int
	Permission                 string
}
```

One registered route, as `Routes` lists it. `Module` is the module whose `Register` added it, empty outside one. `Path` has `/api` in front; `In` and `Out` are nil for a route mounted with `Handle`.

## Validate

```go
func Validate(v any) error
```

Checks `v`, a struct or a pointer to one, against the `warp` tags of its fields, and of the structs inside it: `required`, `email`, `url`, `min=N`, `max=N`, `enum=a|b` and `date`; `unique` is the store's, and `readonly` checks nothing. It returns nil, or an `*Error` from `Invalid` naming each field that fails, keyed as `address.city`, `lines.0.sku` or `by_name.x.sku`. A pointer that is not nil was sent: every rule applies to what it points at, even a zero, but `required` passes. At most 100 fields are listed, with 16 KiB of keys in all, counted before JSON escaping, so the answer stays under about 100 KB, and none longer than 1 KiB, in field, index and sorted key order; the walk stops when the 100 or the 16 KiB are spent. When one is left out the message is `More fields need attention than are listed; the first N are listed.`, or `More fields need attention than can be listed.` with no `fields`. A value with a pointer cycle is not supported. Typed routes call it on every input.

## Error

```go
type Error struct {
	Status  int               `json:"-"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (e *Error) Error() string

func BadRequest(message string) *Error       // 400 bad_request
func Unauthorized(message string) *Error     // 401 unauthorized
func Forbidden(message string) *Error        // 403 forbidden
func NotFound(message string) *Error         // 404 not_found
func Conflict(message string) *Error         // 409 conflict
func TooLarge(message string) *Error         // 413 too_large
func UnsupportedMedia(message string) *Error // 415 unsupported_media_type
func Invalid(fields map[string]string) *Error // 422 validation
func TooMany(message string) *Error          // 429 rate_limited
func Unavailable(message string) *Error      // 503 unavailable

func WriteJSON(w http.ResponseWriter, status int, v any)
func WriteError(w http.ResponseWriter, r *http.Request, err error)
```

- `Error` returns the message (`Invalid`: `1 field needs attention.` or `N fields need attention.`).
- `WriteJSON` writes `v` as JSON with `status` (top-level nil slice as `[]`, inner nil slice as `null`, no body for 204; unmarshallable values log and answer 500).
- `WriteError` writes `err` as `{"error":{...}}`: an `*Error` (400–599) as it is; anything else logs and answers 500 `internal` without its text.

## Config

```go
type Config struct {
	Host           string   // HOST; empty is every interface
	Port           string   // PORT; default "8080"
	MaxBodyBytes   int64    // MAX_BODY_MB x 1 MiB; default 1 MiB
	TrustProxy     bool     // TRUST_PROXY on: believe X-Forwarded-For and X-Forwarded-Proto
	URL            string   // APP_URL, without a trailing slash; default "http://localhost:" + Port
	TrustedOrigins []string // TRUSTED_ORIGINS, comma-separated: other sites allowed for state-changing API requests
}

func FromEnv() Config
func ConfigFrom(vars map[string]string) Config
func (c Config) Get(key string) string
func (c Config) On(key string) bool
func (c Config) Err() error
```

- `FromEnv` reads `./.env` if present, then the environment (which wins); `ConfigFrom` reads from a map.
- `Get` returns a key's value (`""` when unset); `On` reports whether it is `on`, `true`, `1` or `yes`.
- `Err` reports unreadable `.env` files or lines and bad `PORT`, `MAX_BODY_MB`, `APP_URL` or `TRUSTED_ORIGINS` entries, one sentence each (`New` carries it into `App.Err`).

## Serve

```go
func Serve(dist fs.FS, api http.Handler, opts ...ServeOption) http.Handler
```

Returns the handler for a Weft app's pages and API: `/api` and what is under it go to `api` (a 404 in the error shape, `This app has no API.`, when it is nil), the rest to `dist`, a page build or a single-page app, read into memory once, here. [Serving from Go](../guides/go-serving.md) says what each request gets, its compression, caching and Early Hints. `App.Serve` and `App.Run` build it over the app's `Handler`.

It panics at start, not on a request, in one sentence that starts `warp.Serve:` and names the file, when the build is incomplete, `dist` has no `index.html`, or `dist` is nil. With `WARP_DESCRIBE=1` it prints the description of an app with no routes and exits 0, so an app that serves without a `warp.App` describes itself to `weft gen`; once an App in the process has a route, which it cannot see, it says `warp: Serve was called from the package and the app's routes are on an App; call the app's own Serve so they can be described.` and exits 1.

## ServeOption and WithFiles

```go
type ServeOption func(*options)
func WithFiles(prefix string, dir fs.FS) ServeOption
```

`WithFiles` serves the files of `dir`, a folder that does not change while the server runs, under `prefix` (starting and ending with `/`, as `WithFiles("/releases/", d)`). Each file is read once at start for its ETag (first 16 hex digits of its SHA-256) and type; its bytes are read on each request. One changed since start gets 500, one added since is not served ([Files from disk](../guides/go-serving.md#files-from-disk)).

## Version

```go
var Version = "0.0.0-dev"
```

In the root package `github.com/flakerimi/weft`: the Weft release this build belongs to, set with `-ldflags "-X github.com/flakerimi/weft.Version=0.0.3"`.
