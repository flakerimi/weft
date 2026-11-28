package dbtest

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/warptest"
)

type RelCategory struct {
	data.SoftRecord
	Code  string `json:"code" data:"search"`
	Label string `json:"label" warp:"required,unique" data:"title,sort,search"`
}

type RelBrand struct {
	data.Record
	Name string `json:"name" warp:"required,unique" data:"sort,search"`
}

type RelProduct struct {
	data.Record
	Name       string    `json:"name" warp:"required,unique" data:"sort,search"`
	CategoryID int64     `json:"category_id" warp:"required" data:"sort,filter,belongs_to=categories"`
	Category   *data.Ref `json:"category,omitempty" warp:"readonly"`
	BrandID    *int64    `json:"brand_id" data:"sort,filter,belongs_to=brands"`
	Brand      *data.Ref `json:"brand,omitempty" warp:"readonly"`
}

func TestAllAndBelongsToAllEngines(t *testing.T) {
	engines := []struct {
		name string
		vars func(t *testing.T) map[string]string
	}{
		{"sqlite", func(t *testing.T) map[string]string { return env(dbFile(t)) }},
		{"postgres", pgEnv},
		{"mysql", mysqlEnv},
	}
	for _, eng := range engines {
		t.Run(eng.name, func(t *testing.T) {
			vars := eng.vars(t)
			var cats *data.Store[RelCategory]
			var brands *data.Store[RelBrand]
			var prods *data.Store[RelProduct]
			c := warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
				db := data.For(app)
				// Register child store before parent store to prove migration orders parents first.
				prods = data.NewStore[RelProduct](db, "products")
				cats = data.NewStore[RelCategory](db, "categories")
				brands = data.NewStore[RelBrand](db, "brands")
				data.Resource(app, "/categories", cats, data.PerAction(func(action string) []warp.RouteOption {
					return []warp.RouteOption{warp.Permission("categories:" + action)}
				}))
				data.Resource(app, "/brands", brands)
				data.Resource(app, "/products", prods)
			}})

			// Verify /categories/all route exists and gets "list" permission ("categories:list" from our PerAction).
			var allPerm string
			for _, r := range c.App.Routes() {
				if r.Path == "/api/categories/all" {
					allPerm = r.Permission
				}
			}
			if allPerm != "categories:list" {
				t.Fatalf("/api/categories/all permission = %q, want categories:list", allPerm)
			}

			// Create categories and brands.
			var lighting, furniture RelCategory
			c.Post("/api/categories", map[string]any{"code": "LGT", "label": "Lighting"}).Want(201).JSON(&lighting)
			c.Post("/api/categories", map[string]any{"code": "FRN", "label": "Furniture"}).Want(201).JSON(&furniture)

			var acme RelBrand
			c.Post("/api/brands", map[string]any{"name": "Acme"}).Want(201).JSON(&acme)

			// GET /api/categories/all uses data:"title" (Label), ordered by title ASC, id ASC.
			var catRefs []data.Ref
			c.Get("/api/categories/all").Want(200).JSON(&catRefs)
			wantRefs := []data.Ref{
				{ID: furniture.ID, Name: "Furniture"},
				{ID: lighting.ID, Name: "Lighting"},
			}
			if !reflect.DeepEqual(catRefs, wantRefs) {
				t.Fatalf("GET /api/categories/all = %+v, want %+v", catRefs, wantRefs)
			}
			// ?q= filters /all case-insensitively across search/title fields.
			c.Get("/api/categories/all?q=lgt").Want(200).JSON(&catRefs)
			if !reflect.DeepEqual(catRefs, []data.Ref{{ID: lighting.ID, Name: "Lighting"}}) {
				t.Fatalf("GET /api/categories/all?q=lgt = %+v", catRefs)
			}

			// Create a product with belongs_to CategoryID and nullable BrandID.
			var lamp RelProduct
			c.Post("/api/products", map[string]any{
				"name":        "Desk Lamp",
				"category_id": lighting.ID,
				"brand_id":    acme.ID,
			}).Want(201).JSON(&lamp)
			if lamp.Category == nil || *lamp.Category != (data.Ref{ID: lighting.ID, Name: "Lighting"}) {
				t.Fatalf("Create Category ref = %+v", lamp.Category)
			}
			if lamp.Brand == nil || *lamp.Brand != (data.Ref{ID: acme.ID, Name: "Acme"}) {
				t.Fatalf("Create Brand ref = %+v", lamp.Brand)
			}

			// Create a product with nil BrandID.
			var chair RelProduct
			c.Post("/api/products", map[string]any{
				"name":        "Oak Chair",
				"category_id": furniture.ID,
			}).Want(201).JSON(&chair)
			if chair.Category == nil || chair.Category.Name != "Furniture" || chair.Brand != nil {
				t.Fatalf("Create chair refs = %+v, %+v", chair.Category, chair.Brand)
			}

			// Get, First, List, Update all populate Category and Brand.
			got, err := prods.Get(ctx, lamp.ID)
			if err != nil || got.Category == nil || got.Category.Name != "Lighting" || got.Brand == nil || got.Brand.Name != "Acme" {
				t.Fatalf("Get = %+v, %v", got, err)
			}
			first, ok, err := prods.First(ctx, "name", "Desk Lamp")
			if err != nil || !ok || first.Category == nil || first.Category.Name != "Lighting" {
				t.Fatalf("First = %+v, %v, %v", first, ok, err)
			}
			var list data.List[RelProduct]
			c.Get("/api/products?sort=id").Want(200).JSON(&list)
			if len(list.Items) != 2 || list.Items[0].Category == nil || list.Items[0].Category.Name != "Lighting" || list.Items[1].Category == nil || list.Items[1].Category.Name != "Furniture" {
				t.Fatalf("List items = %+v", list.Items)
			}

			// PATCH category_id updates Category ref.
			var patched RelProduct
			c.Patch(fmt.Sprintf("/api/products/%d", lamp.ID), map[string]any{"category_id": furniture.ID, "brand_id": nil}).Want(200).JSON(&patched)
			if patched.Category == nil || patched.Category.Name != "Furniture" || patched.Brand != nil {
				t.Fatalf("PATCH refs = %+v, %+v", patched.Category, patched.Brand)
			}

			// Missing parent id on Create or Update -> 422 on category_id / brand_id.
			if e := c.Post("/api/products", map[string]any{"name": "Stool", "category_id": 999}).Want(422).Error(); e.Fields["category_id"] != "No category has id 999." {
				t.Fatalf("Create with missing category_id: %+v (fields=%v)", e, e.Fields)
			}
			if e := c.Patch(fmt.Sprintf("/api/products/%d", lamp.ID), map[string]any{"brand_id": 888}).Want(422).Error(); e.Fields["brand_id"] != "No brand has id 888." {
				t.Fatalf("Patch with missing brand_id: %+v", e)
			}

			// Deleting a category that still has 2 products refuses with 409.
			if e := c.Delete(fmt.Sprintf("/api/categories/%d", furniture.ID)).Want(http.StatusConflict).Error(); e.Message != "This category still has 2 products; delete or move them first." {
				t.Fatalf("Delete category with 2 products: %+v", e)
			}
			// Move lamp back to lighting, so furniture has 1 product.
			c.Patch(fmt.Sprintf("/api/products/%d", lamp.ID), map[string]any{"category_id": lighting.ID}).Want(200)
			if e := c.Delete(fmt.Sprintf("/api/categories/%d", furniture.ID)).Want(http.StatusConflict).Error(); e.Message != "This category still has 1 product; delete or move it first." {
				t.Fatalf("Delete category with 1 product: %+v", e)
			}
			// Delete chair, then deleting furniture succeeds!
			c.Delete(fmt.Sprintf("/api/products/%d", chair.ID)).Want(204)
			c.Delete(fmt.Sprintf("/api/categories/%d", furniture.ID)).Want(204)

			// Furniture is now soft-deleted; linking a new product to furniture.ID refuses with 422!
			if e := c.Post("/api/products", map[string]any{"name": "Table", "category_id": furniture.ID}).Want(422).Error(); e.Fields["category_id"] != fmt.Sprintf("No category has id %d.", furniture.ID) {
				t.Fatalf("Create pointing to soft-deleted category: %+v", e)
			}

			// The database schema itself enforces REFERENCES ... ON DELETE RESTRICT:
			// a raw SQL DELETE of a referenced parent (lighting) or a raw SQL INSERT
			// with a non-existent category_id is refused by the database engine.
			db := data.For(c.App)
			delParentSQL := `DELETE FROM "categories" WHERE "id" = ?`
			badChildSQL := `INSERT INTO "products" ("name", "category_id") VALUES ('Orphan', 999999)`
			switch eng.name {
			case "postgres":
				delParentSQL = `DELETE FROM "categories" WHERE "id" = $1`
			case "mysql":
				delParentSQL = "DELETE FROM `categories` WHERE `id` = ?"
				badChildSQL = "INSERT INTO `products` (`name`, `category_id`) VALUES ('Orphan', 999999)"
			}
			if _, err := db.Exec(ctx, delParentSQL, lighting.ID); err == nil {
				t.Fatalf("raw SQL DELETE of referenced parent succeeded; want ON DELETE RESTRICT foreign key error")
			}
			if _, err := db.Exec(ctx, badChildSQL); err == nil {
				t.Fatalf("raw SQL INSERT of child with missing parent id succeeded; want foreign key error")
			}
		})
	}
}

func TestAllCap500(t *testing.T) {
	var brands *data.Store[RelBrand]
	c := warptest.New(t, env(dbFile(t)), data.Module(), moduleFunc{"brands", func(app *warp.App) {
		brands = data.NewStore[RelBrand](data.For(app), "brands")
		data.Resource(app, "/brands", brands)
	}})
	for i := 1; i <= 500; i++ {
		b := RelBrand{Name: fmt.Sprintf("Brand %03d", i)}
		if err := brands.Create(ctx, &b); err != nil {
			t.Fatal(err)
		}
	}
	var refs []data.Ref
	c.Get("/api/brands/all").Want(200).JSON(&refs)
	if len(refs) != 500 {
		t.Fatalf("len(refs) = %d, want 500", len(refs))
	}
	// Add 501st record: /all without ?q= answers 422.
	extra := RelBrand{Name: "Unique501"}
	if err := brands.Create(ctx, &extra); err != nil {
		t.Fatal(err)
	}
	if e := c.Get("/api/brands/all").Want(422).Error(); e.Message != "This list has more than 500 records; search it with ?q= instead." {
		t.Fatalf("501 records /all: %+v", e)
	}
	// With ?q=Unique501 it narrows below 500 and succeeds.
	c.Get("/api/brands/all?q=Unique501").Want(200).JSON(&refs)
	if len(refs) != 1 || refs[0].Name != "Unique501" {
		t.Fatalf("/all?q=Unique501 = %+v", refs)
	}
}

var (
	countDriverOnce sync.Once
	queryCounter    atomic.Int64
)

type countingDriver struct {
	base driver.Driver
}

func (d *countingDriver) Open(name string) (driver.Conn, error) {
	c, err := d.base.Open(name)
	if err != nil {
		return nil, err
	}
	return &countingConn{Conn: c}, nil
}

type countingConn struct {
	driver.Conn
}

func (c *countingConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	queryCounter.Add(1)
	if qc, ok := c.Conn.(driver.QueryerContext); ok {
		return qc.QueryContext(ctx, query, args)
	}
	return nil, errors.New("base conn does not implement QueryerContext")
}

func (c *countingConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if ec, ok := c.Conn.(driver.ExecerContext); ok {
		return ec.ExecContext(ctx, query, args)
	}
	return nil, errors.New("base conn does not implement ExecerContext")
}

func (c *countingConn) Prepare(query string) (driver.Stmt, error) {
	queryCounter.Add(1)
	return c.Conn.Prepare(query)
}

func registerCountingSQLite(t *testing.T) {
	t.Helper()
	countDriverOnce.Do(func() {
		db, err := sql.Open("sqlite", ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		base := db.Driver()
		db.Close()
		sql.Register("sqlite-counting", &countingDriver{base: base})
	})
}

func TestBelongsToListBatchesQueries(t *testing.T) {
	registerCountingSQLite(t)
	var cats *data.Store[RelCategory]
	var brands *data.Store[RelBrand]
	var prods *data.Store[RelProduct]
	app := warp.New(warp.ConfigFrom(map[string]string{
		"DB_DRIVER": "sqlite",
		"DB_URL":    "file:" + dbFile(t),
	}))
	app.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
		db := data.For(app)
		cats = data.NewStore[RelCategory](db, "categories")
		brands = data.NewStore[RelBrand](db, "brands")
		prods = data.NewStore[RelProduct](db, "products")
	}})
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Stop(ctx)

	// Swap the underlying pool to sqlite-counting on the same database file, or count via a query hook.
	for i := 1; i <= 5; i++ {
		cat := RelCategory{Code: fmt.Sprintf("C%d", i), Label: fmt.Sprintf("Cat %d", i)}
		if err := cats.Create(ctx, &cat); err != nil {
			t.Fatal(err)
		}
		brand := RelBrand{Name: fmt.Sprintf("Brand %d", i)}
		if err := brands.Create(ctx, &brand); err != nil {
			t.Fatal(err)
		}
		for j := 1; j <= 4; j++ {
			bid := brand.ID
			p := RelProduct{
				Name:       fmt.Sprintf("Prod %d-%d", i, j),
				CategoryID: cat.ID,
				BrandID:    &bid,
			}
			if err := prods.Create(ctx, &p); err != nil {
				t.Fatal(err)
			}
		}
	}

	var queries []string
	data.SetQueryHook(data.For(app), func(q string) {
		queries = append(queries, q)
	})
	defer data.SetQueryHook(data.For(app), nil)

	l, err := prods.List(ctx, data.Query{PerPage: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Items) != 20 {
		t.Fatalf("len(Items) = %d, want 20", len(l.Items))
	}
	for _, item := range l.Items {
		if item.Category == nil || item.Brand == nil {
			t.Fatalf("item missing refs: %+v", item)
		}
	}
	// 1 count query + 1 rows query + 1 batched categories query + 1 batched brands query = 4 queries total!
	if len(queries) != 4 {
		t.Fatalf("List of 20 items with 2 belongs_to relations ran %d queries, want 4:\n%v", len(queries), queries)
	}
}

func TestBelongsToDeleteAndChildCreateDoNotRace(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		var cats *data.Store[RelCategory]
		var brands *data.Store[RelBrand]
		var prods *data.Store[RelProduct]
		c := warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db := data.For(app)
			cats = data.NewStore[RelCategory](db, "categories")
			brands = data.NewStore[RelBrand](db, "brands")
			prods = data.NewStore[RelProduct](db, "products")
			data.Resource(app, "/categories", cats)
			data.Resource(app, "/brands", brands)
			data.Resource(app, "/products", prods)
		}})
		for i := range 20 {
			var cat RelCategory
			c.Post("/api/categories", map[string]any{"code": fmt.Sprintf("R%d", i), "label": fmt.Sprintf("Race %d", i)}).Want(201).JSON(&cat)
			delPath := fmt.Sprintf("/api/categories/%d", cat.ID)
			var delStatus, createStatus int
			start := make(chan struct{})
			var wg sync.WaitGroup
			wg.Go(func() {
				<-start
				delStatus = c.Delete(delPath).Status
			})
			wg.Go(func() {
				<-start
				createStatus = c.Post("/api/products", map[string]any{
					"name":        fmt.Sprintf("Prod %d", i),
					"category_id": cat.ID,
				}).Status
			})
			close(start)
			wg.Wait()
			// Either Delete ran first (204) and Create saw the soft-deleted parent (422),
			// or Create ran first (201) and Delete saw 1 active child (409). Never 204 + 201!
			pair := [2]int{delStatus, createStatus}
			if pair != [2]int{204, 422} && pair != [2]int{409, 201} {
				t.Fatalf("iter %d: delete=%d create=%d; want (204,422) or (409,201)", i, delStatus, createStatus)
			}
		}
	})
}

func TestBelongsToDeleteInCallerTxSeesCommittedChild(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		var cats *data.Store[RelCategory]
		var prods *data.Store[RelProduct]
		c := warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db := data.For(app)
			cats = data.NewStore[RelCategory](db, "categories")
			data.NewStore[RelBrand](db, "brands")
			prods = data.NewStore[RelProduct](db, "products")
		}})
		db := data.For(c.App)

		for i, firstRead := range []struct {
			name string
			read func(txCtx context.Context, catID int64) error
		}{
			{"Get parent", func(txCtx context.Context, catID int64) error {
				_, err := cats.Get(txCtx, catID)
				return err
			}},
			{"List products", func(txCtx context.Context, _ int64) error {
				_, err := prods.List(txCtx, data.Query{})
				return err
			}},
			{"Count products", func(txCtx context.Context, _ int64) error {
				_, err := prods.Count(txCtx)
				return err
			}},
		} {
			t.Run(firstRead.name, func(t *testing.T) {
				cat := RelCategory{Code: fmt.Sprintf("SNAP%d", i), Label: fmt.Sprintf("Snapshot %d", i)}
				if err := cats.Create(ctx, &cat); err != nil {
					t.Fatal(err)
				}
				err := db.Tx(ctx, func(txCtx context.Context) error {
					if err := firstRead.read(txCtx, cat.ID); err != nil {
						return err
					}
					if vars["DB_DRIVER"] == "sqlite" {
						// On SQLite, db.Tx holds BEGIN IMMEDIATE, so an outside Create
						// waits out the busy timeout (503); create inside txCtx on SQLite
						// and outside txCtx on PostgreSQL and MySQL (testing snapshot isolation).
						p := RelProduct{Name: fmt.Sprintf("Child %d", i), CategoryID: cat.ID}
						if err := prods.Create(txCtx, &p); err != nil {
							return err
						}
					} else {
						p := RelProduct{Name: fmt.Sprintf("Child %d", i), CategoryID: cat.ID}
						if err := prods.Create(ctx, &p); err != nil {
							return err
						}
					}
					return cats.Delete(txCtx, cat.ID)
				})
				var we *warp.Error
				if !errors.As(err, &we) || we.Status != http.StatusConflict || we.Message != "This category still has 1 product; delete or move it first." {
					t.Fatalf("cats.Delete after committed child = %v, want 409 Conflict", err)
				}
				if _, err := cats.Get(ctx, cat.ID); err != nil {
					t.Fatalf("parent category was deleted despite active child: %v", err)
				}
			})
		}
	})
}

func TestMigrateAddsBelongsToForeignKeyAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type Cat struct {
			data.Record
			Name string `json:"name"`
		}
		type V1 struct {
			data.Record
			Name string `json:"name"`
		}
		c1 := warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db := data.For(app)
			data.NewStore[Cat](db, "categories")
			data.NewStore[V1](db, "products")
		}})
		c1.App.Stop(ctx)

		// V2 adds a nullable belongs_to column to an existing table.
		type V2 struct {
			data.Record
			Name       string `json:"name"`
			CategoryID *int64 `json:"category_id" data:"belongs_to=categories"`
		}
		var cats *data.Store[Cat]
		var prods *data.Store[V2]
		c2 := warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db := data.For(app)
			cats = data.NewStore[Cat](db, "categories")
			prods = data.NewStore[V2](db, "products")
		}})
		cat := Cat{Name: "Lighting"}
		if err := cats.Create(ctx, &cat); err != nil {
			t.Fatal(err)
		}
		p := V2{Name: "Lamp", CategoryID: &cat.ID}
		if err := prods.Create(ctx, &p); err != nil {
			t.Fatal(err)
		}
		// Raw SQL DELETE of the referenced parent is refused by the added FOREIGN KEY constraint.
		delSQL := `DELETE FROM "categories" WHERE "id" = ?`
		switch vars["DB_DRIVER"] {
		case "postgres":
			delSQL = `DELETE FROM "categories" WHERE "id" = $1`
		case "mysql":
			delSQL = "DELETE FROM `categories` WHERE `id` = ?"
		}
		if _, err := data.For(c2.App).Exec(ctx, delSQL, cat.ID); err == nil {
			t.Fatalf("raw SQL DELETE of parent after ALTER TABLE ADD COLUMN succeeded; want ON DELETE RESTRICT foreign key error")
		}
		c2.App.Stop(ctx)

		// Adding a non-null belongs_to column to an existing table that already has rows is refused in one sentence.
		type V3 struct {
			data.Record
			Name       string `json:"name"`
			CategoryID *int64 `json:"category_id" data:"belongs_to=categories"`
			BrandID    int64  `json:"brand_id" data:"belongs_to=categories"`
		}
		app3 := warp.New(warp.ConfigFrom(vars))
		app3.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db := data.For(app)
			data.NewStore[Cat](db, "categories")
			data.NewStore[V3](db, "products")
		}})
		err := app3.Start(ctx)
		want := `warp: module "data" could not migrate: table products has rows and gains belongs_to column brand_id, which is NOT NULL with no target id for the existing rows; make V3.BrandID a pointer (*int64), or add the column and fill it in yourself before starting.`
		if err == nil || err.Error() != want {
			t.Fatalf("Start V3 = %v\nwant %s", err, want)
		}
	})
}
