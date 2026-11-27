package dbtest

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	neturl "net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"

	_ "github.com/go-sql-driver/mysql"
)

func TestMySQLRowLockTimeoutIsUnavailable(t *testing.T) {
	vars := mysqlEnv(t)
	c, s := shopAt[Product](t, vars)
	db := data.For(c.App)
	p := Product{Name: "Lamp", Price: 10}
	if err := s.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}

	locked, release := make(chan struct{}), make(chan struct{})
	var holderWg sync.WaitGroup
	holderWg.Go(func() {
		_ = db.Tx(ctx, func(txCtx context.Context) error {
			var id int64
			if err := db.QueryRow(txCtx, "SELECT `id` FROM `products` WHERE `id` = ? FOR UPDATE", p.ID).Scan(&id); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	})
	<-locked
	began := time.Now()
	_, err := s.Update(ctx, p.ID, &Product{Price: 20}, []string{"price"})
	took := time.Since(began)
	close(release)
	holderWg.Wait()

	var we *warp.Error
	if !errors.As(err, &we) || we.Status != 503 || we.Message != "The database is busy; try again in a moment." {
		t.Fatalf("Update under held row lock = %v (after %v), want 503", err, took)
	}
}

func TestMySQLNoBackslashEscapesAndPercentPassword(t *testing.T) {
	vars := mysqlEnv(t)
	// Connect with sql_mode=NO_BACKSLASH_ESCAPES and verify search with %, _, !, \ works.
	dsnWithMode := vars["DB_URL"] + "&sql_mode=%27NO_BACKSLASH_ESCAPES%27"
	_, s := shopAt[Item](t, map[string]string{"DB_DRIVER": "mysql", "DB_URL": dsnWithMode})
	for _, name := range []string{"50% off", "500 off", "a_b", "axb", `back\slash`, "bang!mark"} {
		if err := s.Create(ctx, &Item{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	for q, want := range map[string][]string{
		"%":   {"50% off"},
		"_":   {"a_b"},
		`\`:   {`back\slash`},
		"!":   {"bang!mark"},
		"OFF": {"50% off", "500 off"},
	} {
		l := listOf(t, s, data.Query{Q: q, Sort: "id"})
		var got []string
		for _, it := range l.Items {
			got = append(got, it.Name)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("NO_BACKSLASH_ESCAPES q=%q: got %q, want %q", q, got, want)
		}
	}

	// Verify mysql:// URL with a percent-encoded password authenticates against a user with '@' in the password.
	admin, err := sql.Open("mysql", vars["DB_URL"])
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	var dbName string
	if err := admin.QueryRow("SELECT DATABASE()").Scan(&dbName); err != nil {
		t.Fatal(err)
	}
	uName := "weft_" + randomHex()
	if _, err := admin.Exec(fmt.Sprintf("CREATE USER '%s'@'%%' IDENTIFIED BY 'p@ss:1'", uName)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		adm, err := sql.Open("mysql", vars["DB_URL"])
		if err == nil {
			adm.Exec(fmt.Sprintf("DROP USER IF EXISTS '%s'@'%%'", uName))
			adm.Close()
		}
	})
	if _, err := admin.Exec(fmt.Sprintf("GRANT ALL PRIVILEGES ON `%s`.* TO '%s'@'%%'", dbName, uName)); err != nil {
		t.Fatal(err)
	}
	// Extract host:port from vars["DB_URL"].
	hostPort := "127.0.0.1:3306"
	if _, after, ok := strings.Cut(vars["DB_URL"], "@tcp("); ok {
		hostPort, _, _ = strings.Cut(after, ")")
	} else if u, err := neturl.Parse(vars["DB_URL"]); err == nil && u.Host != "" {
		hostPort = u.Host
	}
	mysqlURL := fmt.Sprintf("mysql://%s:p%%40ss%%3A1@%s/%s", uName, hostPort, dbName)
	_, s2 := shopAt[Item](t, map[string]string{"DB_DRIVER": "mysql", "DB_URL": mysqlURL})
	if n, err := s2.Count(ctx); err != nil || n != 6 {
		t.Fatalf("Count via mysql:// URL with percent-encoded password = %d, %v; want 6", n, err)
	}
}

func TestMySQLVarcharVsLongtextMismatch(t *testing.T) {
	vars := mysqlEnv(t)
	type V1 struct {
		data.Record
		Body  string  `json:"body"` // LONGTEXT
		Title string  `json:"title" warp:"max=120"`
		Note  *string `json:"note"`
	}
	c, s1 := shopAt[V1](t, vars)
	if err := s1.Create(ctx, &V1{Body: "beta", Title: "two"}); err != nil {
		t.Fatal(err)
	}
	if err := s1.Create(ctx, &V1{Body: "alpha", Title: "one"}); err != nil {
		t.Fatal(err)
	}
	c.App.Stop(ctx)

	// Adding sort or filter to an existing LONGTEXT column (or removing sort/filter
	// from an existing VARCHAR(255) column) starts cleanly on MySQL.
	type V1Sorted struct {
		data.Record
		Body  string  `json:"body" data:"sort,filter"`
		Title string  `json:"title" data:"sort,filter"`
		Note  *string `json:"note" data:"sort,filter"`
	}
	cSorted, sSorted := shopAt[V1Sorted](t, vars)
	l, err := sSorted.List(ctx, data.Query{Sort: "body"})
	if err != nil || len(l.Items) != 2 || l.Items[0].Body != "alpha" || l.Items[1].Body != "beta" {
		t.Fatalf("sorted LONGTEXT = %+v, %v", l.Items, err)
	}
	cSorted.App.Stop(ctx)

	// Making an existing LONGTEXT column unique is refused with the ALTER TABLE statement.
	type V2 struct {
		data.Record
		Body string `json:"body" warp:"unique"`
	}
	app := warp.New(warp.ConfigFrom(vars))
	app.Use(data.Module(), stores{"products", func(db *data.DB) { data.NewStore[V2](db, "products") }})
	err = app.Start(ctx)
	want := "warp: module \"data\" could not migrate: table products has column body as LONGTEXT, and V2.Body is unique, which MySQL indexes on VARCHAR(255); shorten any value over 255 characters and run ALTER TABLE `products` MODIFY `body` VARCHAR(255) COLLATE utf8mb4_0900_bin NOT NULL DEFAULT ''; or remove unique."
	if err == nil || err.Error() != want {
		t.Fatalf("Start = %v\nwant %s", err, want)
	}

	// An existing column of an unrelated type (VARCHAR(100)) is still refused as a type mismatch.
	rawDB, err := sql.Open("mysql", vars["DB_URL"])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.Exec("CREATE TABLE `widgets` (`id` BIGINT AUTO_INCREMENT PRIMARY KEY, `created_at` DATETIME(6) NOT NULL DEFAULT '0001-01-01 00:00:00.000000', `updated_at` DATETIME(6) NOT NULL DEFAULT '0001-01-01 00:00:00.000000', `code` VARCHAR(100) COLLATE utf8mb4_0900_bin NOT NULL DEFAULT '') DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin"); err != nil {
		rawDB.Close()
		t.Fatal(err)
	}
	rawDB.Close()
	type Widget struct {
		data.Record
		Code string `json:"code" warp:"unique"`
	}
	appW := warp.New(warp.ConfigFrom(vars))
	appW.Use(data.Module(), stores{"widgets", func(db *data.DB) { data.NewStore[Widget](db, "widgets") }})
	err = appW.Start(ctx)
	wantW := `warp: module "data" could not migrate: table widgets has column code as VARCHAR(100), and Widget.Code needs VARCHAR(255); change the field back, or alter the column yourself, since Warp never changes or drops a column.`
	if err == nil || err.Error() != wantW {
		t.Fatalf("Start Widget = %v\nwant %s", err, wantW)
	}
}

func TestMySQLRefusesNonBinaryTextCollation(t *testing.T) {
	vars := mysqlEnv(t)
	rawDB, err := sql.Open("mysql", vars["DB_URL"])
	if err != nil {
		t.Fatal(err)
	}
	// Create the table in MySQL's default accent- and case-insensitive collation (utf8mb4_0900_ai_ci).
	if _, err := rawDB.Exec("CREATE TABLE `products` (`id` BIGINT AUTO_INCREMENT PRIMARY KEY, `created_at` DATETIME(6) NOT NULL DEFAULT '0001-01-01 00:00:00.000000', `updated_at` DATETIME(6) NOT NULL DEFAULT '0001-01-01 00:00:00.000000', `name` VARCHAR(255) NOT NULL DEFAULT '', `price` DOUBLE NOT NULL DEFAULT 0, `status` VARCHAR(255) NOT NULL DEFAULT '') DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci"); err != nil {
		rawDB.Close()
		t.Fatal(err)
	}
	rawDB.Close()

	app := warp.New(warp.ConfigFrom(vars))
	app.Use(data.Module(), stores{"products", func(db *data.DB) { data.NewStore[Product](db, "products") }})
	err = app.Start(ctx)
	want := "warp: module \"data\" could not migrate: table products has column name with collation utf8mb4_0900_ai_ci, and Warp needs utf8mb4_0900_bin; run ALTER TABLE `products` CONVERT TO CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_bin; before starting."
	if err == nil || err.Error() != want {
		t.Fatalf("Start = %v\nwant %s", err, want)
	}

	// Running the named ALTER TABLE lets the app start and enforce binary collation.
	rawDB, err = sql.Open("mysql", vars["DB_URL"])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.Exec("ALTER TABLE `products` CONVERT TO CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_bin"); err != nil {
		rawDB.Close()
		t.Fatal(err)
	}
	rawDB.Close()
	_, s := shopAt[Product](t, vars)
	if err := s.Create(ctx, &Product{Name: "apple"}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.First(ctx, "name", "APPLE"); err != nil || ok {
		t.Fatalf("First(APPLE) after CONVERT = %v, %v; want false", ok, err)
	}
}

func TestMySQLWrongPasswordIsRedacted(t *testing.T) {
	vars := mysqlEnv(t)
	badDSN := strings.Replace(vars["DB_URL"], "root:weft@", "root:s3cret@", 1)
	for _, url := range []string{
		badDSN,
		"mysql://root:s3cret@127.0.0.1:1/weft",
	} {
		app := warp.New(warp.ConfigFrom(map[string]string{"DB_DRIVER": "mysql", "DB_URL": url}))
		app.Use(data.Module(), stores{"products", func(db *data.DB) { data.NewStore[Product](db, "products") }})
		err := app.Start(ctx)
		if err == nil {
			app.Stop(ctx)
			t.Fatalf("Start(%s) with wrong password succeeded", url)
		}
		if strings.Contains(err.Error(), "s3cret") || !strings.Contains(err.Error(), "root:xxxxx@") {
			t.Fatalf("Start(%s) error leaked password: %v", url, err)
		}
	}
}
