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
		Body string `json:"body"` // LONGTEXT
	}
	c, _ := shopAt[V1](t, vars)
	c.App.Stop(ctx)

	// Making Body unique requires VARCHAR(255), which must refuse the existing LONGTEXT column.
	type V2 struct {
		data.Record
		Body string `json:"body" warp:"unique"`
	}
	app := warp.New(warp.ConfigFrom(vars))
	app.Use(data.Module(), stores{"products", func(db *data.DB) { data.NewStore[V2](db, "products") }})
	err := app.Start(ctx)
	want := `warp: module "data" could not migrate: table products has column body as LONGTEXT, and V2.Body needs VARCHAR(255); change the field back, or alter the column yourself, since Warp never changes or drops a column.`
	if err == nil || err.Error() != want {
		t.Fatalf("Start = %v\nwant %s", err, want)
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
