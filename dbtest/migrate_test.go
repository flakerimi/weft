package dbtest

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/warptest"
)

// columns returns the table's columns as name and declared type.
func columns(t *testing.T, db *data.DB, table string) map[string]string {
	t.Helper()
	rows, err := db.SQL().Query(`SELECT "name", "type" FROM pragma_table_info(?)`, table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			t.Fatal(err)
		}
		out[name] = typ
	}
	return out
}

func TestMigrateCreatesAndAddsColumns(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type V1 struct {
			data.Record
			Name string `json:"name"`
		}
		app := warp.New(warp.ConfigFrom(vars))
		var s1 *data.Store[V1]
		app.Use(data.Module(), stores{"products", func(db *data.DB) { s1 = data.NewStore[V1](db, "products") }})
		if err := app.Start(ctx); err != nil {
			t.Fatal(err)
		}
		if vars["DB_DRIVER"] == "sqlite" {
			if got := columns(t, data.For(app), "products"); !reflect.DeepEqual(got, map[string]string{
				"id": "INTEGER", "created_at": "TEXT", "updated_at": "TEXT", "name": "TEXT",
			}) {
				t.Fatalf("columns %v", got)
			}
		}
		for _, name := range []string{"Lamp", "Desk"} {
			if err := s1.Create(ctx, &V1{Name: name}); err != nil {
				t.Fatal(err)
			}
		}
		// A column the code does not know is left alone.
		if _, err := data.For(app).SQL().Exec("ALTER TABLE products ADD COLUMN legacy TEXT"); err != nil {
			t.Fatal(err)
		}
		if err := app.Stop(ctx); err != nil {
			t.Fatal(err)
		}

		// The same database, with three more fields: the rows stay and take the zero values.
		type V2 struct {
			data.Record
			Name  string  `json:"name"`
			Price float64 `json:"price"`
			Code  *string `json:"code"`
			SKU   *string `json:"sku" warp:"unique"` // a pointer, so the rows there hold NULL
		}
		c, s2 := shopAt[V2](t, vars)
		if vars["DB_DRIVER"] == "sqlite" {
			got := columns(t, data.For(c.App), "products")
			if want := map[string]string{
				"id": "INTEGER", "created_at": "TEXT", "updated_at": "TEXT", "name": "TEXT",
				"legacy": "TEXT", "price": "REAL", "code": "TEXT", "sku": "TEXT",
			}; !reflect.DeepEqual(got, want) {
				t.Fatalf("columns %v, want %v", got, want)
			}
		}
		lamp, err := s2.Get(ctx, 1)
		if err != nil || lamp.Name != "Lamp" || lamp.Price != 0 || lamp.Code != nil || lamp.SKU != nil {
			t.Fatalf("Get = %+v, %v", lamp, err)
		}
		if desk, err := s2.Get(ctx, 2); err != nil || desk.Name != "Desk" {
			t.Fatalf("Get = %+v, %v", desk, err)
		}
		sku := "C-1"
		if err := s2.Create(ctx, &V2{Name: "Chair", Price: 30, SKU: &sku}); err != nil {
			t.Fatal(err)
		}
		if err := s2.Create(ctx, &V2{Name: "Stool", SKU: &sku}); err == nil {
			t.Fatal("a second C-1 was taken")
		}
	})
}

func TestMigrateRefusesChangedType(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type V1 struct {
			data.Record
			Name  string `json:"name"`
			Price string `json:"price"`
		}
		app := warp.New(warp.ConfigFrom(vars))
		var s1 *data.Store[V1]
		app.Use(data.Module(), stores{"products", func(db *data.DB) { s1 = data.NewStore[V1](db, "products") }})
		if err := app.Start(ctx); err != nil {
			t.Fatal(err)
		}
		if err := s1.Create(ctx, &V1{Name: "Lamp", Price: "cheap"}); err != nil {
			t.Fatal(err)
		}
		var before map[string]string
		if vars["DB_DRIVER"] == "sqlite" {
			before = columns(t, data.For(app), "products")
		}
		app.Stop(ctx)

		// Price becomes a number, and a new column comes with it: neither is made.
		type Product struct {
			data.Record
			Name  string  `json:"name"`
			Price float64 `json:"price"`
			Stock int     `json:"stock"`
		}
		app = warp.New(warp.ConfigFrom(vars))
		app.Use(data.Module(), stores{"products", func(db *data.DB) { data.NewStore[Product](db, "products") }})
		err := app.Start(ctx)
		haveType, needType := "TEXT", "REAL"
		switch vars["DB_DRIVER"] {
		case "postgres":
			haveType, needType = "TEXT", "DOUBLE PRECISION"
		case "mysql":
			haveType, needType = "LONGTEXT", "DOUBLE"
		}
		want := fmt.Sprintf(`warp: module "data" could not migrate: table products has column price as %s, and Product.Price needs %s; change the field back, or alter the column yourself, since Warp never changes or drops a column.`, haveType, needType)
		if err == nil || err.Error() != want {
			t.Fatalf("Start = %v\nwant %s", err, want)
		}

		// The table is as it was, rows and all.
		c, s := shopAt[V1](t, vars)
		if vars["DB_DRIVER"] == "sqlite" {
			if got := columns(t, data.For(c.App), "products"); !reflect.DeepEqual(got, before) {
				t.Fatalf("columns %v, want %v", got, before)
			}
		}
		if lamp, err := s.Get(ctx, 1); err != nil || lamp.Price != "cheap" {
			t.Fatalf("Get = %+v, %v", lamp, err)
		}
	})
}

// Migrating is one transaction: a failure in a later table leaves an
// earlier one unmade.
func TestMigrateIsOneTransaction(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type Old struct {
			data.Record
			Price string `json:"price"`
		}
		c, _ := shopAt[Old](t, vars)
		c.App.Stop(ctx)

		type Brand struct {
			data.Record
			Name string `json:"name"`
		}
		type New struct {
			data.Record
			Price float64 `json:"price"`
		}
		app := warp.New(warp.ConfigFrom(vars))
		app.Use(data.Module(), stores{"shop", func(db *data.DB) {
			data.NewStore[Brand](db, "brands")
			data.NewStore[New](db, "products")
		}})
		if err := app.Start(ctx); err == nil || !strings.Contains(err.Error(), "has column price as ") {
			t.Fatalf("Start = %v", err)
		}
		c, _ = shopAt[Old](t, vars)
		if _, err := data.For(c.App).SQL().Query("SELECT 1 FROM brands"); err == nil {
			t.Fatalf("brands was made on %s", vars["DB_DRIVER"])
		}
	})
}

// A unique index on a column whose values repeat cannot be made, and says so.
func TestMigrateUniqueOnRepeatedValues(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type V1 struct {
			data.Record
			Name string `json:"name" warp:"max=120"`
		}
		c, s := shopAt[V1](t, vars)
		for range 2 {
			if err := s.Create(ctx, &V1{Name: "Lamp"}); err != nil {
				t.Fatal(err)
			}
		}
		c.App.Stop(ctx)
		type V2 struct {
			data.Record
			Name  string `json:"name" warp:"max=120,unique"`
			Extra string `json:"extra"`
		}
		app := warp.New(warp.ConfigFrom(vars))
		app.Use(data.Module(), stores{"products", func(db *data.DB) { data.NewStore[V2](db, "products") }})
		err := app.Start(ctx)
		want := `warp: module "data" could not migrate: table products has the same name twice or more, so V2.Name cannot be unique; make the values differ, make the field a pointer so that rows without a value hold NULL, or remove the rule.`
		if err == nil || err.Error() != want {
			t.Fatalf("Start = %v\nwant %s", err, want)
		}
		// Even on MySQL, pre-checking duplicates before running DDL keeps
		// the extra column from being left behind on a failed start.
		c2, _ := shopAt[V1](t, vars)
		if _, err := data.For(c2.App).SQL().Query("SELECT extra FROM products"); err == nil {
			t.Fatalf("extra column was left behind on %s after a failed migration", vars["DB_DRIVER"])
		}
	})
}

// A pointer field may be empty, which a NOT NULL column cannot hold; the
// reverse, a plain field over a column that may be NULL, is fine.
func TestMigrateRefusesPointerOverNotNull(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type V1 struct {
			data.Record
			Code  string  `json:"code"`
			Label *string `json:"label"`
		}
		c, _ := shopAt[V1](t, vars)
		c.App.Stop(ctx)

		type Product struct {
			data.Record
			Code  *string `json:"code"`
			Label string  `json:"label"`
		}
		app := warp.New(warp.ConfigFrom(vars))
		app.Use(data.Module(), stores{"products", func(db *data.DB) { data.NewStore[Product](db, "products") }})
		err := app.Start(ctx)
		want := `warp: module "data" could not migrate: table products has column code as NOT NULL, and Product.Code may be empty (it is a pointer); make the field a plain value, or alter the column yourself.`
		if err == nil || err.Error() != want {
			t.Fatalf("Start = %v\nwant %s", err, want)
		}

		type V3 struct {
			data.Record
			Code  string `json:"code"`
			Label string `json:"label"`
		}
		shopAt[V3](t, vars) // a plain field over a nullable column starts
	})
}

// An index with the name Warp would give is used only when it is a unique
// index on exactly that column of that table; anything else stops the start,
// and Warp neither changes nor drops it.
// SQLite-only because it creates partial indexes (unsupported on MySQL) and inspects sqlite_master to prove the raw CREATE INDEX SQL is untouched.
func TestMigrateChecksIndexOfThatName(t *testing.T) {
	type V1 struct {
		data.Record
		Name  string  `json:"name"`
		Price float64 `json:"price"`
	}
	type V2 struct {
		data.Record
		Name  string  `json:"name" warp:"unique"`
		Price float64 `json:"price"`
	}
	for _, c := range []struct{ what, index string }{
		{"another column", `CREATE UNIQUE INDEX "products_name_unique" ON "products" ("price")`},
		{"not unique", `CREATE INDEX "products_name_unique" ON "products" ("name")`},
		{"two columns", `CREATE UNIQUE INDEX "products_name_unique" ON "products" ("name", "price")`},
		{"partial", `CREATE UNIQUE INDEX "products_name_unique" ON "products" ("name") WHERE "price" > 0`},
		{"another table", `CREATE UNIQUE INDEX "products_name_unique" ON "brands" ("name")`},
	} {
		t.Run(c.what, func(t *testing.T) {
			file := dbFile(t)
			cl, _ := shop[V1](t, file)
			db := data.For(cl.App).SQL()
			if _, err := db.Exec(`CREATE TABLE "brands" ("name" TEXT)`); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(c.index); err != nil {
				t.Fatal(err)
			}
			cl.App.Stop(ctx)

			app := warp.New(warp.ConfigFrom(env(file)))
			app.Use(data.Module(), stores{"products", func(db *data.DB) { data.NewStore[V2](db, "products") }})
			err := app.Start(ctx)
			want := `warp: module "data" could not migrate: table products has an index products_name_unique that does not cover column name; rename or drop that index yourself, since Warp never changes one.`
			if err == nil || err.Error() != want {
				t.Fatalf("Start = %v\nwant %s", err, want)
			}
			// The index is as it was.
			cl, _ = shop[V1](t, file)
			var sqlText string
			if err := data.For(cl.App).SQL().QueryRow(`SELECT "sql" FROM "sqlite_master" WHERE "name" = 'products_name_unique'`).Scan(&sqlText); err != nil || sqlText != c.index {
				t.Fatalf("index %q, %v", sqlText, err)
			}
		})
	}

	// Its own index, from an earlier start, is taken as it is.
	file := dbFile(t)
	cl, s := shop[V2](t, file)
	if err := s.Create(ctx, &V2{Name: "Lamp"}); err != nil {
		t.Fatal(err)
	}
	cl.App.Stop(ctx)
	_, s = shop[V2](t, file)
	if err := s.Create(ctx, &V2{Name: "Lamp"}); err == nil {
		t.Fatal("a second Lamp was taken after a restart")
	}
}

// lock holds an exclusive lock on the database file until the returned
// function is called, or the test ends.
func lock(t *testing.T, file string) (release func()) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	holder, err := sql.Open("sqlite", "file:"+file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { holder.Close() })
	conn, err := holder.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"BEGIN EXCLUSIVE", `CREATE TABLE "held" ("x" INTEGER)`} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	var once sync.Once
	release = func() {
		once.Do(func() {
			conn.ExecContext(ctx, "COMMIT")
			conn.Close()
		})
	}
	t.Cleanup(release)
	return release
}

// startLocked starts an app over url and returns what Start said and how
// long it took.
func startLocked(t *testing.T, url string) (error, time.Duration) {
	t.Helper()
	app := warp.New(warp.ConfigFrom(map[string]string{"DB_DRIVER": "sqlite", "DB_URL": url}))
	app.Use(data.Module(), stores{"products", func(db *data.DB) { data.NewStore[Product](db, "products") }})
	began := time.Now()
	err := app.Start(ctx)
	took := time.Since(began)
	if err == nil {
		app.Stop(ctx)
	}
	return err, took
}

// Another process holding the file while the journal mode is set is waited
// for and then named; it is not a wrong DB_URL. The opening is retried for
// about a second from the first try, and no new try starts after that.
func TestStartWhileLocked(t *testing.T) {
	locked := func(url string) string {
		return `warp: module "data" could not migrate: the database at ` + url + ` is locked by another process; stop that process, or wait and start again.`
	}

	t.Run("default busy timeout", func(t *testing.T) {
		// The first try waits the busy timeout Warp sets, _busy_timeout=5000 (5 s),
		// inside the driver; that is past the retry deadline, so there is no
		// second try. Ten tries of 5 s each would take 50 s.
		file := dbFile(t)
		lock(t, file)
		url := "file:" + file
		err, took := startLocked(t, url)
		if err == nil || err.Error() != locked(url) {
			t.Fatalf("Start = %v\nwant %s", err, locked(url))
		}
		// Loose above, for a loaded machine; ten tries would still be past it.
		if took < 4*time.Second || took > 25*time.Second {
			t.Fatalf("Start took %v, want one busy timeout of about 5 s", took)
		}
	})

	// An existing database opens and reads while another process holds its
	// write lock, and is named the same way when migrate cannot begin.
	t.Run("existing database", func(t *testing.T) {
		file := dbFile(t)
		c, _ := shop[Product](t, file)
		c.App.Stop(ctx)
		lock(t, file)
		url := "file:" + file
		if err, _ := startLocked(t, url); err == nil || err.Error() != locked(url) {
			t.Fatalf("Start = %v\nwant %s", err, locked(url))
		}
	})

	// A DB_URL cannot lower the busy timeout, so the retries after a try
	// that fails at once (a fresh file another process is switching to WAL)
	// are tested with a fake driver, in warp/data's TestPingRetriesUntilItsDeadline.
	t.Run("released while retrying", func(t *testing.T) {
		file := dbFile(t)
		release := lock(t, file)
		time.AfterFunc(200*time.Millisecond, release)
		if err, _ := startLocked(t, "file:"+file+"?_busy_timeout=0"); err != nil { // raised to Warp's 5 s
			t.Fatalf("Start = %v, want it to wait for the lock", err)
		}
	})
}

// indexes lists the names of the table's non-primary indexes, sorted.
func indexes(t *testing.T, driver string, db *sql.DB, table string) []string {
	t.Helper()
	var rows *sql.Rows
	var err error
	switch driver {
	case "postgres":
		rows, err = db.Query(`SELECT ic.relname FROM pg_catalog.pg_index i JOIN pg_catalog.pg_class tc ON tc.oid = i.indrelid JOIN pg_catalog.pg_class ic ON ic.oid = i.indexrelid JOIN pg_catalog.pg_namespace n ON n.oid = tc.relnamespace WHERE n.nspname = current_schema() AND tc.relname = $1 AND NOT i.indisprimary ORDER BY ic.relname`, table)
	case "mysql":
		rows, err = db.Query(`SELECT DISTINCT INDEX_NAME FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME <> 'PRIMARY' ORDER BY INDEX_NAME`, table)
	default:
		rows, err = db.Query(`SELECT "name" FROM "sqlite_master" WHERE "type" = 'index' AND "tbl_name" = ? AND "sql" IS NOT NULL ORDER BY "name"`, table)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		rows.Scan(&name)
		out = append(out, name)
	}
	return out
}

// A unique field renamed, removed or no longer unique leaves no index of
// Warp's enforcing on its old column: the index is dropped, with one warn
// line naming it and the column, and the column and its values stay. An
// index Warp did not make is never touched.
func TestMigrateDropsItsOwnUniqueIndexes(t *testing.T) {
	type V1 struct {
		data.Record
		Title string  `json:"title" warp:"unique"`
		Price float64 `json:"price"`
	}
	type Renamed struct {
		data.Record
		Heading string  `json:"heading" warp:"unique"`
		Price   float64 `json:"price"`
	}
	type Removed struct {
		data.Record
		Price float64 `json:"price"`
	}
	type NoRule struct {
		data.Record
		Title string  `json:"title"`
		Price float64 `json:"price"`
	}
	const line = `data: table products no longer has a unique field on column title, so its index products_title_unique was dropped; the column and its values stay.`
	engines(t, func(t *testing.T, vars map[string]string) {
		for _, c := range []struct {
			what  string
			start func(t *testing.T, vars map[string]string) (*warptest.Client, func(i int) error)
		}{
			{"renamed", func(t *testing.T, vars map[string]string) (*warptest.Client, func(i int) error) {
				c, s := shopAt[Renamed](t, vars)
				return c, func(i int) error { return s.Create(ctx, &Renamed{Heading: fmt.Sprint("h", i)}) }
			}},
			{"removed", func(t *testing.T, vars map[string]string) (*warptest.Client, func(i int) error) {
				c, s := shopAt[Removed](t, vars)
				return c, func(i int) error { return s.Create(ctx, &Removed{Price: 1}) }
			}},
			{"no longer unique", func(t *testing.T, vars map[string]string) (*warptest.Client, func(i int) error) {
				c, s := shopAt[NoRule](t, vars)
				return c, func(i int) error { return s.Create(ctx, &NoRule{Title: "Same"}) }
			}},
		} {
			t.Run(c.what, func(t *testing.T) {
				var subVars map[string]string
				switch vars["DB_DRIVER"] {
				case "postgres":
					subVars = pgEnv(t)
				case "mysql":
					subVars = mysqlEnv(t)
				default:
					subVars = env(dbFile(t))
				}
				cl, s := shopAt[V1](t, subVars)
				if err := s.Create(ctx, &V1{Title: "Lamp"}); err != nil {
					t.Fatal(err)
				}
				db := data.For(cl.App).SQL()
				idxQueries := []string{
					`CREATE UNIQUE INDEX "mine_title" ON "products" ("title", "id")`,
					`CREATE INDEX "products_price_unique" ON "products" ("title")`,
				}
				if subVars["DB_DRIVER"] == "mysql" {
					idxQueries = []string{
						"CREATE UNIQUE INDEX `mine_title` ON `products` (`title`, `id`)",
						"CREATE INDEX `products_price_unique` ON `products` (`title`)",
					}
				}
				for _, q := range idxQueries {
					if _, err := db.Exec(q); err != nil {
						t.Fatal(err)
					}
				}
				cl.App.Stop(ctx)

				_, warns := captureLevels(t)
				cl, create := c.start(t, subVars)
				if got := strings.Count(warns.String(), "msg=\""+strings.ReplaceAll(line, `"`, `\"`)+"\""); got != 1 {
					t.Errorf("warn lines %q, want %q once", warns, line)
				}
				for i := range 3 {
					if err := create(i); err != nil {
						t.Fatalf("create %d: %v", i, err)
					}
				}
				db = data.For(cl.App).SQL()
				if got := indexes(t, subVars["DB_DRIVER"], db, "products"); !slices.Equal(got, []string{"mine_title", "products_price_unique"}) && !slices.Equal(got, []string{"mine_title", "products_heading_unique", "products_price_unique"}) {
					t.Errorf("indexes %v", got)
				}
				var title string
				selQ := `SELECT "title" FROM "products" WHERE "id" = 1`
				if subVars["DB_DRIVER"] == "mysql" {
					selQ = "SELECT `title` FROM `products` WHERE `id` = 1"
				}
				if err := db.QueryRow(selQ).Scan(&title); err != nil || title != "Lamp" {
					t.Errorf("the old column holds %q, %v", title, err)
				}
			})
		}
	})
}

// A column no field keeps that would refuse every new row stops the start;
// a unique field added to a table whose rows would all hold its zero value
// says that, not that the values repeat.
func TestMigrateLeftoverAndNewUniqueColumns(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		cl, s1 := shopAt[struct {
			data.Record
			Name string `json:"name"`
		}](t, vars)
		for _, name := range []string{"a", "b"} {
			if err := s1.Create(ctx, &struct {
				data.Record
				Name string `json:"name"`
			}{Name: name}); err != nil {
				t.Fatal(err)
			}
		}
		db := data.For(cl.App).SQL()
		legacyType := "TEXT NOT NULL"
		if vars["DB_DRIVER"] == "mysql" {
			legacyType = "VARCHAR(64) NOT NULL"
		}
		if _, err := db.Exec("CREATE TABLE old (legacy " + legacyType + ")"); err != nil {
			t.Fatal(err)
		}
		cl.App.Stop(ctx)

		type Note struct {
			data.Record
			Body string `json:"body"`
		}
		app := warp.New(warp.ConfigFrom(vars))
		app.Use(data.Module(), stores{"notes", func(db *data.DB) { data.NewStore[Note](db, "old") }})
		err := app.Start(ctx)
		want := `warp: module "data" could not migrate: table old has column legacy, which no field of Note keeps and which is NOT NULL with no default, so every new row would be refused; add the field back, or give the column a default or drop it yourself.`
		if err == nil || err.Error() != want {
			t.Fatalf("Start = %v\nwant %s", err, want)
		}

		type Product struct {
			data.Record
			Name string `json:"name"`
			Code string `json:"code" warp:"unique"`
		}
		app = warp.New(warp.ConfigFrom(vars))
		app.Use(data.Module(), stores{"products", func(db *data.DB) { data.NewStore[Product](db, "products") }})
		err = app.Start(ctx)
		want = `warp: module "data" could not migrate: table products has rows and gains column code, which they would all hold empty, so Product.Code cannot be unique; make the field a pointer so that rows without a value hold NULL, or add the column and fill it in yourself before starting.`
		if err == nil || err.Error() != want {
			t.Fatalf("Start = %v\nwant %s", err, want)
		}
	})
}
