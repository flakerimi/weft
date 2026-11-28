package data

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp"
)

// module is a module named name whose Register runs register.
type module struct {
	name     string
	register func(app *warp.App)
}

func (m module) Name() string { return m.name }

func (m module) Register(app *warp.App) error {
	m.register(app)
	return nil
}

// stores registers data.Module and a module that makes stores with register,
// and returns the app's mistakes as lines.
func stores(t *testing.T, register func(db *DB)) []string {
	t.Helper()
	app := warp.New(warp.ConfigFrom(nil))
	app.Use(Module(), module{"shop", func(app *warp.App) { register(For(app)) }})
	if err := app.Err(); err != nil {
		return strings.Split(err.Error(), "\n")
	}
	return nil
}

type Dims struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type gadget struct {
	Note   string `json:"note"`
	hidden int
}

type Product struct {
	Record
	Name    string     `json:"name" warp:"required,unique"`
	Price   float64    `json:"price" warp:"min=0"`
	Stock   int        `json:"stock"`
	Big     uint32     `json:"big"`
	Live    bool       `json:"live"`
	Ends    *time.Time `json:"ends"`
	Photo   []byte     `json:"photo"`
	Code    *string    `json:"code" warp:"unique"`
	Secret  string     `json:"-"`
	private string
	Dims
	gadget
}

func TestColumnsOf(t *testing.T) {
	tb, mistakes := tableOf(reflect.TypeFor[Product](), "products")
	if len(mistakes) > 0 {
		t.Fatal(mistakes)
	}
	type col struct {
		Name, Field string
		Kind        kind
		Null        bool
		Unique      bool
		Auto        bool
	}
	var got []col
	for _, c := range tb.cols {
		got = append(got, col{c.name, c.field, c.kind, c.null, c.unique, c.auto})
	}
	want := []col{
		{"id", "Product.ID", kindInteger, false, false, true},
		{"created_at", "Product.CreatedAt", kindTime, false, false, true},
		{"updated_at", "Product.UpdatedAt", kindTime, false, false, true},
		{"name", "Product.Name", kindText, false, true, false},
		{"price", "Product.Price", kindReal, false, false, false},
		{"stock", "Product.Stock", kindInteger, false, false, false},
		{"big", "Product.Big", kindInteger, false, false, false},
		{"live", "Product.Live", kindBool, false, false, false},
		{"ends", "Product.Ends", kindTime, true, false, false},
		{"photo", "Product.Photo", kindBlob, false, false, false},
		{"code", "Product.Code", kindText, true, true, false},
		{"width", "Product.Width", kindReal, false, false, false},
		{"height", "Product.Height", kindReal, false, false, false},
		{"note", "Product.Note", kindText, false, false, false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("columns\n%+v\nwant\n%+v", got, want)
	}
	if tb.singular != "product" || tb.model != "Product" {
		t.Fatalf("singular %q, model %q", tb.singular, tb.model)
	}
	// The record's own fields are found wherever Record is embedded.
	type Late struct {
		Name string `json:"name"`
		Record
	}
	late, mistakes := tableOf(reflect.TypeFor[Late](), "lates")
	if len(mistakes) > 0 || late.cols[1].name != "id" || late.col("id").index[0] != 1 {
		t.Fatalf("Record not first: %+v %v", late.cols, mistakes)
	}
}

func TestSingular(t *testing.T) {
	for name, want := range map[string]string{
		"products":         "product",
		"categories":       "category",
		"order_categories": "order_category",
		"order_items":      "order_item",
		"people":           "person",
		"sales_people":     "sales_person",
		"children":         "child",
		"men":              "man",
		"women":            "woman",
		"quizzes":          "quiz",
		"leaves":           "leaf",
		"knives":           "knife",
		"lives":            "life",
		"wives":            "wife",
		"wolves":           "wolf",
		"series":           "series",
		"news":             "news",
		"equipment":        "equipment",
		"species":          "species",
		"information":      "information",
		"staff":            "staff",
		"statuses":         "status",
		"addresses":        "address",
		"boxes":            "box",
		"buses":            "bus",
		"churches":         "church",
		"wishes":           "wish",
		"buzzes":           "buzz",
		"line_items":       "line_item",
		"days":             "day",
		"keys":             "key",
		"stories":          "story",
		"notes":            "note",
		"s":                "s",
	} {
		if got := singular(name); got != want {
			t.Errorf("singular(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestStoreNeedsRecord(t *testing.T) {
	type Plain struct {
		Name string `json:"name"`
	}
	type Pointer struct {
		*Record
		Name string `json:"name"`
	}
	got := stores(t, func(db *DB) {
		NewStore[Plain](db, "products")
		NewStore[Pointer](db, "pointers")
		NewStore[int](db, "numbers")
	})
	want := []string{
		`warp: products: Plain does not embed data.Record; embed it, since a store needs an id and two times.`,
		`warp: pointers: Pointer does not embed data.Record; embed it, since a store needs an id and two times.`,
		`warp: numbers: int does not embed data.Record; embed it, since a store needs an id and two times.`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mistakes\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestUnsupportedField(t *testing.T) {
	type Product struct {
		Record
		Tags  []string          `json:"tags"`
		Attrs map[string]string `json:"attrs"`
		Size  Dims              `json:"size"`
		Twice **string          `json:"twice"`
		Skip  []string          `json:"-"`
	}
	got := stores(t, func(db *DB) { NewStore[Product](db, "products") })
	want := []string{
		`warp: products: Product.Tags is a []string, which a store cannot keep; use text, a number, a bool, a time or bytes, or tag it json:"-".`,
		`warp: products: Product.Attrs is a map[string]string, which a store cannot keep; use text, a number, a bool, a time or bytes, or tag it json:"-".`,
		`warp: products: Product.Size is a data.Dims, which a store cannot keep; use text, a number, a bool, a time or bytes, or tag it json:"-".`,
		`warp: products: Product.Twice is a **string, which a store cannot keep; use text, a number, a bool, a time or bytes, or tag it json:"-".`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mistakes\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestStoreMistakes(t *testing.T) {
	type Untagged struct {
		Record
		Name string
		Note string `json:",omitempty"`
	}
	type Clash struct {
		Record
		Key string `json:"id"`
	}
	type Extra struct {
		B string `json:"a"`
	}
	type Twice struct {
		Record
		A string `json:"a"`
		Extra
	}
	type Pointed struct {
		Record
		*Dims
	}
	type Fine struct {
		Record
	}
	got := stores(t, func(db *DB) {
		NewStore[Untagged](db, "untagged")
		NewStore[Clash](db, "clashes")
		NewStore[Twice](db, "twice")
		NewStore[Pointed](db, "pointed")
		NewStore[Fine](db, "Order Items")
		NewStore[Fine](db, "9lives")
		NewStore[Fine](db, "")
		NewStore[Fine](db, "fines")
		NewStore[Fine](db, "fines")
	})
	want := []string{
		`warp: untagged: Untagged.Name has no json tag; add one, since the column is named after it.`,
		`warp: untagged: Untagged.Note has a json tag with no name; name it, since the column is named after it.`,
		`warp: clashes: Clash.Key has the json name "id", which data.Record keeps; rename it.`,
		`warp: twice: Twice.A and Twice.B both have the json name "a"; rename one.`,
		`warp: pointed: Pointed embeds *Dims, a pointer; embed Dims by value.`,
		`warp: a store's table is named "Order Items"; use lower-case letters, digits and _, such as order_items.`,
		`warp: a store's table is named "9lives"; use lower-case letters, digits and _, such as t_9lives.`,
		`warp: a store's table is named ""; use lower-case letters, digits and _, such as items.`,
		`warp: two stores keep the table fines; make one and share it.`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mistakes\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Index names join the table and the column with _, which either may hold,
// so two stores can ask for one name; the second is a mistake, never an
// index silently left unmade.
func TestIndexNameClash(t *testing.T) {
	type A_B struct {
		Record
		C string `json:"c" warp:"unique"`
	}
	type A struct {
		Record
		BC string `json:"b_c" warp:"unique"`
	}
	type Plain struct {
		Record
		BC string `json:"b_c"`
	}
	got := stores(t, func(db *DB) {
		NewStore[A_B](db, "a_b")
		NewStore[A](db, "a")
		NewStore[Plain](db, "a_x") // not unique: no index, no clash
	})
	want := []string{
		`warp: a: the unique index for A.BC would be named a_b_c_unique, which the a_b store's A_B.C already uses; rename one field or table.`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mistakes\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// Tables and indexes share one set of names in SQLite, so a table named
	// like another store's unique index is a mistake too, either way round.
	got = stores(t, func(db *DB) {
		NewStore[A_B](db, "a_b")
		NewStore[Plain](db, "a_b_c_unique")
	})
	want = []string{`warp: a_b_c_unique: the table would be named like the unique index for A_B.C of the a_b store; rename the table.`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mistakes\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	got = stores(t, func(db *DB) {
		NewStore[Plain](db, "a_b_c_unique")
		NewStore[A_B](db, "a_b")
	})
	want = []string{`warp: a_b: the unique index for A_B.C would be named a_b_c_unique, which is the a_b_c_unique store's table; rename one field or table.`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mistakes\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// codedError is an error with a result code, as modernc.org/sqlite's are.
type codedError struct {
	code int
	text string
}

func (e codedError) Error() string { return e.text }
func (e codedError) Code() int     { return e.code }

// busy reads the driver's code when it has one: SQLITE_BUSY in any of its
// extended forms, and not SQLITE_LOCKED; without a code, only the whole
// message "database is locked" of the innermost error.
func TestBusy(t *testing.T) {
	var d sqlite
	for _, c := range []struct {
		err  error
		want bool
	}{
		{codedError{5, "database is locked (5) (SQLITE_BUSY)"}, true},
		{codedError{261, "database is locked (261) (SQLITE_BUSY_RECOVERY)"}, true},
		{codedError{517, "database is locked (517) (SQLITE_BUSY_SNAPSHOT)"}, true},
		{codedError{773, "database is locked (773) (SQLITE_BUSY_TIMEOUT)"}, true},
		{fmt.Errorf("data: cannot commit: %w", codedError{5, "database is locked"}), true},
		{codedError{6, "database table is locked (6) (SQLITE_LOCKED)"}, false},
		{codedError{262, "database table is locked (262) (SQLITE_LOCKED_SHAREDCACHE)"}, false},
		{codedError{1, "SQL logic error: database is locked"}, false},
		{errString("database is locked"), true},                          // a driver with no codes
		{fmt.Errorf("query: %w", errString("database is locked")), true}, // the innermost error's whole message
		{errString(`sql: Scan error on column index 0, name "name": converting driver.Value type string ("database is locked") to a int: invalid syntax`), false},
		{errString("database table is locked"), false},
		{errString("unable to open database file (14)"), false},
		{errString("constraint failed: UNIQUE constraint failed: products.name (2067)"), false},
	} {
		if got := d.busy(c.err); got != c.want {
			t.Errorf("busy(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}

// Without data.Module, NewStore is given nil, and the app reports the module
// it needs; the store does not panic.
func TestStoreWithoutModule(t *testing.T) {
	app := warp.New(warp.ConfigFrom(nil))
	var s *Store[Product]
	app.Use(module{"shop", func(app *warp.App) { s = NewStore[Product](For(app), "products") }})
	want := `warp: module "shop" needs the "data" module; list data.Module() before it in app/modules.go.`
	if err := app.Err(); err == nil || err.Error() != want {
		t.Fatalf("Err = %v, want %q", err, want)
	}
	if _, err := s.Get(context.Background(), 1); err == nil {
		t.Fatal("Get on a store without a database worked")
	}
}

// Registering reads nothing: an empty or wrong environment is reported at
// start, not as a registration mistake.
func TestRegisterDoesNoWork(t *testing.T) {
	app := warp.New(warp.ConfigFrom(map[string]string{"DB_DRIVER": "oracle"}))
	app.Use(Module(), module{"shop", func(app *warp.App) { NewStore[Product](For(app), "products") }})
	if err := app.Err(); err != nil {
		t.Fatalf("Err = %v, want nil", err)
	}
	if For(app).SQL() != nil {
		t.Fatal("SQL() is not nil before start")
	}
}

// The driver is the app's import, so here there is none.
func TestStartWithoutDriver(t *testing.T) {
	cases := map[string]string{
		"sqlite":   `no database driver is named "sqlite"; import one in main.go, such as _ "modernc.org/sqlite".`,
		"postgres": `no database driver is named "postgres"; import one in main.go, such as _ "github.com/jackc/pgx/v5/stdlib".`,
		"mysql":    `no database driver is named "mysql"; import one in main.go, such as _ "github.com/go-sql-driver/mysql".`,
		"":         `DB_DRIVER is not set; add DB_DRIVER=sqlite and DB_URL=file:data/app.db to .env.`,
		"oracle":   `DB_DRIVER is "oracle", and Warp speaks sqlite, postgres and mysql; set DB_DRIVER to one of those in .env.`,
	}
	for driver, want := range cases {
		app := warp.New(warp.ConfigFrom(map[string]string{"DB_DRIVER": driver, "DB_URL": "file:" + t.TempDir() + "/app.db"}))
		app.Use(Module())
		err := app.Start(context.Background())
		// The core puts warp: and the module in front.
		if want = `warp: module "data" could not migrate: ` + want; err == nil || err.Error() != want {
			t.Errorf("DB_DRIVER=%q: Start = %v, want %q", driver, err, want)
		}
	}
}

func TestPostgresSQL(t *testing.T) {
	type Gadget struct {
		Record
		Name  string  `json:"name" warp:"unique"`
		Price float64 `json:"price"`
		Note  *string `json:"note"`
		Live  bool    `json:"live"`
		Data  []byte  `json:"data"`
		Count *int64  `json:"count"`
	}
	tb, mistakes := tableOf(reflect.TypeFor[Gadget](), "gadgets")
	if len(mistakes) > 0 {
		t.Fatal(mistakes)
	}
	var d postgres
	zero := `'0001-01-01T00:00:00.000000000Z'`
	checks := []struct{ got, want string }{
		{tb.createSQL(d), `CREATE TABLE "gadgets" ("id" BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY, ` +
			`"created_at" TIMESTAMPTZ NOT NULL DEFAULT ` + zero + `, "updated_at" TIMESTAMPTZ NOT NULL DEFAULT ` + zero + `, ` +
			`"name" TEXT COLLATE "pg_c_utf8" NOT NULL DEFAULT '', "price" DOUBLE PRECISION NOT NULL DEFAULT 0, "note" TEXT COLLATE "pg_c_utf8", ` +
			`"live" BOOLEAN NOT NULL DEFAULT FALSE, "data" BYTEA NOT NULL DEFAULT '\x', "count" BIGINT)`},
		{tb.addColumnSQL(d, tb.col("price")), `ALTER TABLE "gadgets" ADD COLUMN "price" DOUBLE PRECISION NOT NULL DEFAULT 0`},
		{tb.uniqueIndexSQL(d, tb.col("name")), `CREATE UNIQUE INDEX IF NOT EXISTS "gadgets_name_unique" ON "gadgets" ("name")`},
		{tb.selectSQL(d), `SELECT "id", "created_at", "updated_at", "name", "price", "note", "live", "data", "count" FROM "gadgets" WHERE "id" = $1`},
		{tb.insertSQL(d), `INSERT INTO "gadgets" ("created_at", "updated_at", "name", "price", "note", "live", "data", "count") VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING "id"`},
		{tb.updateSQL(d, []*column{tb.col("price"), tb.col("name")}), `UPDATE "gadgets" SET "price" = $1, "name" = $2, "updated_at" = $3 WHERE "id" = $4 ` +
			`RETURNING "id", "created_at", "updated_at", "name", "price", "note", "live", "data", "count"`},
		{tb.deleteSQL(d), `DELETE FROM "gadgets" WHERE "id" = $1`},
		{d.contains("name", 2), `"name" ILIKE $2 ESCAPE '\'`},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("got\n%s\nwant\n%s", c.got, c.want)
		}
	}
}

func TestMySQLSQL(t *testing.T) {
	type Gadget struct {
		Record
		Name  string  `json:"name" warp:"unique"`
		Price float64 `json:"price"`
		Note  *string `json:"note"`
		Body  string  `json:"body"`
		Code  string  `json:"code" warp:"max=64"`
		Live  bool    `json:"live"`
		Data  []byte  `json:"data"`
		Count *int64  `json:"count"`
	}
	tb, mistakes := tableOf(reflect.TypeFor[Gadget](), "gadgets")
	if len(mistakes) > 0 {
		t.Fatal(mistakes)
	}
	var d mysql
	zero := `'0001-01-01 00:00:00.000000'`
	checks := []struct{ got, want string }{
		{tb.createSQL(d), "CREATE TABLE `gadgets` (`id` BIGINT AUTO_INCREMENT PRIMARY KEY, " +
			"`created_at` DATETIME(6) NOT NULL DEFAULT " + zero + ", `updated_at` DATETIME(6) NOT NULL DEFAULT " + zero + ", " +
			"`name` VARCHAR(255) NOT NULL DEFAULT '', `price` DOUBLE NOT NULL DEFAULT 0, `note` LONGTEXT, " +
			"`body` LONGTEXT NOT NULL DEFAULT (''), `code` VARCHAR(255) NOT NULL DEFAULT '', " +
			"`live` TINYINT(1) NOT NULL DEFAULT 0, `data` LONGBLOB NOT NULL DEFAULT (_binary''), `count` BIGINT) DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin"},
		{tb.addColumnSQL(d, tb.col("price")), "ALTER TABLE `gadgets` ADD COLUMN `price` DOUBLE NOT NULL DEFAULT 0"},
		{tb.uniqueIndexSQL(d, tb.col("name")), "CREATE UNIQUE INDEX `gadgets_name_unique` ON `gadgets` (`name`)"},
		{tb.selectSQL(d), "SELECT `id`, `created_at`, `updated_at`, `name`, `price`, `note`, `body`, `code`, `live`, `data`, `count` FROM `gadgets` WHERE `id` = ?"},
		{tb.insertSQL(d), "INSERT INTO `gadgets` (`created_at`, `updated_at`, `name`, `price`, `note`, `body`, `code`, `live`, `data`, `count`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"},
		{tb.updateSQL(d, []*column{tb.col("price"), tb.col("name")}), "UPDATE `gadgets` SET `price` = ?, `name` = ?, `updated_at` = ? WHERE `id` = ?"},
		{tb.deleteSQL(d), "DELETE FROM `gadgets` WHERE `id` = ?"},
		{d.contains("name", 2), "LOWER(`name`) LIKE LOWER(?) ESCAPE '!'"},
		{d.containsText(`50% _ ! \`), `%50!% !_ !! \%`},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("got\n%s\nwant\n%s", c.got, c.want)
		}
	}
}

func TestMySQLDSNAndRedaction(t *testing.T) {
	var my mysql
	dsn, _, _, _, err := my.dsn("mysql://app:p%40ss%3A1@127.0.0.1:3306/weft")
	if err != nil {
		t.Fatalf("dsn = %v", err)
	}
	if !strings.HasPrefix(dsn, "app:p@ss:1@tcp(127.0.0.1:3306)/weft?") ||
		!strings.Contains(dsn, "innodb_lock_wait_timeout=5") {
		t.Fatalf("dsn = %q", dsn)
	}
	if _, _, _, _, err := my.dsn("mysql:///nohost"); err == nil || !strings.Contains(err.Error(), "not a valid MySQL URL") {
		t.Fatalf("invalid mysql url = %v", err)
	}
	var pg postgres
	pgDSN, _, _, _, err := pg.dsn("postgres://weft:s3cret@127.0.0.1:5432/weft?sslmode=disable")
	if err != nil || !strings.Contains(pgDSN, "lock_timeout=5000") {
		t.Fatalf("pg dsn = %q, %v", pgDSN, err)
	}
	for raw, want := range map[string]string{
		"postgres://weft:s3cret@127.0.0.1:5432/weft":                          "postgres://weft:xxxxx@127.0.0.1:5432/weft",
		"postgres://weft@127.0.0.1:5432/weft?password=s3cret&sslmode=disable": "postgres://weft@127.0.0.1:5432/weft?password=xxxxx&sslmode=disable",
		"mysql://root:p%40ss@127.0.0.1:3306/weft":                             "mysql://root:xxxxx@127.0.0.1:3306/weft",
		"root:s3cret@tcp(127.0.0.1:3306)/weft?parseTime=true":                 "root:xxxxx@tcp(127.0.0.1:3306)/weft?parseTime=true",
		"host=127.0.0.1 user=weft password=s3cret dbname=weft":                "host=127.0.0.1 user=weft password=xxxxx dbname=weft",
		"host=127.0.0.1 user=weft password = s3cret dbname=weft":              "host=127.0.0.1 user=weft password = xxxxx dbname=weft",
		"host=127.0.0.1 user=weft password='s3c ret' dbname=weft":             "host=127.0.0.1 user=weft password=xxxxx dbname=weft",
		"host=127.0.0.1 user=weft password = 's3c ret' dbname=weft":           "host=127.0.0.1 user=weft password = xxxxx dbname=weft",
		"host=127.0.0.1 user=weft sslpassword=s3cret dbname=weft":             "host=127.0.0.1 user=weft sslpassword=xxxxx dbname=weft",
		"postgres://weft@127.0.0.1:5432/weft?sslpassword=s3cret":              "postgres://weft@127.0.0.1:5432/weft?sslpassword=xxxxx",
		"file:data/app.db": "file:data/app.db",
	} {
		if got := redactURL(raw); got != want {
			t.Errorf("redactURL(%q) = %q, want %q", raw, got, want)
		}
	}

	// A unique text field with max > 255 is refused at registration; sort and filter with max > 255 are allowed.
	type TooLongUnique struct {
		Record
		Slug string `json:"slug" warp:"unique,max=300"`
	}
	got := stores(t, func(db *DB) { NewStore[TooLongUnique](db, "items") })
	want := []string{`warp: items: TooLongUnique.Slug has max=300 with unique, which MySQL keeps in VARCHAR(255); use max=255 or less, or remove unique.`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mistakes = %v, want %v", got, want)
	}
	type LongSortable struct {
		Record
		Body string `json:"body" warp:"max=1000" data:"sort,filter"`
	}
	if got := stores(t, func(db *DB) { NewStore[LongSortable](db, "items") }); len(got) != 0 {
		t.Fatalf("LongSortable mistakes = %v, want none", got)
	}
}

func TestCreateTableSQL(t *testing.T) {
	type Gadget struct {
		Record
		Name  string   `json:"name" warp:"unique"`
		Price float64  `json:"price"`
		Note  *string  `json:"note"`
		Live  bool     `json:"live"`
		Data  []byte   `json:"data"`
		Odd   string   `json:"odd\"name"`
		Count *int64   `json:"count"`
		Skip  []string `json:"-"`
	}
	tb, mistakes := tableOf(reflect.TypeFor[Gadget](), "gadgets")
	if len(mistakes) > 0 {
		t.Fatal(mistakes)
	}
	var d sqlite
	zero := `'0001-01-01T00:00:00.000000000Z'`
	checks := []struct{ got, want string }{
		{tb.createSQL(d), `CREATE TABLE "gadgets" ("id" INTEGER PRIMARY KEY AUTOINCREMENT, ` +
			`"created_at" TEXT NOT NULL DEFAULT ` + zero + `, "updated_at" TEXT NOT NULL DEFAULT ` + zero + `, ` +
			`"name" TEXT NOT NULL DEFAULT '', "price" REAL NOT NULL DEFAULT 0, "note" TEXT, ` +
			`"live" INTEGER NOT NULL DEFAULT 0, "data" BLOB NOT NULL DEFAULT X'', "odd""name" TEXT NOT NULL DEFAULT '', "count" INTEGER)`},
		{tb.addColumnSQL(d, tb.col("price")), `ALTER TABLE "gadgets" ADD COLUMN "price" REAL NOT NULL DEFAULT 0`},
		{tb.uniqueIndexSQL(d, tb.col("name")), `CREATE UNIQUE INDEX IF NOT EXISTS "gadgets_name_unique" ON "gadgets" ("name")`},
		{tb.selectSQL(d), `SELECT "id", "created_at", "updated_at", "name", "price", "note", "live", "data", "odd""name", "count" FROM "gadgets" WHERE "id" = ?`},
		{tb.insertSQL(d), `INSERT INTO "gadgets" ("created_at", "updated_at", "name", "price", "note", "live", "data", "odd""name", "count") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING "id"`},
		{tb.updateSQL(d, []*column{tb.col("price"), tb.col("name")}), `UPDATE "gadgets" SET "price" = ?, "name" = ?, "updated_at" = ? WHERE "id" = ? ` +
			`RETURNING "id", "created_at", "updated_at", "name", "price", "note", "live", "data", "odd""name", "count"`},
		{tb.deleteSQL(d), `DELETE FROM "gadgets" WHERE "id" = ?`},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("got\n%s\nwant\n%s", c.got, c.want)
		}
	}
}

func TestSoftRecordSQL(t *testing.T) {
	type SoftProduct struct {
		SoftRecord
		Name  string  `json:"name" warp:"unique"`
		Price float64 `json:"price"`
	}
	tb, mistakes := tableOf(reflect.TypeFor[SoftProduct](), "products")
	if len(mistakes) > 0 {
		t.Fatal(mistakes)
	}
	if !tb.soft {
		t.Fatal("table is not marked soft")
	}
	var sq sqlite
	var pg postgres
	var my mysql
	if got, want := tb.uniqueIndexSQL(sq, tb.col("name")), `CREATE UNIQUE INDEX IF NOT EXISTS "products_name_unique" ON "products" ("name") WHERE "deleted_at" IS NULL`; got != want {
		t.Errorf("sqlite unique index:\ngot  %s\nwant %s", got, want)
	}
	if got, want := tb.uniqueIndexSQL(pg, tb.col("name")), `CREATE UNIQUE INDEX IF NOT EXISTS "products_name_unique" ON "products" ("name") WHERE "deleted_at" IS NULL`; got != want {
		t.Errorf("postgres unique index:\ngot  %s\nwant %s", got, want)
	}
	if got, want := tb.uniqueIndexSQL(my, tb.col("name")), "CREATE UNIQUE INDEX `products_name_unique` ON `products` (`name`, `deleted_flag`)"; got != want {
		t.Errorf("mysql unique index:\ngot  %s\nwant %s", got, want)
	}
	if !strings.Contains(tb.createSQL(my), "`deleted_flag` TINYINT AS (CASE WHEN `deleted_at` IS NULL THEN 0 ELSE NULL END) VIRTUAL") {
		t.Errorf("mysql createSQL missing deleted_flag: %s", tb.createSQL(my))
	}
	if got, want := tb.selectSQL(sq), `SELECT "id", "created_at", "updated_at", "deleted_at", "name", "price" FROM "products" WHERE "id" = ? AND "deleted_at" IS NULL`; got != want {
		t.Errorf("selectSQL:\ngot  %s\nwant %s", got, want)
	}
	if got, want := tb.deleteSQL(sq), `UPDATE "products" SET "deleted_at" = ? WHERE "id" = ? AND "deleted_at" IS NULL`; got != want {
		t.Errorf("deleteSQL:\ngot  %s\nwant %s", got, want)
	}
}

func TestRelationsMistakesAndTitle(t *testing.T) {
	// Title resolution: data:"title" wins, then Name/name, then first string field.
	type WithTitleTag struct {
		Record
		Code  string `json:"code"`
		Label string `json:"label" data:"title"`
		Name  string `json:"name"`
	}
	tb, mistakes := tableOf(reflect.TypeFor[WithTitleTag](), "tagged")
	if len(mistakes) > 0 || tb.titleColumn() == nil || tb.titleColumn().name != "label" {
		t.Fatalf("WithTitleTag: title=%v, mistakes=%v", tb.titleColumn(), mistakes)
	}
	type WithNameField struct {
		Record
		Code string `json:"code"`
		Name string `json:"name"`
	}
	tb, mistakes = tableOf(reflect.TypeFor[WithNameField](), "named")
	if len(mistakes) > 0 || tb.titleColumn() == nil || tb.titleColumn().name != "name" {
		t.Fatalf("WithNameField: title=%v, mistakes=%v", tb.titleColumn(), mistakes)
	}
	type WithFirstString struct {
		Record
		Stock int    `json:"stock"`
		Label string `json:"label"`
		Other string `json:"other"`
	}
	tb, mistakes = tableOf(reflect.TypeFor[WithFirstString](), "firsts")
	if len(mistakes) > 0 || tb.titleColumn() == nil || tb.titleColumn().name != "label" {
		t.Fatalf("WithFirstString: title=%v, mistakes=%v", tb.titleColumn(), mistakes)
	}

	// Mistakes on data:"title" and belongs_to.
	type NonStringTitle struct {
		Record
		Count int `json:"count" data:"title"`
	}
	type TwoTitles struct {
		Record
		A string `json:"a" data:"title"`
		B string `json:"b" data:"title"`
	}
	type BadBelongsTo struct {
		Record
		CategoryID string `json:"category_id" data:"belongs_to=categories"`
	}
	type NoTextTarget struct {
		Record
		Count int `json:"count"`
	}
	type ChildOfNoText struct {
		Record
		TargetID int64 `json:"target_id" data:"belongs_to=targets"`
	}
	got := stores(t, func(db *DB) {
		NewStore[NonStringTitle](db, "non_string")
		NewStore[TwoTitles](db, "two_titles")
		NewStore[BadBelongsTo](db, "bad_bt")
		NewStore[NoTextTarget](db, "targets")
		NewStore[ChildOfNoText](db, "children")
	})
	want := []string{
		`warp: non_string: NonStringTitle.Count is tagged data:"title", and title is for text; tag a string field data:"title".`,
		`warp: two_titles: TwoTitles.A and TwoTitles.B are both tagged data:"title"; tag at most one string field data:"title".`,
		`warp: bad_bt: BadBelongsTo.CategoryID is tagged data:"belongs_to=categories", and belongs_to is for an int64 or *int64 id; use int64 or *int64.`,
		`warp: targets: NoTextTarget has no text field to name its records in /all or a relation; add a string field, or tag one data:"title".`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mistakes\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// Foreign key REFERENCES ... ON DELETE RESTRICT in CREATE TABLE across all three dialects.
	type ChildWithFK struct {
		Record
		CategoryID int64  `json:"category_id" data:"belongs_to=categories"`
		BrandID    *int64 `json:"brand_id" data:"belongs_to=brands"`
	}
	fkTable, fkMistakes := tableOf(reflect.TypeFor[ChildWithFK](), "products")
	if len(fkMistakes) > 0 {
		t.Fatalf("ChildWithFK mistakes = %v", fkMistakes)
	}
	if got := fkTable.createSQL(sqlite{}); !strings.Contains(got, `"category_id" INTEGER NOT NULL REFERENCES "categories" ("id") ON DELETE RESTRICT`) ||
		!strings.Contains(got, `"brand_id" INTEGER REFERENCES "brands" ("id") ON DELETE RESTRICT`) {
		t.Fatalf("sqlite FK createSQL = %s", got)
	}
	if got := fkTable.createSQL(postgres{}); !strings.Contains(got, `"category_id" BIGINT NOT NULL REFERENCES "categories" ("id") ON DELETE RESTRICT`) ||
		!strings.Contains(got, `"brand_id" BIGINT REFERENCES "brands" ("id") ON DELETE RESTRICT`) {
		t.Fatalf("postgres FK createSQL = %s", got)
	}
	if got := fkTable.createSQL(mysql{}); !strings.Contains(got, "`category_id` BIGINT NOT NULL") ||
		!strings.Contains(got, "FOREIGN KEY (`category_id`) REFERENCES `categories` (`id`) ON DELETE RESTRICT") ||
		!strings.Contains(got, "FOREIGN KEY (`brand_id`) REFERENCES `brands` (`id`) ON DELETE RESTRICT") {
		t.Fatalf("mysql FK createSQL = %s", got)
	}

	// S2: A SoftRecord model that belongs_to a non-soft parent is refused at registration.
	type HardParent struct {
		Record
		Name string `json:"name"`
	}
	type SoftChildOfHard struct {
		SoftRecord
		Name     string `json:"name"`
		ParentID int64  `json:"parent_id" data:"belongs_to=parents"`
	}
	gotSoft := stores(t, func(db *DB) {
		NewStore[HardParent](db, "parents")
		NewStore[SoftChildOfHard](db, "children")
	})
	wantSoft := []string{
		`warp: children: SoftChildOfHard embeds data.SoftRecord and belongs_to parents (HardParent), which does not; make HardParent embed data.SoftRecord too, or make SoftChildOfHard embed data.Record.`,
	}
	if !reflect.DeepEqual(gotSoft, wantSoft) {
		t.Fatalf("soft child of hard parent:\n%s\nwant\n%s", strings.Join(gotSoft, "\n"), strings.Join(wantSoft, "\n"))
	}

	// Task 4b: many_to_many join table DDL across all three dialects.
	if got := joinTableCreateSQL(sqlite{}, "tags", "articles"); got != `CREATE TABLE IF NOT EXISTS "articles_tags" ("article_id" INTEGER NOT NULL REFERENCES "articles" ("id") ON DELETE CASCADE, "tag_id" INTEGER NOT NULL REFERENCES "tags" ("id") ON DELETE CASCADE, UNIQUE ("article_id", "tag_id"))` {
		t.Fatalf("sqlite joinTableCreateSQL = %s", got)
	}
	if got := joinTableCreateSQL(postgres{}, "articles", "tags"); got != `CREATE TABLE IF NOT EXISTS "articles_tags" ("article_id" BIGINT NOT NULL REFERENCES "articles" ("id") ON DELETE CASCADE, "tag_id" BIGINT NOT NULL REFERENCES "tags" ("id") ON DELETE CASCADE, UNIQUE ("article_id", "tag_id"))` {
		t.Fatalf("postgres joinTableCreateSQL = %s", got)
	}
	if got := joinTableCreateSQL(mysql{}, "tags", "articles"); got != "CREATE TABLE IF NOT EXISTS `articles_tags` (`article_id` BIGINT NOT NULL, `tag_id` BIGINT NOT NULL, UNIQUE KEY `articles_tags_unique` (`article_id`, `tag_id`), FOREIGN KEY (`article_id`) REFERENCES `articles` (`id`) ON DELETE CASCADE, FOREIGN KEY (`tag_id`) REFERENCES `tags` (`id`) ON DELETE CASCADE) DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin" {
		t.Fatalf("mysql joinTableCreateSQL = %s", got)
	}

	// S3-I1: Two many_to_many fields on one model pointing to the same target table
	// are refused at registration in one sentence.
	type TwoSameM2M struct {
		Record
		Name        string  `json:"name"`
		TagIDs      []int64 `json:"tag_ids" data:"many_to_many=tags"`
		FeaturedIDs []int64 `json:"featured_ids" data:"many_to_many=tags"`
	}
	gotSameM2M := stores(t, func(db *DB) {
		NewStore[TwoSameM2M](db, "articles")
	})
	wantSameM2M := []string{
		`warp: articles: TwoSameM2M.TagIDs and TwoSameM2M.FeaturedIDs are both tagged data:"many_to_many=tags"; use at most one many_to_many relation to tags on a model.`,
	}
	if !reflect.DeepEqual(gotSameM2M, wantSameM2M) {
		t.Fatalf("two many_to_many to same target:\n%s\nwant\n%s", strings.Join(gotSameM2M, "\n"), strings.Join(wantSameM2M, "\n"))
	}

	// S3-C1: A many_to_many join table that clashes with a registered store's table
	// (either when the store is registered first or when the store is registered after),
	// or two distinct table pairs whose join table names collide (a_b + c vs a + b_c),
	// is refused at registration in one sentence.
	type ClashTag struct {
		Record
		Name string `json:"name"`
	}
	type ClashArticle struct {
		Record
		Title  string  `json:"title"`
		TagIDs []int64 `json:"tag_ids" data:"many_to_many=tags"`
	}
	type ClashNote struct {
		Record
		Note string `json:"note"`
	}
	gotClash1 := stores(t, func(db *DB) {
		NewStore[ClashNote](db, "articles_tags")
		NewStore[ClashTag](db, "tags")
		NewStore[ClashArticle](db, "articles")
	})
	wantClash1 := []string{
		`warp: articles: the many_to_many join table for ClashArticle.TagIDs would be named articles_tags, which is the articles_tags store's table; rename one table.`,
	}
	if !reflect.DeepEqual(gotClash1, wantClash1) {
		t.Fatalf("join table clashes with earlier store:\n%s\nwant\n%s", strings.Join(gotClash1, "\n"), strings.Join(wantClash1, "\n"))
	}

	gotClash2 := stores(t, func(db *DB) {
		NewStore[ClashTag](db, "tags")
		NewStore[ClashArticle](db, "articles")
		NewStore[ClashNote](db, "articles_tags")
	})
	wantClash2 := []string{
		`warp: articles_tags: the table would be named like the many_to_many join table for ClashArticle.TagIDs of the articles store; rename the table.`,
	}
	if !reflect.DeepEqual(gotClash2, wantClash2) {
		t.Fatalf("store clashes with earlier join table:\n%s\nwant\n%s", strings.Join(gotClash2, "\n"), strings.Join(wantClash2, "\n"))
	}

	type PairAB struct {
		Record
		Name string  `json:"name"`
		CIDs []int64 `json:"c_ids" data:"many_to_many=c"`
	}
	type PairA struct {
		Record
		Name  string  `json:"name"`
		BCIDs []int64 `json:"b_c_ids" data:"many_to_many=b_c"`
	}
	gotPairClash := stores(t, func(db *DB) {
		NewStore[ClashTag](db, "c")
		NewStore[ClashTag](db, "b_c")
		NewStore[PairAB](db, "a_b")
		NewStore[PairA](db, "a")
	})
	wantPairClash := []string{
		`warp: a: the many_to_many join table for PairA.BCIDs would be named a_b_c, which the a_b store's PairAB.CIDs already uses for (a_b, c); rename one table.`,
	}
	if !reflect.DeepEqual(gotPairClash, wantPairClash) {
		t.Fatalf("two pairs clash on join table name:\n%s\nwant\n%s", strings.Join(gotPairClash, "\n"), strings.Join(wantPairClash, "\n"))
	}

	// Task 4c & M1: has_many registration mistakes (bad table name, bad fk_col name, missing warp:"readonly").
	type BadHasMany struct {
		Record
		Name      string  `json:"name"`
		BadTable  []int64 `json:"bad_table" warp:"readonly" data:"has_many=BadTable"`
		BadCol    []int64 `json:"bad_col" warp:"readonly" data:"has_many=products:BadCol"`
		NoROSlice []int64 `json:"no_ro_ids" data:"has_many=products"`
		NoRORefs  []Ref   `json:"no_ro_refs" data:"has_many=products:category_id"`
	}
	gotHM := stores(t, func(db *DB) {
		NewStore[BadHasMany](db, "categories")
	})
	wantHM := []string{
		`warp: categories: BadHasMany.BadTable is tagged data:"has_many=BadTable", and "BadTable" is not a table name; use lower-case letters, digits and _, such as badtable.`,
		`warp: categories: BadHasMany.BadCol is tagged data:"has_many=products:BadCol", and "BadCol" is not a column name; use lower-case letters, digits and _, such as badcol.`,
		`warp: categories: BadHasMany.NoROSlice is tagged data:"has_many=products"; tag it warp:"readonly" too, since has_many is read only.`,
		`warp: categories: BadHasMany.NoRORefs is tagged data:"has_many=products:category_id"; tag it warp:"readonly" too, since has_many is read only.`,
	}
	if !reflect.DeepEqual(gotHM, wantHM) {
		t.Fatalf("has_many registration mistakes:\n%s\nwant\n%s", strings.Join(gotHM, "\n"), strings.Join(wantHM, "\n"))
	}

	// Task 5a: db.Migrate registration mistakes (including >255-byte name and db.Migrate after start; store clashes are checked at start for pending migrations only).
	longName := strings.Repeat("a", 256)
	gotMig := stores(t, func(db *DB) {
		db.Migrate(
			Migration{Name: "", Steps: []Step{DropTable("old_items")}},
			Migration{Name: longName, Steps: []Step{DropTable("old_items")}},
			Migration{Name: "2026_01_nosteps"},
			Migration{Name: "2026_01_valid", Steps: []Step{DropTable("old_items")}},
			Migration{Name: "2026_01_valid", Steps: []Step{DropTable("other_items")}},
			Migration{Name: "2026_02_badsteps", Steps: []Step{
				{},
				RenameTable("BadFrom", "good_to"),
				RenameTable("good_from", "BadTo"),
				RenameTable("same_name", "same_name"),
				DropTable("BadDrop"),
				DropTable("_warp_migrations"),
				RenameColumn("BadTable", "old_col", "new_col"),
				RenameColumn("products", "BadOld", "new_col"),
				RenameColumn("products", "old_col", "BadNew"),
				RenameColumn("products", "same_col", "same_col"),
				RenameColumn("products", "id", "new_id"),
				DropColumn("BadTable", "old_col"),
				DropColumn("products", "BadCol"),
				DropColumn("products", "created_at"),
				AddForeignKey("BadTable", "category_id"),
				AddForeignKey("products", "BadCol"),
				AddForeignKey("products", "id"),
				AddForeignKey("_warp_migrations", "name"),
			}},
		)
	})
	wantMig := []string{
		`warp: db.Migrate: migration #1 has no name; give each Migration a unique name, such as "2026_01_rename_sku".`,
		`warp: db.Migrate: migration "` + longName + `" is longer than 255 bytes; give it a shorter name.`,
		`warp: db.Migrate: migration "2026_01_nosteps" has no steps; add at least one Step, such as data.RenameColumn or data.DropColumn.`,
		`warp: db.Migrate: migration "2026_01_valid" is listed twice; give each Migration a unique name.`,
		`warp: db.Migrate: migration "2026_02_badsteps" step #1 is an empty data.Step; build each step with data.RenameTable, data.DropTable, data.RenameColumn, data.DropColumn or data.AddForeignKey.`,
		`warp: db.Migrate: migration "2026_02_badsteps" RenameTable from "BadFrom" is not a table name; use lower-case letters, digits and _, such as badfrom.`,
		`warp: db.Migrate: migration "2026_02_badsteps" RenameTable to "BadTo" is not a table name; use lower-case letters, digits and _, such as badto.`,
		`warp: db.Migrate: migration "2026_02_badsteps" RenameTable("same_name", "same_name") names the same table twice; give two different table names.`,
		`warp: db.Migrate: migration "2026_02_badsteps" DropTable "BadDrop" is not a table name; use lower-case letters, digits and _, such as baddrop.`,
		`warp: db.Migrate: migration "2026_02_badsteps" targets "_warp_migrations", which warp/data keeps its migration history in; target an app table instead.`,
		`warp: db.Migrate: migration "2026_02_badsteps" RenameColumn table "BadTable" is not a table name; use lower-case letters, digits and _, such as badtable.`,
		`warp: db.Migrate: migration "2026_02_badsteps" RenameColumn from "BadOld" is not a column name; use lower-case letters, digits and _, such as badold.`,
		`warp: db.Migrate: migration "2026_02_badsteps" RenameColumn to "BadNew" is not a column name; use lower-case letters, digits and _, such as badnew.`,
		`warp: db.Migrate: migration "2026_02_badsteps" RenameColumn("products", "same_col", "same_col") names the same column twice; give two different column names.`,
		`warp: db.Migrate: migration "2026_02_badsteps" RenameColumn targets "id" on products, which data.Record keeps; target one of the model's own columns.`,
		`warp: db.Migrate: migration "2026_02_badsteps" DropColumn table "BadTable" is not a table name; use lower-case letters, digits and _, such as badtable.`,
		`warp: db.Migrate: migration "2026_02_badsteps" DropColumn column "BadCol" is not a column name; use lower-case letters, digits and _, such as badcol.`,
		`warp: db.Migrate: migration "2026_02_badsteps" DropColumn targets "created_at" on products, which data.Record keeps; target one of the model's own columns.`,
		`warp: db.Migrate: migration "2026_02_badsteps" AddForeignKey table "BadTable" is not a table name; use lower-case letters, digits and _, such as badtable.`,
		`warp: db.Migrate: migration "2026_02_badsteps" AddForeignKey column "BadCol" is not a column name; use lower-case letters, digits and _, such as badcol.`,
		`warp: db.Migrate: migration "2026_02_badsteps" AddForeignKey targets "id" on products, which data.Record keeps; target one of the model's own columns.`,
		`warp: db.Migrate: migration "2026_02_badsteps" targets "_warp_migrations", which warp/data keeps its migration history in; target an app table instead.`,
	}
	if !reflect.DeepEqual(gotMig, wantMig) {
		t.Fatalf("db.Migrate registration mistakes:\n%s\nwant\n%s", strings.Join(gotMig, "\n"), strings.Join(wantMig, "\n"))
	}

	gotAfterStart := stores(t, func(db *DB) {
		db.mu.Lock()
		db.started = true
		db.mu.Unlock()
		db.Migrate(Migration{Name: "2026_04_late", Steps: []Step{DropTable("old_items")}})
	})
	wantAfterStart := []string{
		`warp: db.Migrate was called after the app started; call it in a module's Register.`,
	}
	if !reflect.DeepEqual(gotAfterStart, wantAfterStart) {
		t.Fatalf("db.Migrate after start:\n%s\nwant\n%s", strings.Join(gotAfterStart, "\n"), strings.Join(wantAfterStart, "\n"))
	}
}

// AddForeignKey is a step of its own: its canonical form reads back as the
// same step, and its digest is its own, so a migration that ran with it never
// matches one that lists another step.
func TestAddForeignKeyStep(t *testing.T) {
	st := AddForeignKey("products", "category_id")
	if got := st.canonical(); got != "add_foreign_key products category_id" {
		t.Errorf("canonical = %q", got)
	}
	if got := st.describe(); got != "AddForeignKey products.category_id" {
		t.Errorf("describe = %q", got)
	}
	back, ok := parseStepCanonical(st.canonical())
	if !ok || back != st {
		t.Errorf("parseStepCanonical(%q) = %+v, %v; want %+v", st.canonical(), back, ok, st)
	}
	for _, other := range []Step{DropColumn("products", "category_id"), RenameColumn("products", "category_id", "category_id"), AddForeignKey("products", "brand_id")} {
		if stepDigest(other) == stepDigest(st) {
			t.Errorf("%s has the digest of %s", other.describe(), st.describe())
		}
	}
}

func TestDeleteBySQL(t *testing.T) {
	type Session struct {
		Record
		UserID int64  `json:"user_id"`
		Odd    string `json:"odd\"name"`
	}
	tb, mistakes := tableOf(reflect.TypeFor[Session](), "sessions")
	if len(mistakes) > 0 {
		t.Fatal(mistakes)
	}
	var d sqlite
	if got, want := tb.deleteBySQL(d, tb.col("user_id")), `DELETE FROM "sessions" WHERE "user_id" = ?`; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got, want := tb.deleteBySQL(d, tb.col(`odd"name`)), `DELETE FROM "sessions" WHERE "odd""name" = ?`; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestDeleteBeforeSQL(t *testing.T) {
	type Session struct {
		Record
		ExpiresAt time.Time `json:"expires_at"`
	}
	tb, mistakes := tableOf(reflect.TypeFor[Session](), "sessions")
	if len(mistakes) > 0 {
		t.Fatal(mistakes)
	}
	var d sqlite
	if got, want := tb.deleteBeforeSQL(d, tb.col("expires_at")), `DELETE FROM "sessions" WHERE "expires_at" < ?`; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTimeText(t *testing.T) {
	var d sqlite
	at := time.Date(2026, 11, 25, 10, 30, 0, 123456789, time.FixedZone("CET", 3600))
	text := d.timeValue(at)
	if text != "2026-11-25T09:30:00.123456000Z" {
		t.Fatalf("timeValue = %v", text)
	}
	back, err := d.scanTime(text)
	if err != nil || !back.Equal(at.Truncate(time.Microsecond)) || back.Location() != time.UTC {
		t.Fatalf("scanTime = %v, %v", back, err)
	}
	// Fixed width, so the text sorts as the times do.
	if a, b := d.timeValue(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)).(string), d.timeValue(time.Date(2026, 1, 1, 0, 0, 0, 5000, time.UTC)).(string); a >= b {
		t.Fatalf("%s sorts after %s", a, b)
	}
	if _, err := d.scanTime("yesterday"); err == nil {
		t.Fatal("scanTime took yesterday")
	}
}

func TestUniqueColumn(t *testing.T) {
	var d sqlite
	cases := []struct {
		err, table, col string
		ok              bool
	}{
		{"constraint failed: UNIQUE constraint failed: products.name (2067)", "products", "name", true},
		{"UNIQUE constraint failed: products.odd.name", "products", "odd.name", true},
		{"constraint failed: UNIQUE constraint failed: other.name (2067)", "products", "", false},
		{"constraint failed: NOT NULL constraint failed: products.name (1299)", "products", "", false},
		{"constraint failed: UNIQUE constraint failed: products.a, products.b (2067)", "products", "", false},
	}
	for _, c := range cases {
		col, ok := d.uniqueColumn(errString(c.err), c.table)
		if col != c.col || ok != c.ok {
			t.Errorf("uniqueColumn(%q) = %q, %v", c.err, col, ok)
		}
	}
}

type errString string

func (e errString) Error() string { return string(e) }

// A URI's path is the file's, but for a drive on Windows, where SQLite reads
// /C:/srv/app.db as C:/srv/app.db.
func TestURIFile(t *testing.T) {
	for _, c := range []struct {
		path    string
		windows bool
		want    string
	}{
		{"/C:/srv/app.db", true, "C:/srv/app.db"},
		{"/c:/app.db", true, "c:/app.db"},
		{"/C:", true, "C:"},
		{"/srv/app.db", true, "/srv/app.db"},
		{"/C:x/app.db", true, "/C:x/app.db"},
		{"/1:/app.db", true, "/1:/app.db"},
		{"data/app.db", true, "data/app.db"},
		{"/C:/srv/app.db", false, "/C:/srv/app.db"},
	} {
		if got := uriFile(c.path, c.windows); got != c.want {
			t.Errorf("uriFile(%q, %v) = %q, want %q", c.path, c.windows, got, c.want)
		}
	}
}

func TestDSN(t *testing.T) {
	var d sqlite
	settings := "_busy_timeout=5000&_foreign_keys=1&_journal_mode=WAL&_txlock=immediate"
	drive := "/C:/srv"
	if runtime.GOOS == "windows" {
		drive = "C:/srv"
	}
	cases := []struct {
		url, dsn, dir string
		memory        bool
		notes         int
	}{
		{"file:data/app.db", "file:data/app.db?" + settings, "data", false, 0},
		{"file:data/app.db?cache=shared", "file:data/app.db?cache=shared&" + settings, "data", false, 0},
		{"file:///srv/app.db", "file:///srv/app.db?" + settings, "/srv", false, 0},
		// SQLite reads /C: in a URI's path as the drive on Windows alone.
		{"file:///C:/srv/app.db", "file:///C:/srv/app.db?" + settings, drive, false, 0},
		{"app.db", "app.db?" + settings, ".", false, 0},
		{":memory:", ":memory:?" + settings, "", true, 0},
		{"file::memory:?cache=shared", "file::memory:?cache=shared&" + settings, "", true, 0},
		{"file:x.db?mode=memory", "file:x.db?mode=memory&" + settings, "", true, 0},
		// Warp's own settings replace the URL's for the keys the store relies
		// on, aliases and escaped keys included, each named in a note.
		{"file:app.db?_txlock=deferred&cache=shared", "file:app.db?cache=shared&" + settings, ".", false, 1},
		{"file:app.db?_journal=DELETE&_journal_mode=OFF&_fk=0&_foreign_keys=no&%5Ftxlock=exclusive", "file:app.db?" + settings, ".", false, 5},
		{"file:app.db?_txlock=immediate", "file:app.db?" + settings, ".", false, 0},
		// A busy timeout may be raised, never lowered.
		{"file:app.db?_busy_timeout=0", "file:app.db?" + settings, ".", false, 1},
		{"file:app.db?_timeout=100&_busy_timeout=4999", "file:app.db?" + settings, ".", false, 2},
		{"file:app.db?_busy_timeout=9000", "file:app.db?_busy_timeout=9000&_foreign_keys=1&_journal_mode=WAL&_txlock=immediate", ".", false, 0},
		{"file:app.db?_timeout=8000&_busy_timeout=6000", "file:app.db?_busy_timeout=8000&_foreign_keys=1&_journal_mode=WAL&_txlock=immediate", ".", false, 0},
		// Not a busy timeout SQLite keeps: as if not given, with a note.
		{"file:app.db?_busy_timeout=soon", "file:app.db?" + settings, ".", false, 1},
		{"file:app.db?_busy_timeout=99999999999", "file:app.db?" + settings, ".", false, 1},
		// Every spelling of the _pragma, which the driver runs after the keys.
		{"file:app.db?_pragma=busy_timeout(0)", "file:app.db?" + settings, ".", false, 1},
		{"file:app.db?_pragma=busy_timeout%3D0", "file:app.db?" + settings, ".", false, 1},
		{"file:app.db?_pragma=busy_timeout=0", "file:app.db?" + settings, ".", false, 1},
		{"file:app.db?_pragma=BUSY_TIMEOUT(0)", "file:app.db?" + settings, ".", false, 1},
		{"file:app.db?_pragma=%20busy_timeout(1)", "file:app.db?" + settings, ".", false, 1},
		{"file:app.db?_pragma=+main.busy_timeout+=+'2'", "file:app.db?" + settings, ".", false, 1},
		{"file:app.db?%5Fpragma=busy_timeout(0)", "file:app.db?" + settings, ".", false, 1},
		{"file:app.db?_busy_timeout=9000&_pragma=busy_timeout(0)", "file:app.db?_busy_timeout=9000&_foreign_keys=1&_journal_mode=WAL&_txlock=immediate", ".", false, 1},
		{"file:app.db?_pragma=busy_timeout(9000)&_pragma=busy_timeout(0)", "file:app.db?_busy_timeout=9000&_foreign_keys=1&_journal_mode=WAL&_txlock=immediate", ".", false, 1},
		{"file:app.db?_pragma=busy_timeout(0)&_pragma=busy_timeout(9000)", "file:app.db?_busy_timeout=9000&_foreign_keys=1&_journal_mode=WAL&_txlock=immediate", ".", false, 1},
		{"file:app.db?_pragma=busy_timeout", "file:app.db?_pragma=busy_timeout&" + settings, ".", false, 0}, // a question, which sets nothing
		{"file:app.db?_pragma=cache_size(-2000)", "file:app.db?_pragma=cache_size(-2000)&" + settings, ".", false, 0},
	}
	for _, c := range cases {
		dsn, file, memory, notes, err := d.dsn(c.url)
		if err != nil {
			t.Fatalf("dsn(%q) error = %v", c.url, err)
		}
		dir := ""
		if file != "" {
			dir = filepath.Dir(file)
		}
		// The folder is the system's: \srv on Windows for /srv.
		if dsn != c.dsn || dir != filepath.FromSlash(c.dir) || memory != c.memory || len(notes) != c.notes {
			t.Errorf("dsn(%q) = %q, %q, %v, %q; want %q, %q, %v and %d notes", c.url, dsn, dir, memory, notes, c.dsn, filepath.FromSlash(c.dir), c.memory, c.notes)
		}
	}
	_, _, _, notes, _ := d.dsn("file:app.db?_busy_timeout=0&_txlock=deferred&_timeout=99999999999&_pragma=busy_timeout(1)")
	if want := []string{
		"DB_URL sets _busy_timeout=0, below Warp's 5000; 5000 is used, since the app's own writers wait on it.",
		"DB_URL sets _txlock=deferred, which Warp sets itself; Warp's immediate is used, since the store relies on it.",
		"DB_URL sets _timeout=99999999999, which is not a busy timeout SQLite keeps; Warp's 5000 is used.",
		"DB_URL sets _pragma=busy_timeout(1), below Warp's 5000; 5000 is used, since the app's own writers wait on it.",
	}; !reflect.DeepEqual(notes, want) {
		t.Errorf("notes %q, want %q", notes, want)
	}
}

// On a soft table DeleteBy and DeleteBefore mark the rows not deleted yet.
func TestSoftDeleteBySQL(t *testing.T) {
	type Visit struct {
		SoftRecord
		UserID int64     `json:"user_id"`
		At     time.Time `json:"at"`
	}
	tb, mistakes := tableOf(reflect.TypeFor[Visit](), "visits")
	if len(mistakes) > 0 {
		t.Fatal(mistakes)
	}
	for _, c := range []struct {
		d          dialect
		by, before string
	}{
		{sqlite{}, `UPDATE "visits" SET "deleted_at" = ? WHERE "user_id" = ? AND "deleted_at" IS NULL`, `UPDATE "visits" SET "deleted_at" = ? WHERE "at" < ? AND "deleted_at" IS NULL`},
		{postgres{}, `UPDATE "visits" SET "deleted_at" = $1 WHERE "user_id" = $2 AND "deleted_at" IS NULL`, `UPDATE "visits" SET "deleted_at" = $1 WHERE "at" < $2 AND "deleted_at" IS NULL`},
		{mysql{}, "UPDATE `visits` SET `deleted_at` = ? WHERE `user_id` = ? AND `deleted_at` IS NULL", "UPDATE `visits` SET `deleted_at` = ? WHERE `at` < ? AND `deleted_at` IS NULL"},
	} {
		if got := tb.deleteBySQL(c.d, tb.col("user_id")); got != c.by {
			t.Errorf("deleteBySQL:\ngot  %s\nwant %s", got, c.by)
		}
		if got := tb.deleteBeforeSQL(c.d, tb.col("at")); got != c.before {
			t.Errorf("deleteBeforeSQL:\ngot  %s\nwant %s", got, c.before)
		}
	}
}

// A delete limited to checked ids names them after the condition's value.
func TestDeleteWhereIDsSQL(t *testing.T) {
	type Visit struct {
		SoftRecord
		Code string `json:"code"`
	}
	type HardVisit struct {
		Record
		Code string `json:"code"`
	}
	soft, _ := tableOf(reflect.TypeFor[Visit](), "visits")
	hard, _ := tableOf(reflect.TypeFor[HardVisit](), "visits")
	if got, want := soft.deleteWhereSQL(postgres{}, soft.col("code"), " = ", 2), `UPDATE "visits" SET "deleted_at" = $1 WHERE "code" = $2 AND "id" IN ($3, $4) AND "deleted_at" IS NULL`; got != want {
		t.Errorf("soft:\ngot  %s\nwant %s", got, want)
	}
	if got, want := hard.deleteWhereSQL(mysql{}, hard.col("code"), " < ", 3), "DELETE FROM `visits` WHERE `code` < ? AND `id` IN (?, ?, ?)"; got != want {
		t.Errorf("hard:\ngot  %s\nwant %s", got, want)
	}
}
