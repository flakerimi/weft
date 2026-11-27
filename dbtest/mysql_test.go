package dbtest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/warptest"

	_ "github.com/go-sql-driver/mysql"
)

func mysqlShop[T any](t *testing.T, vars map[string]string) (*warptest.Client, *data.Store[T]) {
	t.Helper()
	var s *data.Store[T]
	c := warptest.New(t, vars, data.Module(), stores{"products", func(db *data.DB) { s = data.NewStore[T](db, "products") }})
	return c, s
}

func TestMySQLStoreCRUDAndTypes(t *testing.T) {
	vars := mysqlEnv(t)
	type Event struct {
		data.Record
		Name  string     `json:"name" warp:"required,unique"`
		Price float64    `json:"price"`
		At    time.Time  `json:"at"`
		Ends  *time.Time `json:"ends"`
		Notes *string    `json:"notes"`
		Blob  []byte     `json:"blob"`
		Live  bool       `json:"live"`
		Small int8       `json:"small"`
		Big   uint64     `json:"big"`
	}
	var s *data.Store[Event]
	var db *data.DB
	warptest.New(t, vars, data.Module(), stores{"events", func(d *data.DB) { db, s = d, data.NewStore[Event](d, "events") }})
	cet := time.FixedZone("CET", 3600)
	cl := &clock{time.Date(2026, 11, 25, 10, 0, 0, 123456000, cet)}
	db.SetClock(cl.Now)

	e := Event{Name: "launch", Price: 19.5, At: time.Date(2026, 12, 1, 9, 0, 0, 1000, cet), Live: true, Small: -5, Big: 1 << 40}
	if err := s.Create(ctx, &e); err != nil {
		t.Fatal(err)
	}
	wantCreated := time.Date(2026, 11, 25, 9, 0, 0, 123456000, time.UTC)
	if e.ID != 1 || !e.CreatedAt.Equal(wantCreated) || !e.UpdatedAt.Equal(wantCreated) {
		t.Fatalf("Create set %+v", e.Record)
	}

	got, err := s.Get(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.At = e.At.UTC()
	e.Blob = []byte{}
	if !reflect.DeepEqual(got, e) {
		t.Fatalf("Get =\n%+v\nwant\n%+v", got, e)
	}

	// First and Count.
	first, ok, err := s.First(ctx, "name", "launch")
	if err != nil || !ok || !reflect.DeepEqual(first, e) {
		t.Fatalf("First = %+v, %v, %v", first, ok, err)
	}
	if n, err := s.Count(ctx); err != nil || n != 1 {
		t.Fatalf("Count = %d, %v", n, err)
	}

	// Update writes only named fields.
	cl.now = cl.now.Add(time.Hour)
	ends, notes := time.Date(2027, 1, 1, 0, 0, 0, 0, cet), "bring cake"
	change := Event{Name: "ignored", Price: 42, Ends: &ends, Notes: &notes, Blob: []byte{0, 1, 2}, Live: false}
	updated, err := s.Update(ctx, e.ID, &change, []string{"price", "ends", "notes", "blob"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "launch" || updated.Price != 42 || !updated.Live || updated.Ends == nil || !updated.Ends.Equal(ends.UTC()) ||
		updated.Notes == nil || *updated.Notes != notes || string(updated.Blob) != "\x00\x01\x02" {
		t.Fatalf("Update = %+v", updated)
	}

	// Update of missing id returns 404.
	if _, err := s.Update(ctx, 999, &change, []string{"price"}); !isNotFound(err) {
		t.Fatalf("Update missing = %v, want 404", err)
	}

	// Unique violation is 422 on name.
	dup := Event{Name: "launch"}
	err = s.Create(ctx, &dup)
	var we *warp.Error
	if !errors.As(err, &we) || we.Status != 422 || we.Fields["name"] != "This is already taken." {
		t.Fatalf("duplicate Create = %#v", err)
	}

	// Delete and 404 after delete.
	if err := s.Delete(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, e.ID); !isNotFound(err) {
		t.Fatalf("Get after Delete = %v", err)
	}
	if err := s.Delete(ctx, e.ID); !isNotFound(err) {
		t.Fatalf("second Delete = %v", err)
	}
}

func TestMySQLListAndWildcards(t *testing.T) {
	vars := mysqlEnv(t)
	_, s := mysqlShop[Item](t, vars)
	makeItems(t, s)

	l := listOf(t, s, data.Query{Q: "item 1", Filter: map[string]string{"status": "live"}, Sort: "-price", Page: 2, PerPage: 2})
	if got := idsOf(l); !reflect.DeepEqual(got, []int64{12}) || l.Total != 3 {
		t.Fatalf("List = %v (total %d), want [12] (3)", got, l.Total)
	}

	// Wildcards in search are taken literally.
	vars2 := mysqlEnv(t)
	_, s2 := mysqlShop[Item](t, vars2)
	for _, name := range []string{"50% off", "500 off", "a_b", "axb", `back\slash`, `backslash`} {
		if err := s2.Create(ctx, &Item{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	for q, want := range map[string][]string{
		"%":   {"50% off"},
		"_":   {"a_b"},
		`\`:   {`back\slash`},
		"OFF": {"50% off", "500 off"},
	} {
		res := listOf(t, s2, data.Query{Q: q, Sort: "id"})
		got := []string{}
		for _, it := range res.Items {
			got = append(got, it.Name)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("q=%q: got %q, want %q", q, got, want)
		}
	}
}

func TestMySQLMigrateAndTx(t *testing.T) {
	vars := mysqlEnv(t)
	type V1 struct {
		data.Record
		Name string `json:"name" warp:"unique"`
	}
	c1, s1 := mysqlShop[V1](t, vars)
	if err := s1.Create(ctx, &V1{Name: "Lamp"}); err != nil {
		t.Fatal(err)
	}
	c1.App.Stop(ctx)

	// Add columns and drop unique rule on name.
	type V2 struct {
		data.Record
		Name  string  `json:"name"`
		Price float64 `json:"price"`
		Code  *string `json:"code" warp:"unique"`
	}
	c2, s2 := mysqlShop[V2](t, vars)
	lamp, err := s2.Get(ctx, 1)
	if err != nil || lamp.Name != "Lamp" || lamp.Price != 0 || lamp.Code != nil {
		t.Fatalf("Get after migrate = %+v, %v", lamp, err)
	}
	// Duplicate Name now allowed because unique index was dropped.
	if err := s2.Create(ctx, &V2{Name: "Lamp", Price: 10}); err != nil {
		t.Fatalf("Create duplicate Name after dropping unique = %v", err)
	}
	// Transaction commit and rollback.
	db := data.For(c2.App)
	_ = db.Tx(ctx, func(ctx context.Context) error {
		if err := s2.Create(ctx, &V2{Name: "RolledBack"}); err != nil {
			return err
		}
		return errors.New("rollback")
	})
	if n, err := s2.Count(ctx); err != nil || n != 2 {
		t.Fatalf("Count after rollback = %d, %v; want 2", n, err)
	}
	c2.App.Stop(ctx)

	// Type mismatch refuses start.
	type Bad struct {
		data.Record
		Name  string `json:"name"`
		Price string `json:"price"`
	}
	app := warp.New(warp.ConfigFrom(vars))
	app.Use(data.Module(), stores{"products", func(db *data.DB) { data.NewStore[Bad](db, "products") }})
	err = app.Start(ctx)
	want := `warp: module "data" could not migrate: table products has column price as DOUBLE, and Bad.Price needs VARCHAR(255); change the field back, or alter the column yourself, since Warp never changes or drops a column.`
	if err == nil || err.Error() != want {
		t.Fatalf("Start on type mismatch = %v\nwant %s", err, want)
	}

	// Pointer over NOT NULL refuses start.
	type PtrOverNotNull struct {
		data.Record
		Name  *string `json:"name"`
		Price float64 `json:"price"`
	}
	app = warp.New(warp.ConfigFrom(vars))
	app.Use(data.Module(), stores{"products", func(db *data.DB) { data.NewStore[PtrOverNotNull](db, "products") }})
	err = app.Start(ctx)
	want = `warp: module "data" could not migrate: table products has column name as NOT NULL, and PtrOverNotNull.Name may be empty (it is a pointer); make the field a plain value, or alter the column yourself.`
	if err == nil || err.Error() != want {
		t.Fatalf("Start on pointer over NOT NULL = %v\nwant %s", err, want)
	}
}

func TestMySQLResourceAndFilterKinds(t *testing.T) {
	vars := mysqlEnv(t)
	var s *data.Store[Priced]
	c := warptest.New(t, vars, data.Module(), resourceModule[Priced]{&s, nil})
	var lamp Priced
	c.Post("/api/products", map[string]any{"name": "Lamp", "price": 10, "sale": 5}).Want(201).JSON(&lamp)
	if lamp.ID != 1 {
		t.Fatalf("created %+v", lamp)
	}
	var updated Priced
	c.Patch("/api/products/1", map[string]any{"sale": 4}).Want(200).JSON(&updated)
	if updated.Price != 10 || updated.Sale != 4 {
		t.Fatalf("updated %+v", updated)
	}
	if e := c.Patch("/api/products/1", map[string]any{"sale": 11}).Want(422).Error(); e.Fields["sale"] == "" {
		t.Fatalf("sale > price = %+v", e)
	}

	type Gauge struct {
		data.Record
		Price float64   `json:"price" data:"filter"`
		Count int       `json:"count" data:"filter"`
		Live  bool      `json:"live" data:"filter"`
		At    time.Time `json:"at" data:"filter"`
		Code  *string   `json:"code" data:"filter"`
	}
	vars2 := mysqlEnv(t)
	_, gs := mysqlShop[Gauge](t, vars2)
	at := time.Date(2026, 11, 25, 9, 30, 0, 0, time.UTC)
	code := "A1"
	for _, g := range []Gauge{{Price: 1.5, Count: 3, Live: true, At: at, Code: &code}, {Price: 2, Count: 4}} {
		if err := gs.Create(ctx, &g); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []struct {
		key, val string
		want     []int64
	}{
		{"price", "1.5", []int64{1}},
		{"count", "4", []int64{2}},
		{"live", "true", []int64{1}},
		{"live", "0", []int64{2}},
		{"at", "2026-11-25T10:30:00+01:00", []int64{1}},
		{"code", "A1", []int64{1}},
	} {
		l, err := gs.List(ctx, data.Query{Filter: map[string]string{q.key: q.val}})
		if err != nil || !reflect.DeepEqual(idsOf(l), q.want) {
			t.Errorf("filter %s=%s: got %v, %v; want %v", q.key, q.val, idsOf(l), err, q.want)
		}
	}
}
