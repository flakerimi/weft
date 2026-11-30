package dbtest

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	neturl "net/url"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestTextCaseAccentsSpacesAndLongTextAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type Word struct {
			data.Record
			Name string `json:"name" warp:"required,unique" data:"sort,search,filter"`
			Body string `json:"body"` // no max, not unique/sort/filter -> LONGTEXT on MySQL, TEXT on SQLite/PG
		}
		_, s := shopAt[Word](t, vars)

		// Long text > 255 characters (1000 chars) round-trips without error.
		longBody := strings.Repeat("0123456789", 100)
		for _, w := range []Word{
			{Name: "apple", Body: longBody},
			{Name: "Apple"},
			{Name: "APPLE"},
			{Name: "Ápple"},
			{Name: "apple "}, // trailing space is distinct (NO PAD)
			{Name: "banana"},
			{Name: "Banana"},
			{Name: "eclair"},
			{Name: "Éclair"},
			{Name: "ñandu"},
			{Name: "Ñu"},
			{Name: `O'Brien"; DROP TABLE words; --`},
		} {
			if err := s.Create(ctx, &w); err != nil {
				t.Fatalf("Create(%q) = %v", w.Name, err)
			}
		}

		// A true duplicate is still refused with 422 on name.
		var we *warp.Error
		if err := s.Create(ctx, &Word{Name: "apple"}); !errors.As(err, &we) || we.Status != 422 || we.Fields["name"] != "This is already taken." {
			t.Fatalf("duplicate Create(apple) = %v", err)
		}
		if err := s.Create(ctx, &Word{Name: "apple "}); !errors.As(err, &we) || we.Status != 422 || we.Fields["name"] != "This is already taken." {
			t.Fatalf("duplicate Create('apple ') = %v", err)
		}

		// Long body round-tripped intact.
		gotApple, ok, err := s.First(ctx, "name", "apple")
		if err != nil || !ok || gotApple.Body != longBody {
			t.Fatalf("First(apple) body len=%d, ok=%v, err=%v", len(gotApple.Body), ok, err)
		}
		// Trailing spaces and case do not collide in First or Filter.
		if _, ok, err := s.First(ctx, "name", "banana  "); err != nil || ok {
			t.Fatalf("First('banana  ') matched: ok=%v, err=%v", ok, err)
		}
		if _, ok, err := s.First(ctx, "name", "BANANA"); err != nil || ok {
			t.Fatalf("First('BANANA') matched: ok=%v, err=%v", ok, err)
		}
		if l, err := s.List(ctx, data.Query{Filter: map[string]string{"name": "BANANA"}}); err != nil || l.Total != 0 {
			t.Fatalf("Filter(name=BANANA) = %d, %v; want 0", l.Total, err)
		}

		// Search q=ñ finds ñandu (and Ñu on PG/MySQL), never Banana.
		l, err := s.List(ctx, data.Query{Q: "ñ", Sort: "id"})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, it := range l.Items {
			names = append(names, it.Name)
		}
		wantTilde := []string{"ñandu", "Ñu"}
		if vars["DB_DRIVER"] == "sqlite" {
			wantTilde = []string{"ñandu"}
		}
		if !reflect.DeepEqual(names, wantTilde) {
			t.Fatalf("List(Q=ñ) = %q, want %q", names, wantTilde)
		}

		// Search q=eclair finds eclair only, never Éclair.
		l, err = s.List(ctx, data.Query{Q: "eclair", Sort: "id"})
		if err != nil {
			t.Fatal(err)
		}
		names = nil
		for _, it := range l.Items {
			names = append(names, it.Name)
		}
		if !reflect.DeepEqual(names, []string{"eclair"}) {
			t.Fatalf("List(Q=eclair) = %q, want [\"eclair\"]", names)
		}

		// Code-point ordering (Sort="name"): ASCII uppercase ('A','B','O')
		// comes before ASCII lowercase ('a','b','e'), which comes before
		// non-ASCII ('Á','É','Ñ','ñ') across SQLite, PostgreSQL (pg_c_utf8)
		// and MySQL (utf8mb4_0900_bin).
		l, err = s.List(ctx, data.Query{Sort: "name", PerPage: 100})
		if err != nil {
			t.Fatal(err)
		}
		names = nil
		for _, it := range l.Items {
			names = append(names, it.Name)
		}
		wantOrder := []string{
			"APPLE",
			"Apple",
			"Banana",
			`O'Brien"; DROP TABLE words; --`,
			"apple",
			"apple ",
			"banana",
			"eclair",
			"Ápple",
			"Éclair",
			"Ñu",
			"ñandu",
		}
		if !reflect.DeepEqual(names, wantOrder) {
			t.Fatalf("Sort=name on %s:\ngot  %q\nwant %q", vars["DB_DRIVER"], names, wantOrder)
		}
	})
}

func TestConcurrentMigrateAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type ItemA struct {
			data.Record
			Name string `json:"name" warp:"unique"`
		}
		type ItemB struct {
			data.SoftRecord
			Code string `json:"code" warp:"unique"`
			Note string `json:"note"`
		}
		const n = 4
		start := make(chan struct{})
		errs := make([]error, n)
		apps := make([]*warp.App, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				app := warp.New(warp.ConfigFrom(vars))
				app.Use(data.Module(), stores{"shop", func(db *data.DB) {
					data.NewStore[ItemA](db, "items_a")
					data.NewStore[ItemB](db, "items_b")
				}})
				<-start
				errs[i] = app.Start(ctx)
				apps[i] = app
			})
		}
		close(start)
		wg.Wait()
		for i, a := range apps {
			if a != nil {
				a.Stop(ctx)
			}
			if errs[i] != nil {
				t.Fatalf("app %d Start = %v", i, errs[i])
			}
		}
	})
}

func TestPostgresRowLockTimeoutIsUnavailable(t *testing.T) {
	vars := pgEnv(t)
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
			if err := db.QueryRow(txCtx, `SELECT "id" FROM "products" WHERE "id" = $1 FOR UPDATE`, p.ID).Scan(&id); err != nil {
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

func TestPostgresTypeMismatchRefusesTimestampWithoutTimeZone(t *testing.T) {
	vars := pgEnv(t)
	rawDB, err := sql.Open("pgx", vars["DB_URL"])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.Exec(`CREATE TABLE "events" ("id" BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY, "created_at" TIMESTAMPTZ NOT NULL DEFAULT NOW(), "updated_at" TIMESTAMPTZ NOT NULL DEFAULT NOW(), "at" TIMESTAMP WITHOUT TIME ZONE NOT NULL DEFAULT NOW())`); err != nil {
		rawDB.Close()
		t.Fatal(err)
	}
	rawDB.Close()

	type Event struct {
		data.Record
		At time.Time `json:"at"`
	}
	app := warp.New(warp.ConfigFrom(vars))
	app.Use(data.Module(), stores{"events", func(db *data.DB) { data.NewStore[Event](db, "events") }})
	err = app.Start(ctx)
	want := `warp: module "data" could not migrate: table events has column at as TIMESTAMP WITHOUT TIME ZONE, and Event.At needs TIMESTAMPTZ; change the field back, or alter the column yourself, since Warp never changes or drops a column.`
	if err == nil || err.Error() != want {
		t.Fatalf("Start = %v\nwant %s", err, want)
	}
}

func TestPostgresWrongPasswordIsRedacted(t *testing.T) {
	vars := pgEnv(t)
	badURL := strings.Replace(vars["DB_URL"], "weft:weft@", "weft:s3cret@", 1)
	u, err := neturl.Parse(vars["DB_URL"])
	if err != nil {
		t.Fatal(err)
	}
	queryPassURL := fmt.Sprintf("postgres://weft@%s%s?password=s3cret&sslmode=disable", u.Host, u.Path)
	kwDSN := fmt.Sprintf("host=%s port=%s user=weft password=s3cret dbname=%s sslmode=disable",
		u.Hostname(), u.Port(), strings.TrimPrefix(u.Path, "/"))
	kwSpacedDSN := fmt.Sprintf("host=%s port=%s user=weft password = s3cret dbname=%s sslmode=disable",
		u.Hostname(), u.Port(), strings.TrimPrefix(u.Path, "/"))
	for _, dsn := range []string{badURL, queryPassURL, kwDSN, kwSpacedDSN} {
		app := warp.New(warp.ConfigFrom(map[string]string{"DB_DRIVER": "postgres", "DB_URL": dsn}))
		app.Use(data.Module(), stores{"products", func(db *data.DB) { data.NewStore[Product](db, "products") }})
		err := app.Start(ctx)
		if err == nil {
			app.Stop(ctx)
			t.Fatalf("Start(%s) with wrong password succeeded", dsn)
		}
		if strings.Contains(err.Error(), "s3cret") || !strings.Contains(err.Error(), "xxxxx") {
			t.Fatalf("Start(%s) error leaked password: %v", dsn, err)
		}
	}
}

func TestReapDeadRunContainers(t *testing.T) {
	if _, err := exec.LookPath("podman"); err != nil {
		t.Skip("podman is not available")
	}
	// Reaping is for the containers dbtest starts with podman, from the image
	// already pulled (--pull=never). A run given WEFT_TEST_PG_DSN, as CI is,
	// starts none and has no image for this test's container.
	if exec.Command("podman", "image", "exists", pgImage).Run() != nil {
		t.Skipf("podman has no %s; pull it to run this test (a run given WEFT_TEST_PG_DSN needs none).", pgImage)
	}
	// Start a dummy container labeled with a non-existent PID (99999991).
	deadName := "weft-test-pg-dead-" + randomHex()
	out, err := exec.Command("podman", "run", "-d",
		"--pull=never",
		"--timeout", "60",
		"--label", "weft-test-run=99999991-deadbeef",
		"--name", deadName,
		pgImage,
		"sleep", "30",
	).CombinedOutput()
	if err != nil {
		t.Fatalf("podman run dummy container: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	t.Cleanup(func() {
		exec.Command("podman", "rm", "-f", "-v", deadName).Run()
	})
	if !containerRunning(deadName) {
		t.Fatalf("expected dummy container %s to be running before reap", deadName)
	}
	reapDeadRunContainers()
	if processDefinitelyDead(99999991) {
		if containerRunning(deadName) {
			t.Fatalf("expected dummy container %s with dead PID to be removed by reapDeadRunContainers", deadName)
		}
	} else {
		if !containerRunning(deadName) {
			t.Fatalf("expected dummy container %s to be preserved when process liveness is unknown", deadName)
		}
	}
	// Ensure our own live containers (if started) were not touched.
	pgMu.Lock()
	livePG := pgContainer
	pgMu.Unlock()
	if livePG != "" && !containerRunning(livePG) {
		t.Fatalf("live container %s was removed by reapDeadRunContainers", livePG)
	}
}
