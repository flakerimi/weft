---
title: Data
description: Records in SQLite, PostgreSQL and MySQL through warp/data - a model, its table made at start, soft delete, relations, the routes of a resource, lists with paging, sorting, search and filters, db.Migrate, weft db, transactions and SQL of your own.
order: 25
---

On this page you learn how an app keeps its records: the `data` module opens the database and makes the tables, a store keeps one model in one table, and `data.Resource` gives it its routes. The package is `github.com/flakerimi/weft/warp/data`, on `database/sql` with no ORM, over SQLite, PostgreSQL 18 and MySQL 8.4. The product examples are from `examples/shop`.

## Setting it up

An app `weft create` makes is set up with SQLite at `data/<name>.db`. The driver is the app's dependency, not Warp's: `main.go` imports the driver matching `DB_DRIVER`, and `go mod tidy` adds it to `go.mod` (after `weft unpack` on a development build).

```go
	_ "modernc.org/sqlite"            // DB_DRIVER=sqlite
	// _ "github.com/jackc/pgx/v5/stdlib" // DB_DRIVER=postgres
	// _ "github.com/go-sql-driver/mysql" // DB_DRIVER=mysql
```

`app/modules.go` lists `data.Module()` before every module that keeps records, and `.env` names the engine and the database:

```sh
DB_DRIVER=sqlite
DB_URL=file:data/shop.db
# DB_DRIVER=postgres
# DB_URL=postgres://user:pass@127.0.0.1:5432/shop?sslmode=disable
# DB_DRIVER=mysql
# DB_URL=mysql://user:pass@127.0.0.1:3306/shop
```

The database is opened and migrated in `Migrate`, before any module starts, so `weft gen` never makes a database. On SQLite, a folder or file it makes is the app's user's alone (`0700` and `0600`), and `DB_URL=file:` with no path is refused. Any password in `DB_URL` is masked as `xxxxx` in errors and logs. A missing setting, an unimported driver, or a read-only or locked database stops startup with one sentence saying what to fix.

## A model and its store

A model is a struct that embeds `data.Record` (or `data.SoftRecord`) by value:

```go
type Product struct {
	data.Record
	Name   string  `json:"name" warp:"required,max=120,unique" data:"sort,search"`
	Price  float64 `json:"price" warp:"min=0" data:"sort"`
	Status string  `json:"status" warp:"required,enum=draft|live" data:"filter"`
}

func (module) Register(app *warp.App) error {
	store := data.NewStore[Product](data.For(app), "products")
	data.Resource(app, "/products", store, data.PerAction(auth.Per("products")))
	return nil
}
```

`data.Record` provides `id`, `created_at` and `updated_at`, all `readonly`. The table's columns are the fields' `json` names:

| Go type | SQLite | PostgreSQL | MySQL |
| --- | --- | --- | --- |
| `string` | `TEXT` | `TEXT COLLATE "pg_c_utf8"` | `VARCHAR(255)` with `unique` or `max<=255`, else `LONGTEXT` (`utf8mb4_0900_bin`) |
| `int`..`uint64` | `INTEGER` | `BIGINT` | `BIGINT` |
| `bool` | `INTEGER` | `BOOLEAN` | `TINYINT(1)` |
| `float32`, `float64` | `REAL` | `DOUBLE PRECISION` | `DOUBLE` |
| `time.Time` | `TEXT` (RFC 3339 UTC) | `TIMESTAMPTZ` | `DATETIME(6)` |
| `[]byte` | `BLOB` | `BYTEA` | `LONGBLOB` |

A pointer may be `NULL`; every other column is `NOT NULL` with the zero value as its default (except `belongs_to` foreign keys). A field tagged `json:"-"` is ignored. A field with `unique` gets a unique index, answering 422 `This is already taken.` on conflict (on MySQL, `unique` with `max` over 255 is refused at registration); removing `unique` drops the index at the next start and logs a note, while adding a non-pointer `unique` field to a table with two or more rows stops startup until you fill the column or make it a pointer.

When a model embeds `data.SoftRecord`, `Delete` sets `deleted_at` in UTC rather than deleting the row, hiding the record from reads and freeing its unique values for new records (partial unique index `WHERE "deleted_at" IS NULL` on SQLite and PostgreSQL; virtual `deleted_flag` column on MySQL). Weft 0.3.0 has no restore method.

## Relations

Stores connect across tables with three `data` tags:

```go
type Category struct {
	data.Record
	Name       string  `json:"name" warp:"required,unique" data:"title,sort,search"`
	ProductIDs []int64 `json:"product_ids" warp:"readonly" data:"has_many=products"`
}

type Product struct {
	data.Record
	Name       string     `json:"name" warp:"required,unique" data:"sort,search"`
	CategoryID int64      `json:"category_id" warp:"required" data:"sort,filter,belongs_to=categories"`
	Category   *data.Ref  `json:"category,omitempty" warp:"readonly"`
	TagIDs     []int64    `json:"tag_ids" data:"many_to_many=tags"`
	Tags       []data.Ref `json:"tags" warp:"readonly"`
}
```

- **`belongs_to=<table>`** on `<name>_id int64` (or `*int64`) adds a `REFERENCES <table> ("id") ON DELETE RESTRICT` foreign key. An optional `*data.Ref` field `<name>` (`warp:"readonly"`) is batch-populated with `Ref{ID, Name}` from the target's `data:"title"` column (else its `Name` field, else its first text column). Deleting a referenced parent returns 409 (`This category still has 1 product; delete or move it first.`). A `SoftRecord` child cannot `belongs_to` a plain `Record` parent (the parent must embed `data.SoftRecord` too); a plain `Record` child may `belongs_to` either.
- **`many_to_many=<table>`** on `<singular>_ids []int64` (with an optional `<plural> []data.Ref` tagged `warp:"readonly"`) keeps links in the join table `<tableA>_<tableB>`. On `Create` and `Update`, when sent, the store deduplicates the IDs, verifies they exist, and replaces the links in one transaction; an unknown ID returns 422 (`No tag has id 99.`).
- **`has_many=<child_table>`** (or `has_many=<child_table>:<fk_col>`) on a `warp:"readonly"` `[]int64` or `[]data.Ref` field batch-loads active child records ordered by `id ASC`.

## Migrations and weft db

At start a missing table is created and a missing column added. No column or row is ever dropped or retyped automatically: a type mismatch or an unread `NOT NULL` column with no default stops startup with a sentence naming the table and column.

For explicit renames and drops before additive sync runs, call `db.Migrate` in `Register`:

```go
db.Migrate(data.Migration{
	Name: "2026_01_rename_sku_and_drop_legacy",
	Steps: []data.Step{
		data.RenameColumn("products", "old_sku", "sku"),
		data.DropColumn("products", "legacy_code"),
	},
})
```

Steps are `data.RenameTable(from, to)`, `data.DropTable(table)`, `data.RenameColumn(table, from, to)` and `data.DropColumn(table, column)`, recorded in `_warp_migrations`:

- **Fresh databases:** when `_warp_migrations` is absent and no table a store keeps or a step names exists, Warp baselines `_warp_migrations` (`baseline = true`) without running the steps and lets additive sync create the current schema.
- **Immutable history:** keep applied migrations in `db.Migrate` in order and never edit their steps; add a new `Migration` at the end instead. Removing, reordering, or editing an applied migration stops startup. Never drop `_warp_migrations` by hand.
- **Transactions and MySQL recovery:** SQLite and PostgreSQL run each migration in one transaction. On MySQL, where DDL commits each step implicitly, Warp records `steps_done`, `steps_total`, `in_flight` and per-step digests; if step `k+1` fails, fix step `k+1` in `db.Migrate` and restart to resume at `k+1` without replaying earlier steps.

Run `weft db` (or start with `WARP_DB_DIFF=1`) to compare the live database against the app's models and `db.Migrate` list without modifying the database. It prints `The database matches the app's records.` (exit 0) or a table of differences (`TABLE`, `ITEM`, `DATABASE`, `MODEL`, exit 1).

## The five routes

`data.Resource(app, "/products", store, opts...)` registers five CRUD routes:

| Name | Route | Takes | Answers |
| --- | --- | --- | --- |
| `list` | `GET /api/products` | `data.Query` | 200, `data.List[Product]` |
| `show` | `GET /api/products/{id}` | `data.ID` | 200, the record, or 404 |
| `create` | `POST /api/products` | the model body | 201, the record made |
| `update` | `PATCH /api/products/{id}` | the id and model body | 200, the updated record |
| `remove` | `DELETE /api/products/{id}` | `data.ID` | 204, 404, or 409 when referenced |

Beside those five, `data.Resource` registers `all` (`GET /api/products/all`), which takes `data.AllQuery` (`?q=`) and answers 200 with `[]data.Ref` (up to 500 records ordered by title, or 422 when more match) for relation pickers, sharing `list`'s permission (`products:read` under `auth.Per("products")`).

`create` checks all rules and `Validate`. `update` checks only sent fields' rules, then lays them over the stored record in a transaction, runs `Validate`, and writes them. A missing id answers 404 (`No product has id 7.`). When the path's last segment differs from the module's name, route names are prefixed (`variants_list`, `api.products.variantsList`). `data.Each(opts...)` applies options to every route; `data.PerAction(auth.Per("products"))` grants `products:read` (`list`, `all`, `show`), `products:create`, `products:edit` and `products:delete`.

## Lists

`list` takes `page` (default 1), `per_page` (default 20, max 100), `sort`, `q` and `filter[...]`, returning `{"items":[...],"total":2,"page":1,"per_page":1}`:

- Fields opt in via `data:"sort,filter,search"`. `id`, `created_at` and `updated_at` are always sortable.
- `sort` is a field's `json` name (`-` prefix for descending; default `-id`, ties broken by `id`).
- `q` matches records where any `search` field contains the text (case-insensitive for ASCII letters; `%` and `_` are literal).
- `filter[status]=live` matches records whose `filter` field equals the value (`filter[status]=` is no filter).

Unknown or oversized query keys/values (`sort` > 64 B, `filter` > 200 B, `q` > 200 chars, or NUL bytes) return 400 with per-field messages. `page` and `per_page` are validated as [query fields](routes.md#where-each-field-comes-from) (`min=1`, `max=100` on `per_page`, passing 0 as default).

## Your own routes

A store's methods are called with the handler's context:

| Method | Does |
| --- | --- |
| `List(ctx, q)` | A page, clamping `page` to >= 1 and `per_page` to <= 100 |
| `All(ctx, q)` | Up to 500 `data.Ref` items ordered by title |
| `Get(ctx, id)` | The record, or `warp.NotFound` |
| `GetForUpdate(ctx, id)` | As `Get`, and inside `Tx` holds the record until the transaction ends: PostgreSQL and MySQL lock the row, and SQLite's transaction holds the database already |
| `First(ctx, field, value)` | Lowest-id record where `field` equals `value`, and `ok` |
| `Count(ctx)` | Total active records |
| `Create(ctx, &v)` | Inserts `v` and sets its id and times |
| `Update(ctx, id, &v, fields)` | Updates the named fields and `updated_at`, returning the record |
| `Delete(ctx, id)` | Deletes (or soft-deletes) it, or `warp.NotFound` |
| `DeleteBy(ctx, field, value)` | Deletes (or soft-deletes) every record whose field equals `value`, returning how many; 409 when another store's records belong to one, and then none |
| `DeleteBefore(ctx, field, t)` | The same for every record whose time field is before `t` |

`db.Tx(ctx, fn)` runs `fn` in a transaction, committing on `nil` and rolling back otherwise. Store calls and nested `Tx` calls on `fn`'s context join it. A request cancelled while waiting for the write lock stops waiting and returns the context error; once begun, cancellation interrupts the active statement and rolls back when `fn` returns. When a transaction meets a busy lock or deadlock, `Tx` rolls back and returns 503 (`warp.Unavailable`), which the caller may retry. While stopping, new `Tx` calls return 503 (`warp/data: the app is stopping.`), and `Stop` waits for in-flight transactions up to its deadline. For a model `Good` whose `Validate` method compares `Price` and `Sale`, a custom `PATCH` route lays sent fields over the stored record inside `Tx` ([Typed routes](routes.md#one-struct-for-create-and-update)):

```go
type PriceIn struct {
	ID   int64 `path:"id"`
	Body Good  `body:"json"`
}

func (m *goods) price(ctx context.Context, in PriceIn) (Good, error) {
	var out Good
	err := m.db.Tx(ctx, func(ctx context.Context) error {
		g, err := m.store.Get(ctx, in.ID)
		if err != nil {
			return err
		}
		if warp.Sent(ctx, "price") {
			g.Price = in.Body.Price
		}
		if warp.Sent(ctx, "sale") {
			g.Sale = in.Body.Sale
		}
		if err := g.Validate(ctx); err != nil {
			return err
		}
		out, err = m.store.Update(ctx, in.ID, &g, warp.SentKeys(ctx))
		return err
	})
	return out, err
}
```

Custom SQL goes through `db.Exec`, `db.Query` and `db.QueryRow`, which join any transaction on `ctx`. `db.SQL()` returns the underlying `*sql.DB` pool. `db.Now()` is the time the stores write, in UTC to the microsecond, by the clock `db.SetClock` sets. `data.Busy(err)` reports the 503 a busy database answers, for work no request waits on, which may run again.

## SQLite's settings

On SQLite, Warp enables foreign keys, the WAL journal, `BEGIN IMMEDIATE` write transactions, and a 5-second busy timeout (which `DB_URL` may raise up to 60000 ms via `_busy_timeout`, `_timeout`, or `_pragma=busy_timeout(N)`, logging any clamped or invalid value). A `DB_URL` that sets `journal_mode` to anything other than WAL (`DB_URL sets journal_mode to delete in _pragma=journal_mode(DELETE), and the store needs wal; remove it from DB_URL.`) or `locking_mode` to `exclusive` (`DB_URL sets locking_mode to exclusive, and the store needs normal; remove it from DB_URL.`) stops startup. If a lock is still busy after the timeout, the request is answered 503 `The database is busy; try again in a moment.` and logged at warn level.

## Testing

Tests import the driver too, using a fresh database in `t.TempDir()`, as in [Warp, the Go side](warp.md#testing-a-module). `db.SetClock(now)` replaces the store's clock.

## Everything it exports

```go
package data // github.com/flakerimi/weft/warp/data

func Module() warp.Module
func For(app *warp.App) *DB
func (db *DB) Tx(ctx context.Context, fn func(ctx context.Context) error) error
func (db *DB) Exec(ctx context.Context, query string, args ...any) (sql.Result, error)
func (db *DB) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error)
func (db *DB) QueryRow(ctx context.Context, query string, args ...any) *Row
func (r *Row) Scan(dest ...any) error
func (r *Row) Err() error
func (db *DB) SQL() *sql.DB
func (db *DB) SetClock(now func() time.Time)
func (db *DB) Now() time.Time
func Busy(err error) bool
func (db *DB) Migrate(migrations ...Migration)
func (db *DB) Diff(ctx context.Context) ([]Difference, error)
func FormatDiff(diffs []Difference) string

type Migration struct {
	Name  string
	Steps []Step
}
type Step struct{ /* unexported */ }
func RenameTable(from, to string) Step
func DropTable(table string) Step
func RenameColumn(table, from, to string) Step
func DropColumn(table, column string) Step

type Difference struct {
	Table    string `json:"table"`
	Item     string `json:"item"`
	Database string `json:"database"`
	Model    string `json:"model"`
}

type Record struct {
	ID        int64     `json:"id" warp:"readonly"`
	CreatedAt time.Time `json:"created_at" warp:"readonly"`
	UpdatedAt time.Time `json:"updated_at" warp:"readonly"`
}
type SoftRecord struct {
	Record
	DeletedAt *time.Time `json:"deleted_at,omitempty" warp:"readonly"`
}
type Ref struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type AllQuery struct {
	Q string `query:"q"`
}
type ID struct{ ID int64 `path:"id"` }
type Query struct {
	Page    int               `query:"page" warp:"min=1"`
	PerPage int               `query:"per_page" warp:"min=1,max=100"`
	Sort    string            `query:"sort"`
	Q       string            `query:"q" warp:"max=200"`
	Filter  map[string]string `query:"filter"`
}
type List[T any] struct {
	Items   []T `json:"items"`
	Total   int `json:"total"`
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
}

func NewStore[T any](db *DB, table string) *Store[T]
func (s *Store[T]) List(ctx context.Context, q Query) (List[T], error)
func (s *Store[T]) All(ctx context.Context, q AllQuery) ([]Ref, error)
func (s *Store[T]) Get(ctx context.Context, id int64) (T, error)
func (s *Store[T]) GetForUpdate(ctx context.Context, id int64) (T, error)
func (s *Store[T]) First(ctx context.Context, field string, value any) (v T, ok bool, err error)
func (s *Store[T]) Count(ctx context.Context) (int, error)
func (s *Store[T]) Create(ctx context.Context, v *T) error
func (s *Store[T]) Update(ctx context.Context, id int64, v *T, fields []string) (T, error)
func (s *Store[T]) Delete(ctx context.Context, id int64) error
func (s *Store[T]) DeleteBy(ctx context.Context, field string, value any) (int, error)
func (s *Store[T]) DeleteBefore(ctx context.Context, field string, t time.Time) (int, error)

func Resource[T any](app *warp.App, path string, store *Store[T], opts ...ResourceOption)
func Each(opts ...warp.RouteOption) ResourceOption
func PerAction(fn func(action string) []warp.RouteOption) ResourceOption
```

The sections above say what each does; the [Go package reference](../reference/go.md) has `warp`'s.
