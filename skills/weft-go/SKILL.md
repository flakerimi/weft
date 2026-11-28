---
name: weft-go
description: Use when writing or shipping the Go side of a Weft app - warp.App in main.go and its modules in app/modules.go, typed routes with warp.Get and warp.Post, tags and validation, the error shape, .env configuration, records with warp/data, login and mail with warp/auth and warp/mail, the client weft gen writes, testing with warptest, serving the page build with warp.Serve and a folder with warp.WithFiles, and building the binary with weft build for another system or a scratch image.
---

# The Go side of a Weft app, and shipping it

Warp (`github.com/flakerimi/weft/warp`, standard library only) is an app's Go half: a `warp.App` of modules with typed Go functions as routes, and `warp.Serve`, serving the page build from memory beside the API in one binary. Pages are the `weft-site` skill. Install `weft` per https://weft.base.al/docs/getting-started/install.

## The app

`weft create` writes `main.go`:

```go
func main() {
	server := warp.New(warp.FromEnv())
	server.Use(app.Modules()...)
	// nil once asked to stop: clean exit.
	if err := server.Serve(dist); err != nil {
		log.Fatal(err)
	}
}
```

- `dist` embeds `web/dist`, nil under `-tags dev` (`weft dev`); until the first `weft build` it is an empty marker a binary refuses to start on.
- `app/modules.go` lists modules in start order; a new one is `app/<name>/` with `Module()`, added there.
- A module is `Name() string` and `Register(app *warp.App) error`, plus optional `Migrate`, `Start` and `Stop(ctx) error`.
- `go.mod` requires `github.com/flakerimi/weft` at the release's tag; `weft upgrade` moves it. Never edit `.weft/`.

## Typed routes

```go
type CreateIn struct {
	Name  string  `json:"name" warp:"required,max=120"`
	Price float64 `json:"price" warp:"min=0"`
	Plan  string  `json:"plan" warp:"enum=basic|pro"`
}

func (module) Register(app *warp.App) error {
	warp.Get(app, "/products/{id}", show) // func(ctx context.Context, in ShowIn) (Product, error)
	warp.Post(app, "/products", create)   // 201
	return nil
}
```

- 200, `Post` 201, `warp.Status(200)` to change it; `warp.None` reads nothing, or answers 204.
- Each exported input field takes one tag: `json` (body: POST, PUT, PATCH), `body:"json"` (whole body on one struct field), `query` (text, bool, numbers, pointer, `[]string`, `map[string]string` for `filter[k]`) or `path` (`{name}`).
- Body is `application/json` (else 415), with no unknown field (400).
- Rules: `required`, `email`, `url`, `min=N`, `max=N`, `enum=a|b`, `unique` (`data` store checks it), `readonly` (never read). All rules but `required` pass an empty value; a non-nil pointer was sent. On `Patch` rules run only on sent fields (`warp.Sent`). Failure is 422. `Validate(ctx) error` checks across fields.
- Give colliding routes (`GET /products` and `GET /products/{id}`) a `warp.Name`. Mistakes surface from `app.Err()`; `Serve` refuses to start.
- `warp.Request(ctx)` is the request, `warp.ResponseHeader(ctx)` the answer headers. `app.Handle("GET /export.csv", h)` mounts a plain handler; `app.WrapAll(mw)` wraps every request, `app.Wrap(mw)` `/api`, `warp.With(mw)` one route.

## Errors and configuration

Errors are `{"error":{"code":"…","message":"…","fields":{…}}}`. Return `warp.BadRequest`, `Unauthorized`, `Forbidden`, `NotFound`, `Conflict`, `TooLarge`, `UnsupportedMedia`, `Invalid(fields)` (422), `TooMany` (429) or `Unavailable` (503); any other error logs and answers 500 `internal`. `warp.WriteError` writes one from a plain handler.

`warp.FromEnv()` reads `.env`, then the environment, which wins: `PORT` (8080), `HOST`, `MAX_BODY_MB` (1), `APP_URL`, `TRUST_PROXY` (`on` behind a TLS proxy), `TRUSTED_ORIGINS`. Cross-site non-GET `/api` is 403. Read keys with `app.Config().Get` and `On`.

## Data, login and types

- `weft create` lists `middleware`, `data`, `mail`, `auth` and `hello` modules, with SQLite by default (`DB_DRIVER=sqlite|postgres|mysql`, `DB_URL` in `.env`; import the driver in `main.go`). A model embeds `data.Record` (or `data.SoftRecord` for soft delete); `data.Resource(app, "/products", data.NewStore[Product](data.For(app), "products"), data.PerAction(auth.Per("products")))` gives `list`, `all`, `show`, `create`, `update`, `remove`. `data:"sort,filter,search"` opens `?sort=-price&q=lamp&filter[status]=live`; `belongs_to=<table>`, `many_to_many=<table>` and `has_many=<table>` wire relations. `db.Migrate(...)` runs explicit rename/drop steps, and `weft db` diffs the live database against the models.
- `auth.Module()` after data and mail: `AUTH_SECRET`, `AUTH_OWNER_EMAIL`; first start logs `<APP_URL>/setup#token=…`. Four roles; others join by an invitation `mail` prints to standard error until `MAIL=smtp`. `auth.Can("x:edit")` guards a route; `auth.UserOf(ctx)`.
- `weft scaffold item title done:bool` writes `app/items/`, its line in `app/modules.go` and the pages; `--api` for Go only. [Types](https://weft.base.al/docs/reference/scaffold).
- `weft dev` and `weft build` run `weft gen`, writing `web/.weft-types/api.ts`: `api.<module>.<name>()`, `ApiError`, and `schema` for `Form`.

## Testing a module

Test `app.Handler()` with `httptest` after checking `app.Err()`; `app.Start(ctx)` a module that migrates or starts. `warptest.New(t, vars, modules...)` starts the app with a client that keeps cookies; `authtest.Owner(t, c)` signs it in, `authtest.As(t, c, role)` a fork.

## What Serve answers

`/api` goes to the API. Any other path gets its page, else a listed file, else the app's `index.html` under `--app-prefix`, else a run-time page whose pattern matches, else `pages/404.vue` with 404. Serve sends the stored brotli or gzip and the build's `ETag`, caches hashed files for a year, and answers `GET` and `HEAD` only.

## Files from disk

For downloads and media:

```go
files, err := os.OpenRoot("/data/files")
if err != nil {
	log.Fatal(err)
}
if err := server.Serve(dist, warp.WithFiles("/files/", files.FS())); err != nil {
	log.Fatal(err)
}
```

Each file is read once at start for its ETag: one changed since gets 500, a new one is not served, a symlink or dotfile panics. Not under `weft dev`.

## One binary

```sh
weft build  # web/dist, then ./<name>
GOOS=linux GOARCH=arm64 weft build -o myapp-linux-arm64
```

Built with `-trimpath -ldflags "-s -w"` and `CGO_ENABLED=0` unless set. It needs nothing beside it and runs on `FROM scratch`:

```dockerfile
FROM scratch
COPY myapp /myapp
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["/myapp"]
```

Build for the image's system; `.dockerignore`: `*`, `!myapp`.

## Do not

- Add a Go dependency you do not need. Go: use the standard library and `github.com/flakerimi/weft/warp`; add a dependency only for what the standard library cannot do, such as a database driver.
- Register a module from `init`, write `/api` in a route's path, or answer an error with JSON of your own.
- Compress, render or hash anything per request, or embed large media.
- Run `scripts/publish-site.sh`, `scripts/rollback-site.sh` or `lisa` for weft.base.al without `--dry-run`: that is the owner's step.

## Not yet

Planned, not built (https://weft.base.al/docs/coming-next): `storage`, `events` and `live`; `jobs`, `i18n`, CORS, `docs`; `weft deploy`.
