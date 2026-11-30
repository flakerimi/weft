package dbtest

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/flakerimi/weft/internal/datahook"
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
	datahook.SetQuery(data.For(app), func(q string) {
		queries = append(queries, q)
	})
	defer datahook.SetQuery(data.For(app), nil)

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
		want := `warp: module "data" could not migrate: table products has rows and gains belongs_to column brand_id, which is NOT NULL with no target id for the existing rows; make V3.BrandID a pointer (*int64), or start once with it a plain int64 not tagged belongs_to, fill it in, then tag it and add the step data.AddForeignKey("products", "brand_id") to the db.Migrate of module shop, after its migrations, since every module's migrations run as one list in the order app/modules.go lists them, as in db.Migrate(data.Migration{Name: "products_brand_id_fkey", Steps: []data.Step{data.AddForeignKey("products", "brand_id")}}).`
		if err == nil || err.Error() != want {
			t.Fatalf("Start V3 = %v\nwant %s", err, want)
		}
	})
}

// S1: Tagging an existing plain scalar column with belongs_to=<table>.
//   - On PostgreSQL and MySQL: refuses in one sentence with the dangling count
//     and the SELECT query when existing rows break the constraint, and adds the
//     FOREIGN KEY constraint when existing rows are valid.
//   - On SQLite: refuses in one sentence printing the data.AddForeignKey step
//     to add, since SQLite cannot add a foreign key with ALTER TABLE.
func TestMigrateExistingColumnGainsBelongsToAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type FBrand struct {
			data.Record
			Name string `json:"name"`
		}
		type V1Plain struct {
			data.Record
			Name    string `json:"name"`
			BrandID int64  `json:"brand_id"`
		}
		var brands1 *data.Store[FBrand]
		var prods1 *data.Store[V1Plain]
		c1 := warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db := data.For(app)
			brands1 = data.NewStore[FBrand](db, "fbrands")
			prods1 = data.NewStore[V1Plain](db, "products")
		}})
		acme := FBrand{Name: "Acme"}
		if err := brands1.Create(ctx, &acme); err != nil {
			t.Fatal(err)
		}
		dangling := V1Plain{Name: "Orphan", BrandID: 77}
		if err := prods1.Create(ctx, &dangling); err != nil {
			t.Fatal(err)
		}
		c1.App.Stop(ctx)

		type V2BelongsTo struct {
			data.Record
			Name    string `json:"name"`
			BrandID int64  `json:"brand_id" data:"belongs_to=fbrands"`
		}
		// 1. With a dangling row (BrandID=77), startup refuses on all three engines!
		appDangling := warp.New(warp.ConfigFrom(vars))
		appDangling.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db := data.For(app)
			data.NewStore[FBrand](db, "fbrands")
			data.NewStore[V2BelongsTo](db, "products")
		}})
		err := appDangling.Start(ctx)
		if vars["DB_DRIVER"] == "sqlite" {
			want := `warp: module "data" could not migrate: table products already has column brand_id without a foreign key to fbrands, which SQLite cannot add with ALTER TABLE; add the step data.AddForeignKey("products", "brand_id") to the db.Migrate of module shop, after its migrations, since every module's migrations run as one list in the order app/modules.go lists them, as in db.Migrate(data.Migration{Name: "products_brand_id_fkey", Steps: []data.Step{data.AddForeignKey("products", "brand_id")}}), and start again.`
			if err == nil || err.Error() != want {
				t.Fatalf("sqlite Start with existing column gaining belongs_to = %v\nwant %s", err, want)
			}
			return
		}
		q := `"products"`
		fb := `"fbrands"`
		col := `"brand_id"`
		id := `"id"`
		if vars["DB_DRIVER"] == "mysql" {
			q, fb, col, id = "`products`", "`fbrands`", "`brand_id`", "`id`"
		}
		wantDangling := fmt.Sprintf(
			`warp: module "data" could not migrate: table products has 1 row whose brand_id has no record in fbrands, so V2BelongsTo.BrandID cannot belong_to fbrands; fix or delete the row (SELECT %s FROM %s WHERE %s IS NOT NULL AND %s NOT IN (SELECT %s FROM %s)) before starting.`,
			id, q, col, col, id, fb,
		)
		if err == nil || err.Error() != wantDangling {
			t.Fatalf("%s Start with dangling row = %v\nwant %s", vars["DB_DRIVER"], err, wantDangling)
		}

		// 2. Fix the dangling row in V1 so it points to acme.ID, then start V2 on PG and MySQL:
		// startup adds the FOREIGN KEY constraint, and a raw SQL DELETE of acme or raw SQL INSERT
		// with a dangling brand_id is now refused by the database engine!
		cFix := warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db := data.For(app)
			brands1 = data.NewStore[FBrand](db, "fbrands")
			prods1 = data.NewStore[V1Plain](db, "products")
		}})
		if _, err := prods1.Update(ctx, dangling.ID, &V1Plain{BrandID: acme.ID}, []string{"brand_id"}); err != nil {
			t.Fatal(err)
		}
		cFix.App.Stop(ctx)

		c2 := warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db := data.For(app)
			data.NewStore[FBrand](db, "fbrands")
			data.NewStore[V2BelongsTo](db, "products")
		}})
		db2 := data.For(c2.App)
		delSQL := fmt.Sprintf("DELETE FROM %s WHERE %s = %d", fb, id, acme.ID)
		if _, err := db2.Exec(ctx, delSQL); err == nil {
			t.Fatalf("raw SQL DELETE of referenced parent after V1->V2 FK migration succeeded; want ON DELETE RESTRICT error")
		}
		insSQL := fmt.Sprintf("INSERT INTO %s (%s, %s) VALUES ('Bad', 88)", q, quoteIdent(vars["DB_DRIVER"], "name"), col)
		if _, err := db2.Exec(ctx, insSQL); err == nil {
			t.Fatalf("raw SQL INSERT with dangling brand_id after V1->V2 FK migration succeeded; want FK error")
		}
		c2.App.Stop(ctx)
	})
}

// S2 backstop: If an unregistered or raw foreign-key constraint in the database
// blocks a parent Delete or a child Create/Update with a native foreign-key
// violation (SQLite 1811/787, PostgreSQL 23001/23503, MySQL 1451/1452), the
// store maps it to a 409 Conflict with a one-sentence message rather than a raw 500.
func TestForeignKeyViolationBackstopAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type Parent struct {
			data.Record
			Name string `json:"name"`
		}
		type ExtItem struct {
			data.Record
			ParentID int64  `json:"parent_id"`
			Name     string `json:"name"`
		}
		var parents *data.Store[Parent]
		var extStore *data.Store[ExtItem]
		c := warptest.New(t, vars, data.Module(), moduleFunc{"parents", func(app *warp.App) {
			db := data.For(app)
			parents = data.NewStore[Parent](db, "parents")
			extStore = data.NewStore[ExtItem](db, "ext_items")
			data.Resource(app, "/parents", parents)
			data.Resource(app, "/ext-items", extStore)
		}})
		p := Parent{Name: "Maker"}
		if err := parents.Create(ctx, &p); err != nil {
			t.Fatal(err)
		}
		db := data.For(c.App)
		// Add a raw database-level FOREIGN KEY constraint on ext_items.parent_id -> parents.id
		// ON DELETE RESTRICT that Warp does not know about, and insert a child row pointing to p.ID.
		switch vars["DB_DRIVER"] {
		case "sqlite":
			for _, stmt := range []string{
				`DROP TABLE "ext_items"`,
				`CREATE TABLE "ext_items" ("id" INTEGER PRIMARY KEY AUTOINCREMENT, "created_at" TEXT NOT NULL DEFAULT '', "updated_at" TEXT NOT NULL DEFAULT '', "parent_id" INTEGER NOT NULL REFERENCES "parents" ("id") ON DELETE RESTRICT, "name" TEXT NOT NULL DEFAULT '')`,
			} {
				if _, err := db.Exec(ctx, stmt); err != nil {
					t.Fatal(err)
				}
			}
		case "postgres":
			if _, err := db.Exec(ctx, `ALTER TABLE "ext_items" ADD CONSTRAINT "ext_items_parent_id_fkey" FOREIGN KEY ("parent_id") REFERENCES "parents" ("id") ON DELETE RESTRICT`); err != nil {
				t.Fatal(err)
			}
		case "mysql":
			if _, err := db.Exec(ctx, "ALTER TABLE `ext_items` ADD CONSTRAINT `ext_items_parent_id_fkey` FOREIGN KEY (`parent_id`) REFERENCES `parents` (`id`) ON DELETE RESTRICT"); err != nil {
				t.Fatal(err)
			}
		}
		child := ExtItem{ParentID: p.ID, Name: "ValidChild"}
		if err := extStore.Create(ctx, &child); err != nil {
			t.Fatal(err)
		}

		// 1. Deleting the parent via HTTP DELETE hits the real database ON DELETE RESTRICT
		// (SQLite 1811, PostgreSQL 23001, MySQL 1451) and answers 409 Conflict!
		wantMsg := "This parent is still referenced by another record; delete or move that record first."
		if e := c.Delete(fmt.Sprintf("/api/parents/%d", p.ID)).Want(http.StatusConflict).Error(); e.Message != wantMsg {
			t.Fatalf("DELETE parent blocked by DB FK = %+v, want 409 %q", e, wantMsg)
		}

		// 2. Inserting a child with a missing parent_id hits the real database FK check
		// (SQLite 787, PostgreSQL 23503, MySQL 1452) and answers 409 Conflict!
		wantInsMsg := "This ext item references a record that does not exist; check its related records and try again."
		if e := c.Post("/api/ext-items", map[string]any{"parent_id": 99999, "name": "Dangling"}).Want(http.StatusConflict).Error(); e.Message != wantInsMsg {
			t.Fatalf("POST child blocked by DB FK = %+v, want 409 %q", e, wantInsMsg)
		}

		// 3. On SQLite, a non-foreign-key trigger constraint (which also uses extended
		// code 1811, SQLITE_CONSTRAINT_TRIGGER) is NOT mis-mapped to the foreign-key 409!
		if vars["DB_DRIVER"] == "sqlite" {
			if _, err := db.Exec(ctx, `CREATE TRIGGER "parents_no_delete_2" BEFORE DELETE ON "parents" WHEN OLD."name" = 'Protected' BEGIN SELECT RAISE(ABORT, 'custom trigger refusal'); END`); err != nil {
				t.Fatal(err)
			}
			p2 := Parent{Name: "Protected"}
			if err := parents.Create(ctx, &p2); err != nil {
				t.Fatal(err)
			}
			err := parents.Delete(ctx, p2.ID)
			var we *warp.Error
			if err == nil || errors.As(err, &we) {
				t.Fatalf("sqlite non-FK trigger 1811 returned %v (warp.Error=%v), want raw trigger error", err, we)
			}
		}
	})
}

// S3: A nullable *string title that is NULL in the database coalesces to ""
// in Store.All (/all), in belongs_to relation summaries (*data.Ref), and in
// /all's ORDER BY (so NULL titles sort first, before non-empty titles, on all
// three engines including PostgreSQL).
func TestNullTitleInAllAndRelationSummariesAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type OptCat struct {
			data.Record
			Name *string `json:"name" data:"search"`
		}
		type OptChild struct {
			data.Record
			Title      string    `json:"title"`
			CategoryID int64     `json:"category_id" data:"belongs_to=opt_cats"`
			Category   *data.Ref `json:"category,omitempty" warp:"readonly"`
		}
		var cats *data.Store[OptCat]
		var children *data.Store[OptChild]
		c := warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db := data.For(app)
			cats = data.NewStore[OptCat](db, "opt_cats")
			children = data.NewStore[OptChild](db, "opt_children")
			data.Resource(app, "/opt-cats", cats)
			data.Resource(app, "/opt-children", children)
		}})

		alpha := "Alpha"
		catB := OptCat{Name: &alpha}
		if err := cats.Create(ctx, &catB); err != nil {
			t.Fatal(err)
		}
		catNull := OptCat{Name: nil}
		if err := cats.Create(ctx, &catNull); err != nil {
			t.Fatal(err)
		}

		// 1. GET /api/opt-cats/all succeeds (200) and orders COALESCE(name, '') ASC, id ASC,
		// so the NULL title (Name: "") comes before "Alpha" on all three engines!
		var allRefs []data.Ref
		c.Get("/api/opt-cats/all").Want(200).JSON(&allRefs)
		wantAll := []data.Ref{
			{ID: catNull.ID, Name: ""},
			{ID: catB.ID, Name: "Alpha"},
		}
		if !reflect.DeepEqual(allRefs, wantAll) {
			t.Fatalf("GET /api/opt-cats/all = %+v, want %+v", allRefs, wantAll)
		}

		// 2. Creating a child pointing at the NULL-title parent succeeds (201) and
		// populates Category with {ID: catNull.ID, Name: ""}.
		var child OptChild
		c.Post("/api/opt-children", map[string]any{
			"title":       "Widget",
			"category_id": catNull.ID,
		}).Want(201).JSON(&child)
		if child.Category == nil || *child.Category != (data.Ref{ID: catNull.ID, Name: ""}) {
			t.Fatalf("Create child under NULL-title parent: Category = %+v", child.Category)
		}

		// 3. Get and List also populate Category with Name: "".
		got, err := children.Get(ctx, child.ID)
		if err != nil || got.Category == nil || *got.Category != (data.Ref{ID: catNull.ID, Name: ""}) {
			t.Fatalf("Get child under NULL-title parent = %+v, %v", got, err)
		}
	})
}

// S7: A missing belongs_to target on an irregular plural table (e.g. "children"
// or "people") uses its true singular ("No child has id 1.", "No person has id 1.").
func TestBelongsToIrregularSingularMessageAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type Child struct {
			data.Record
			Name string `json:"name"`
		}
		type Toy struct {
			data.Record
			Name    string `json:"name"`
			ChildID int64  `json:"child_id" data:"belongs_to=children"`
		}
		c := warptest.New(t, vars, data.Module(), moduleFunc{"toys", func(app *warp.App) {
			db := data.For(app)
			data.NewStore[Child](db, "children")
			toys := data.NewStore[Toy](db, "toys")
			data.Resource(app, "/toys", toys)
		}})
		if e := c.Post("/api/toys", map[string]any{"name": "Blocks", "child_id": 1}).Want(422).Error(); e.Fields["child_id"] != "No child has id 1." {
			t.Fatalf("irregular singular 422 = %+v", e)
		}
	})
}

// R1-I1: Startup inspects existing foreign keys' referenced table, referenced
// column ("id"), and delete rule ("RESTRICT" or "NO ACTION"). It refuses
// ON DELETE CASCADE, ON DELETE SET NULL, or a foreign key to another column
// in one sentence naming the constraint and the ALTER TABLE that replaces it
// (or pointing to db.Migrate on SQLite), and accepts ON DELETE NO ACTION as
// well as ON DELETE RESTRICT.
func TestMigrateRefusesIncompatibleForeignKeyRulesAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type XBrand struct {
			data.Record
			Name string `json:"name"`
			Num  int64  `json:"num" warp:"unique"`
		}
		type XItem struct {
			data.Record
			Name    string `json:"name"`
			BrandID *int64 `json:"brand_id" data:"belongs_to=xbrands"`
		}

		// Create xbrands first via a normal app start so its columns, collations,
		// and unique index on num exist on every engine.
		c0 := warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
			data.NewStore[XBrand](data.For(app), "xbrands")
		}})
		db0 := data.For(c0.App)

		execRaw := func(sqlText string) {
			t.Helper()
			if _, err := db0.Exec(ctx, sqlText); err != nil {
				t.Fatalf("execRaw(%s): %v", sqlText, err)
			}
		}

		createTableWithFK := func(fkClause string) {
			t.Helper()
			switch vars["DB_DRIVER"] {
			case "sqlite":
				execRaw(`DROP TABLE IF EXISTS "xitems"`)
				execRaw(`CREATE TABLE "xitems" ("id" INTEGER PRIMARY KEY AUTOINCREMENT, "created_at" TEXT NOT NULL DEFAULT '', "updated_at" TEXT NOT NULL DEFAULT '', "name" TEXT NOT NULL DEFAULT '', "brand_id" INTEGER ` + fkClause + `)`)
			case "postgres":
				execRaw(`DROP TABLE IF EXISTS "xitems"`)
				execRaw(`CREATE TABLE "xitems" ("id" BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY, "created_at" TIMESTAMPTZ NOT NULL DEFAULT '0001-01-01T00:00:00Z', "updated_at" TIMESTAMPTZ NOT NULL DEFAULT '0001-01-01T00:00:00Z', "name" TEXT COLLATE "pg_c_utf8" NOT NULL DEFAULT '', "brand_id" BIGINT, CONSTRAINT "xitems_brand_id_custom_fkey" FOREIGN KEY ("brand_id") ` + fkClause + `)`)
			case "mysql":
				execRaw("DROP TABLE IF EXISTS `xitems`")
				execRaw("CREATE TABLE `xitems` (`id` BIGINT AUTO_INCREMENT PRIMARY KEY, `created_at` DATETIME(6) NOT NULL DEFAULT '0001-01-01 00:00:00.000000', `updated_at` DATETIME(6) NOT NULL DEFAULT '0001-01-01 00:00:00.000000', `name` LONGTEXT NOT NULL, `brand_id` BIGINT, CONSTRAINT `xitems_brand_id_custom_fkey` FOREIGN KEY (`brand_id`) " + fkClause + ") DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin")
			}
		}

		startXItemApp := func() error {
			app := warp.New(warp.ConfigFrom(vars))
			app.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
				db := data.For(app)
				data.NewStore[XBrand](db, "xbrands")
				data.NewStore[XItem](db, "xitems")
			}})
			err := app.Start(ctx)
			if err == nil {
				app.Stop(ctx)
			}
			return err
		}

		q := func(name string) string {
			return quoteIdent(vars["DB_DRIVER"], name)
		}

		for _, tc := range []struct {
			name     string
			fkClause string
			target   string
			col      string
			onDelete string
		}{
			{
				name:     "ON DELETE CASCADE",
				fkClause: "REFERENCES " + q("xbrands") + " (" + q("id") + ") ON DELETE CASCADE",
				target:   "xbrands",
				col:      "id",
				onDelete: "CASCADE",
			},
			{
				name:     "ON DELETE SET NULL",
				fkClause: "REFERENCES " + q("xbrands") + " (" + q("id") + ") ON DELETE SET NULL",
				target:   "xbrands",
				col:      "id",
				onDelete: "SET NULL",
			},
			{
				name:     "references another column",
				fkClause: "REFERENCES " + q("xbrands") + " (" + q("num") + ") ON DELETE RESTRICT",
				target:   "xbrands",
				col:      "num",
				onDelete: "RESTRICT",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				createTableWithFK(tc.fkClause)
				err := startXItemApp()
				var want string
				switch vars["DB_DRIVER"] {
				case "sqlite":
					want = fmt.Sprintf(
						`warp: module "data" could not migrate: table xitems has foreign key on column brand_id as REFERENCES %s (%s) ON DELETE %s, and XItem.BrandID needs REFERENCES "xbrands" ("id") ON DELETE RESTRICT, which SQLite cannot change with ALTER TABLE; rebuild the table by hand (make it anew with that foreign key, copy the rows, drop the old table and rename the new one) before starting.`,
						tc.target, tc.col, tc.onDelete,
					)
				case "postgres":
					want = fmt.Sprintf(
						`warp: module "data" could not migrate: table xitems has foreign key xitems_brand_id_custom_fkey on column brand_id as REFERENCES %s (%s) ON DELETE %s, and XItem.BrandID needs REFERENCES "xbrands" ("id") ON DELETE RESTRICT; run ALTER TABLE "xitems" DROP CONSTRAINT "xitems_brand_id_custom_fkey", ADD CONSTRAINT "xitems_brand_id_fkey" FOREIGN KEY ("brand_id") REFERENCES "xbrands" ("id") ON DELETE RESTRICT; before starting.`,
						tc.target, tc.col, tc.onDelete,
					)
				case "mysql":
					want = fmt.Sprintf(
						"warp: module \"data\" could not migrate: table xitems has foreign key xitems_brand_id_custom_fkey on column brand_id as REFERENCES %s (%s) ON DELETE %s, and XItem.BrandID needs REFERENCES `xbrands` (`id`) ON DELETE RESTRICT; run ALTER TABLE `xitems` DROP FOREIGN KEY `xitems_brand_id_custom_fkey`, ADD CONSTRAINT `xitems_brand_id_fkey` FOREIGN KEY (`brand_id`) REFERENCES `xbrands` (`id`) ON DELETE RESTRICT; before starting.",
						tc.target, tc.col, tc.onDelete,
					)
				}
				if err == nil || err.Error() != want {
					t.Fatalf("%s Start = %v\nwant %s", tc.name, err, want)
				}
			})
		}

		// ON DELETE NO ACTION referencing id is accepted on all three engines.
		t.Run("ON DELETE NO ACTION accepted", func(t *testing.T) {
			createTableWithFK("REFERENCES " + q("xbrands") + " (" + q("id") + ") ON DELETE NO ACTION")
			if err := startXItemApp(); err != nil {
				t.Fatalf("ON DELETE NO ACTION Start = %v, want nil", err)
			}
		})

		c0.App.Stop(ctx)
	})
}

type M2MTag struct {
	data.SoftRecord
	Name string `json:"name" warp:"required,unique" data:"sort,search"`
}

type M2MCategory struct {
	data.SoftRecord
	Name string `json:"name" warp:"required,unique" data:"sort,search"`
}

type M2MArticle struct {
	data.Record
	Title      string     `json:"title" warp:"required,unique" data:"sort,search"`
	CategoryID int64      `json:"category_id" warp:"required" data:"sort,filter,belongs_to=categories"`
	Category   *data.Ref  `json:"category,omitempty" warp:"readonly"`
	TagIDs     []int64    `json:"tag_ids" data:"many_to_many=tags"`
	Tags       []data.Ref `json:"tags" warp:"readonly"`
}

// Task 4b: many_to_many (TagIDs []int64 + Tags []data.Ref, join table
// articles_tags with ON DELETE CASCADE, transactional Create and PATCH update,
// 422 on missing or soft-deleted target IDs, batched List loading).
func TestManyToManyAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		var tags *data.Store[M2MTag]
		var cats *data.Store[M2MCategory]
		var arts *data.Store[M2MArticle]
		c := warptest.New(t, vars, data.Module(), moduleFunc{"blog", func(app *warp.App) {
			db := data.For(app)
			arts = data.NewStore[M2MArticle](db, "articles")
			tags = data.NewStore[M2MTag](db, "tags")
			cats = data.NewStore[M2MCategory](db, "categories")
			data.Resource(app, "/tags", tags)
			data.Resource(app, "/categories", cats)
			data.Resource(app, "/articles", arts)
		}})

		var goTag, vueTag, sqlTag M2MTag
		c.Post("/api/tags", map[string]any{"name": "Go"}).Want(201).JSON(&goTag)
		c.Post("/api/tags", map[string]any{"name": "Vue"}).Want(201).JSON(&vueTag)
		c.Post("/api/tags", map[string]any{"name": "SQL"}).Want(201).JSON(&sqlTag)

		var guides M2MCategory
		c.Post("/api/categories", map[string]any{"name": "Guides"}).Want(201).JSON(&guides)

		// 1. Create article with duplicate tag_ids [vueTag.ID, goTag.ID, vueTag.ID]:
		// deduplicated and ordered by target ID ASC.
		var a1 M2MArticle
		c.Post("/api/articles", map[string]any{
			"title":       "Vapor Guide",
			"category_id": guides.ID,
			"tag_ids":     []int64{vueTag.ID, goTag.ID, vueTag.ID},
		}).Want(201).JSON(&a1)
		wantIDs := []int64{goTag.ID, vueTag.ID}
		wantRefs := []data.Ref{
			{ID: goTag.ID, Name: "Go"},
			{ID: vueTag.ID, Name: "Vue"},
		}
		if !reflect.DeepEqual(a1.TagIDs, wantIDs) || !reflect.DeepEqual(a1.Tags, wantRefs) {
			t.Fatalf("Create a1 TagIDs=%v Tags=%+v; want %v %+v", a1.TagIDs, a1.Tags, wantIDs, wantRefs)
		}

		// Create article with no tags: TagIDs and Tags are empty slices [] (not null).
		var a2 M2MArticle
		c.Post("/api/articles", map[string]any{
			"title":       "Plain Note",
			"category_id": guides.ID,
		}).Want(201).JSON(&a2)
		if a2.TagIDs == nil || len(a2.TagIDs) != 0 || a2.Tags == nil || len(a2.Tags) != 0 {
			t.Fatalf("Create a2 empty TagIDs=%v Tags=%v", a2.TagIDs, a2.Tags)
		}

		// 2. Get and First populate TagIDs and Tags.
		gotA1, err := arts.Get(ctx, a1.ID)
		if err != nil || !reflect.DeepEqual(gotA1.TagIDs, wantIDs) || !reflect.DeepEqual(gotA1.Tags, wantRefs) {
			t.Fatalf("Get a1 = %+v, %v", gotA1, err)
		}
		firstA1, ok, err := arts.First(ctx, "title", "Vapor Guide")
		if err != nil || !ok || !reflect.DeepEqual(firstA1.TagIDs, wantIDs) || !reflect.DeepEqual(firstA1.Tags, wantRefs) {
			t.Fatalf("First a1 = %+v, %v, %v", firstA1, ok, err)
		}

		// 3. PATCH omitting tag_ids leaves existing tags untouched and returns them.
		var patchedTitle M2MArticle
		c.Patch(fmt.Sprintf("/api/articles/%d", a1.ID), map[string]any{"title": "Vapor 3.6 Guide"}).Want(200).JSON(&patchedTitle)
		if patchedTitle.Title != "Vapor 3.6 Guide" || !reflect.DeepEqual(patchedTitle.TagIDs, wantIDs) || !reflect.DeepEqual(patchedTitle.Tags, wantRefs) {
			t.Fatalf("PATCH title only: %+v", patchedTitle)
		}

		// 4. PATCH sending tag_ids replaces the join rows.
		var patchedTags M2MArticle
		c.Patch(fmt.Sprintf("/api/articles/%d", a1.ID), map[string]any{"tag_ids": []int64{sqlTag.ID}}).Want(200).JSON(&patchedTags)
		if !reflect.DeepEqual(patchedTags.TagIDs, []int64{sqlTag.ID}) || !reflect.DeepEqual(patchedTags.Tags, []data.Ref{{ID: sqlTag.ID, Name: "SQL"}}) {
			t.Fatalf("PATCH tag_ids=[sql]: %+v", patchedTags)
		}
		// PATCH sending empty tag_ids: [] clears all tags.
		c.Patch(fmt.Sprintf("/api/articles/%d", a2.ID), map[string]any{"tag_ids": []int64{goTag.ID}}).Want(200)
		c.Patch(fmt.Sprintf("/api/articles/%d", a2.ID), map[string]any{"tag_ids": []int64{}}).Want(200).JSON(&a2)
		if len(a2.TagIDs) != 0 || len(a2.Tags) != 0 {
			t.Fatalf("PATCH tag_ids=[]: %+v", a2)
		}

		// 5. Missing tag id on Create or PATCH -> 422 on tag_ids ("No tag has id 999.")
		// and rolls back the article create / update! Also (S3-I4) a failed Create
		// leaves the caller's struct as it was (ID == 0, CreatedAt.IsZero(), UpdatedAt.IsZero()).
		badArt := M2MArticle{
			Title:      "Rolled Back",
			CategoryID: guides.ID,
			TagIDs:     []int64{goTag.ID, 999},
		}
		if err := arts.Create(ctx, &badArt); err == nil {
			t.Fatalf("arts.Create with missing tag_id succeeded")
		}
		if badArt.ID != 0 || !badArt.CreatedAt.IsZero() || !badArt.UpdatedAt.IsZero() {
			t.Fatalf("failed Create mutated caller struct: ID=%d CreatedAt=%v UpdatedAt=%v", badArt.ID, badArt.CreatedAt, badArt.UpdatedAt)
		}
		if e := c.Post("/api/articles", map[string]any{
			"title":       "Rolled Back",
			"category_id": guides.ID,
			"tag_ids":     []int64{goTag.ID, 999},
		}).Want(422).Error(); e.Fields["tag_ids"] != "No tag has id 999." {
			t.Fatalf("Create with missing tag_id: %+v", e)
		}
		if _, found, err := arts.First(ctx, "title", "Rolled Back"); err != nil || found {
			t.Fatalf("article with bad tag_ids was not rolled back: found=%v err=%v", found, err)
		}
		if e := c.Patch(fmt.Sprintf("/api/articles/%d", a1.ID), map[string]any{
			"title":   "Should Not Stick",
			"tag_ids": []int64{888},
		}).Want(422).Error(); e.Fields["tag_ids"] != "No tag has id 888." {
			t.Fatalf("PATCH with missing tag_id: %+v", e)
		}
		if checkA1, err := arts.Get(ctx, a1.ID); err != nil || checkA1.Title != "Vapor 3.6 Guide" || !reflect.DeepEqual(checkA1.TagIDs, []int64{sqlTag.ID}) {
			t.Fatalf("failed PATCH changed article: %+v, %v", checkA1, err)
		}

		// 6. Soft-deleting sqlTag hides it from existing articles' TagIDs/Tags and
		// refuses linking a new or updated article to sqlTag.ID with 422!
		// Also (S3-M1), a PATCH of active tag_ids on a1 replaces only links to active
		// tags and preserves the hidden link row to soft-deleted sqlTag in articles_tags.
		c.Delete(fmt.Sprintf("/api/tags/%d", sqlTag.ID)).Want(204)
		if checkA1, err := arts.Get(ctx, a1.ID); err != nil || len(checkA1.TagIDs) != 0 || len(checkA1.Tags) != 0 {
			t.Fatalf("Get a1 after soft-deleting sqlTag: TagIDs=%v Tags=%v err=%v", checkA1.TagIDs, checkA1.Tags, err)
		}
		if e := c.Patch(fmt.Sprintf("/api/articles/%d", a1.ID), map[string]any{"tag_ids": []int64{sqlTag.ID}}).Want(422).Error(); e.Fields["tag_ids"] != fmt.Sprintf("No tag has id %d.", sqlTag.ID) {
			t.Fatalf("PATCH with soft-deleted tag_id: %+v", e)
		}
		// Now PATCH a1 with active [goTag.ID], then check that the hidden join row
		// (a1.ID, sqlTag.ID) was NOT dropped by the active-tags replacement!
		c.Patch(fmt.Sprintf("/api/articles/%d", a1.ID), map[string]any{"tag_ids": []int64{goTag.ID}}).Want(200)
		db := data.For(c.App)
		var hiddenCount int
		hiddenSQL := `SELECT count(*) FROM "articles_tags" WHERE "article_id" = ? AND "tag_id" = ?`
		switch vars["DB_DRIVER"] {
		case "postgres":
			hiddenSQL = `SELECT count(*) FROM "articles_tags" WHERE "article_id" = $1 AND "tag_id" = $2`
		case "mysql":
			hiddenSQL = "SELECT count(*) FROM `articles_tags` WHERE `article_id` = ? AND `tag_id` = ?"
		}
		if err := db.QueryRow(ctx, hiddenSQL, a1.ID, sqlTag.ID).Scan(&hiddenCount); err != nil || hiddenCount != 1 {
			t.Fatalf("hidden join row to soft-deleted tag after active PATCH = %d, %v; want 1 preserved", hiddenCount, err)
		}

		// 7. PATCH with only tag_ids on a non-existent article ID returns 404 NotFound,
		// and does not insert any orphan join rows!
		c.Patch("/api/articles/99999", map[string]any{"tag_ids": []int64{goTag.ID}}).Want(404)

		// 8. Hard-deleting an article cascades and removes its join rows in articles_tags.
		c.Patch(fmt.Sprintf("/api/articles/%d", a1.ID), map[string]any{"tag_ids": []int64{goTag.ID, vueTag.ID}}).Want(200)
		c.Delete(fmt.Sprintf("/api/articles/%d", a1.ID)).Want(204)
		var joinCount int
		countJoinSQL := `SELECT count(*) FROM "articles_tags" WHERE "article_id" = ?`
		switch vars["DB_DRIVER"] {
		case "postgres":
			countJoinSQL = `SELECT count(*) FROM "articles_tags" WHERE "article_id" = $1`
		case "mysql":
			countJoinSQL = "SELECT count(*) FROM `articles_tags` WHERE `article_id` = ?"
		}
		if err := db.QueryRow(ctx, countJoinSQL, a1.ID).Scan(&joinCount); err != nil || joinCount != 0 {
			t.Fatalf("join rows after article delete = %d, %v; want 0 (ON DELETE CASCADE)", joinCount, err)
		}
	})
}

func TestManyToManyListBatchesQueries(t *testing.T) {
	var tags *data.Store[M2MTag]
	var cats *data.Store[M2MCategory]
	var arts *data.Store[M2MArticle]
	app := warp.New(warp.ConfigFrom(map[string]string{
		"DB_DRIVER": "sqlite",
		"DB_URL":    "file:" + dbFile(t),
	}))
	app.Use(data.Module(), moduleFunc{"blog", func(app *warp.App) {
		db := data.For(app)
		tags = data.NewStore[M2MTag](db, "tags")
		cats = data.NewStore[M2MCategory](db, "categories")
		arts = data.NewStore[M2MArticle](db, "articles")
	}})
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Stop(ctx)

	var tagIDs []int64
	for i := 1; i <= 4; i++ {
		tg := M2MTag{Name: fmt.Sprintf("Tag %d", i)}
		if err := tags.Create(ctx, &tg); err != nil {
			t.Fatal(err)
		}
		tagIDs = append(tagIDs, tg.ID)
	}
	for i := 1; i <= 5; i++ {
		cat := M2MCategory{Name: fmt.Sprintf("Cat %d", i)}
		if err := cats.Create(ctx, &cat); err != nil {
			t.Fatal(err)
		}
		for j := 1; j <= 4; j++ {
			a := M2MArticle{
				Title:      fmt.Sprintf("Art %d-%d", i, j),
				CategoryID: cat.ID,
				TagIDs:     []int64{tagIDs[(i+j)%len(tagIDs)], tagIDs[(i+j+1)%len(tagIDs)]},
			}
			if err := arts.Create(ctx, &a); err != nil {
				t.Fatal(err)
			}
		}
	}

	var queries []string
	datahook.SetQuery(data.For(app), func(q string) {
		queries = append(queries, q)
	})
	defer datahook.SetQuery(data.For(app), nil)

	// List 20 articles (each has 1 belongs_to Category and 1 many_to_many Tags):
	// 1 count + 1 rows + 1 belongs_to categories batch + 1 many_to_many tags batch = 4 queries!
	artList, err := arts.List(ctx, data.Query{PerPage: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(artList.Items) != 20 {
		t.Fatalf("len(artList.Items) = %d, want 20", len(artList.Items))
	}
	for _, item := range artList.Items {
		if item.Category == nil || len(item.TagIDs) != 2 || len(item.Tags) != 2 {
			t.Fatalf("article missing relations: %+v", item)
		}
	}
	if len(queries) != 4 {
		t.Fatalf("List of 20 articles ran %d queries, want 4:\n%v", len(queries), queries)
	}
}

// S3-I2: Startup inspects an existing many_to_many join table and refuses
// when a required id column is missing, nullable, or of the wrong type, when
// an extra NOT NULL column without a default exists, when either foreign key
// to id with ON DELETE CASCADE is missing or has another delete rule, or when
// the unique index on (<a_singular>_id, <b_singular>_id) is missing.
func TestMigrateInspectsExistingJoinTableAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type JTag struct {
			data.Record
			Name string `json:"name"`
		}
		type JArticle struct {
			data.Record
			Title  string  `json:"title"`
			TagIDs []int64 `json:"tag_ids" data:"many_to_many=jtags"`
		}

		c0 := warptest.New(t, vars, data.Module(), moduleFunc{"blog", func(app *warp.App) {
			db := data.For(app)
			data.NewStore[JTag](db, "jtags")
		}})
		db0 := data.For(c0.App)

		execRaw := func(sqlText string) {
			t.Helper()
			if _, err := db0.Exec(ctx, sqlText); err != nil {
				t.Fatalf("execRaw(%s): %v", sqlText, err)
			}
		}

		startWithJoinTable := func(createJoinSQL string) error {
			t.Helper()
			switch vars["DB_DRIVER"] {
			case "sqlite", "postgres":
				execRaw(`DROP TABLE IF EXISTS "jarticles_jtags"`)
				execRaw(`DROP TABLE IF EXISTS "jarticles"`)
			case "mysql":
				execRaw("DROP TABLE IF EXISTS `jarticles_jtags`")
				execRaw("DROP TABLE IF EXISTS `jarticles`")
			}
			execRaw(createJoinSQL)
			app := warp.New(warp.ConfigFrom(vars))
			app.Use(data.Module(), moduleFunc{"blog", func(app *warp.App) {
				db := data.For(app)
				data.NewStore[JTag](db, "jtags")
				data.NewStore[JArticle](db, "jarticles")
			}})
			err := app.Start(ctx)
			if err == nil {
				app.Stop(ctx)
			}
			return err
		}

		// Create jarticles once so foreign keys referencing jarticles(id) can be created in raw SQL.
		c1 := warptest.New(t, vars, data.Module(), moduleFunc{"blog", func(app *warp.App) {
			db := data.For(app)
			data.NewStore[JTag](db, "jtags")
			data.NewStore[JArticle](db, "jarticles")
		}})
		c1.App.Stop(ctx)

		recreateWithJoin := func(createJoinSQL string) error {
			t.Helper()
			switch vars["DB_DRIVER"] {
			case "sqlite", "postgres":
				execRaw(`DROP TABLE IF EXISTS "jarticles_jtags"`)
			case "mysql":
				execRaw("DROP TABLE IF EXISTS `jarticles_jtags`")
			}
			execRaw(createJoinSQL)
			app := warp.New(warp.ConfigFrom(vars))
			app.Use(data.Module(), moduleFunc{"blog", func(app *warp.App) {
				db := data.For(app)
				data.NewStore[JTag](db, "jtags")
				data.NewStore[JArticle](db, "jarticles")
			}})
			err := app.Start(ctx)
			if err == nil {
				app.Stop(ctx)
			}
			return err
		}
		_ = startWithJoinTable

		// 1. Two-column join table without foreign keys.
		t.Run("missing foreign key", func(t *testing.T) {
			var ddl string
			switch vars["DB_DRIVER"] {
			case "sqlite":
				ddl = `CREATE TABLE "jarticles_jtags" ("jarticle_id" INTEGER NOT NULL, "jtag_id" INTEGER NOT NULL, UNIQUE ("jarticle_id", "jtag_id"))`
			case "postgres":
				ddl = `CREATE TABLE "jarticles_jtags" ("jarticle_id" BIGINT NOT NULL, "jtag_id" BIGINT NOT NULL, UNIQUE ("jarticle_id", "jtag_id"))`
			case "mysql":
				ddl = "CREATE TABLE `jarticles_jtags` (`jarticle_id` BIGINT NOT NULL, `jtag_id` BIGINT NOT NULL, UNIQUE KEY `u` (`jarticle_id`, `jtag_id`))"
			}
			err := recreateWithJoin(ddl)
			if err == nil || !strings.Contains(err.Error(), "join table jarticles_jtags has no foreign key on column jarticle_id to jarticles") {
				t.Fatalf("missing foreign key Start = %v", err)
			}
		})

		// 2. Foreign key with ON DELETE RESTRICT instead of ON DELETE CASCADE.
		t.Run("wrong foreign key delete rule", func(t *testing.T) {
			var ddl string
			switch vars["DB_DRIVER"] {
			case "sqlite":
				ddl = `CREATE TABLE "jarticles_jtags" ("jarticle_id" INTEGER NOT NULL REFERENCES "jarticles" ("id") ON DELETE RESTRICT, "jtag_id" INTEGER NOT NULL REFERENCES "jtags" ("id") ON DELETE CASCADE, UNIQUE ("jarticle_id", "jtag_id"))`
			case "postgres":
				ddl = `CREATE TABLE "jarticles_jtags" ("jarticle_id" BIGINT NOT NULL REFERENCES "jarticles" ("id") ON DELETE RESTRICT, "jtag_id" BIGINT NOT NULL REFERENCES "jtags" ("id") ON DELETE CASCADE, UNIQUE ("jarticle_id", "jtag_id"))`
			case "mysql":
				ddl = "CREATE TABLE `jarticles_jtags` (`jarticle_id` BIGINT NOT NULL, `jtag_id` BIGINT NOT NULL, UNIQUE KEY `u` (`jarticle_id`, `jtag_id`), FOREIGN KEY (`jarticle_id`) REFERENCES `jarticles` (`id`) ON DELETE RESTRICT, FOREIGN KEY (`jtag_id`) REFERENCES `jtags` (`id`) ON DELETE CASCADE)"
			}
			err := recreateWithJoin(ddl)
			if err == nil || !strings.Contains(err.Error(), "ON DELETE RESTRICT, and many_to_many needs REFERENCES") || !strings.Contains(err.Error(), "ON DELETE CASCADE") {
				t.Fatalf("wrong delete rule Start = %v", err)
			}
		})

		// 3. Missing unique constraint on (jarticle_id, jtag_id).
		t.Run("missing unique pair", func(t *testing.T) {
			var ddl string
			switch vars["DB_DRIVER"] {
			case "sqlite":
				ddl = `CREATE TABLE "jarticles_jtags" ("jarticle_id" INTEGER NOT NULL REFERENCES "jarticles" ("id") ON DELETE CASCADE, "jtag_id" INTEGER NOT NULL REFERENCES "jtags" ("id") ON DELETE CASCADE)`
			case "postgres":
				ddl = `CREATE TABLE "jarticles_jtags" ("jarticle_id" BIGINT NOT NULL REFERENCES "jarticles" ("id") ON DELETE CASCADE, "jtag_id" BIGINT NOT NULL REFERENCES "jtags" ("id") ON DELETE CASCADE)`
			case "mysql":
				ddl = "CREATE TABLE `jarticles_jtags` (`jarticle_id` BIGINT NOT NULL, `jtag_id` BIGINT NOT NULL, FOREIGN KEY (`jarticle_id`) REFERENCES `jarticles` (`id`) ON DELETE CASCADE, FOREIGN KEY (`jtag_id`) REFERENCES `jtags` (`id`) ON DELETE CASCADE)"
			}
			err := recreateWithJoin(ddl)
			if err == nil || !strings.Contains(err.Error(), "join table jarticles_jtags has no unique constraint on (jarticle_id, jtag_id)") {
				t.Fatalf("missing unique pair Start = %v", err)
			}
		})

		// 4. Extra NOT NULL column with no default (and running the printed SET DEFAULT / MODIFY COLUMN statement makes the next start pass).
		t.Run("extra required column", func(t *testing.T) {
			var ddl string
			switch vars["DB_DRIVER"] {
			case "sqlite":
				ddl = `CREATE TABLE "jarticles_jtags" ("jarticle_id" INTEGER NOT NULL REFERENCES "jarticles" ("id") ON DELETE CASCADE, "jtag_id" INTEGER NOT NULL REFERENCES "jtags" ("id") ON DELETE CASCADE, "note" TEXT NOT NULL, UNIQUE ("jarticle_id", "jtag_id"))`
			case "postgres":
				ddl = `CREATE TABLE "jarticles_jtags" ("jarticle_id" BIGINT NOT NULL REFERENCES "jarticles" ("id") ON DELETE CASCADE, "jtag_id" BIGINT NOT NULL REFERENCES "jtags" ("id") ON DELETE CASCADE, "note" TEXT NOT NULL, UNIQUE ("jarticle_id", "jtag_id"))`
			case "mysql":
				ddl = "CREATE TABLE `jarticles_jtags` (`jarticle_id` BIGINT NOT NULL, `jtag_id` BIGINT NOT NULL, `note` VARCHAR(255) NOT NULL, UNIQUE KEY `u` (`jarticle_id`, `jtag_id`), FOREIGN KEY (`jarticle_id`) REFERENCES `jarticles` (`id`) ON DELETE CASCADE, FOREIGN KEY (`jtag_id`) REFERENCES `jtags` (`id`) ON DELETE CASCADE)"
			}
			err := recreateWithJoin(ddl)
			if err == nil || !strings.Contains(err.Error(), "join table jarticles_jtags has column note, which is NOT NULL with no default") {
				t.Fatalf("extra required column Start = %v", err)
			}
			if vars["DB_DRIVER"] != "sqlite" {
				// Extract the first ALTER TABLE ... statement between "run " and ", or ALTER TABLE" and execute it literally!
				_, afterRun, ok1 := strings.Cut(err.Error(), "run ")
				stmt, _, ok2 := strings.Cut(afterRun, ", or ALTER TABLE")
				if !ok1 || !ok2 {
					t.Fatalf("expected runnable ALTER TABLE in error: %v", err)
				}
				execRaw(stmt)
				appOk := warp.New(warp.ConfigFrom(vars))
				appOk.Use(data.Module(), moduleFunc{"blog", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[JTag](db, "jtags")
					data.NewStore[JArticle](db, "jarticles")
				}})
				if err := appOk.Start(ctx); err != nil {
					t.Fatalf("Start after running printed ALTER (%s) failed: %v", stmt, err)
				}
				appOk.Stop(ctx)
			}
			if vars["DB_DRIVER"] == "mysql" {
				// Also test MySQL TEXT NOT NULL extra column (which requires MODIFY COLUMN ... DEFAULT ('')).
				errText := recreateWithJoin("CREATE TABLE `jarticles_jtags` (`jarticle_id` BIGINT NOT NULL, `jtag_id` BIGINT NOT NULL, `note` TEXT NOT NULL, UNIQUE KEY `u` (`jarticle_id`, `jtag_id`), FOREIGN KEY (`jarticle_id`) REFERENCES `jarticles` (`id`) ON DELETE CASCADE, FOREIGN KEY (`jtag_id`) REFERENCES `jtags` (`id`) ON DELETE CASCADE)")
				if errText == nil || !strings.Contains(errText.Error(), "MODIFY COLUMN `note` text") || !strings.Contains(errText.Error(), "NOT NULL DEFAULT ('')") {
					t.Fatalf("MySQL TEXT extra required column Start = %v", errText)
				}
				_, afterRun, _ := strings.Cut(errText.Error(), "run ")
				stmt, _, _ := strings.Cut(afterRun, ", or ALTER TABLE")
				execRaw(stmt)
				appOk := warp.New(warp.ConfigFrom(vars))
				appOk.Use(data.Module(), moduleFunc{"blog", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[JTag](db, "jtags")
					data.NewStore[JArticle](db, "jarticles")
				}})
				if err := appOk.Start(ctx); err != nil {
					t.Fatalf("Start after running printed MySQL TEXT MODIFY COLUMN (%s) failed: %v", stmt, err)
				}
				appOk.Stop(ctx)
			}
		})

		// 5. S3R1-I1 & R2-C2: Extra VARCHAR(80) NOT NULL PRIMARY KEY or UNIQUE column with no default is refused on all three engines,
		// does not offer a constant SET DEFAULT, and running its printed repair allows creating two distinct links!
		t.Run("extra text primary key without default refused", func(t *testing.T) {
			var ddl string
			switch vars["DB_DRIVER"] {
			case "sqlite":
				ddl = `CREATE TABLE "jarticles_jtags" ("external_key" VARCHAR(80) NOT NULL PRIMARY KEY, "jarticle_id" INTEGER NOT NULL REFERENCES "jarticles" ("id") ON DELETE CASCADE, "jtag_id" INTEGER NOT NULL REFERENCES "jtags" ("id") ON DELETE CASCADE, UNIQUE ("jarticle_id", "jtag_id"))`
			case "postgres":
				ddl = `CREATE TABLE "jarticles_jtags" ("external_key" VARCHAR(80) NOT NULL PRIMARY KEY, "jarticle_id" BIGINT NOT NULL REFERENCES "jarticles" ("id") ON DELETE CASCADE, "jtag_id" BIGINT NOT NULL REFERENCES "jtags" ("id") ON DELETE CASCADE, UNIQUE ("jarticle_id", "jtag_id"))`
			case "mysql":
				ddl = "CREATE TABLE `jarticles_jtags` (`external_key` VARCHAR(80) NOT NULL PRIMARY KEY, `jarticle_id` BIGINT NOT NULL, `jtag_id` BIGINT NOT NULL, UNIQUE KEY `u` (`jarticle_id`, `jtag_id`), FOREIGN KEY (`jarticle_id`) REFERENCES `jarticles` (`id`) ON DELETE CASCADE, FOREIGN KEY (`jtag_id`) REFERENCES `jtags` (`id`) ON DELETE CASCADE)"
			}
			err := recreateWithJoin(ddl)
			if err == nil || !strings.Contains(err.Error(), "join table jarticles_jtags has column external_key, which is NOT NULL with no default") {
				t.Fatalf("extra text PK without default Start = %v", err)
			}
			if strings.Contains(err.Error(), "SET DEFAULT") {
				t.Fatalf("extra text PK without default offered constant SET DEFAULT: %v", err)
			}
			if vars["DB_DRIVER"] != "sqlite" {
				_, afterRun, ok1 := strings.Cut(err.Error(), "run ")
				stmt, _, ok2 := strings.Cut(afterRun, "; before starting")
				if !ok1 || !ok2 {
					t.Fatalf("expected runnable DROP COLUMN in PK error: %v", err)
				}
				execRaw(stmt)
				var tags *data.Store[JTag]
				var arts *data.Store[JArticle]
				cOk := warptest.New(t, vars, data.Module(), moduleFunc{"blog", func(app *warp.App) {
					db := data.For(app)
					tags = data.NewStore[JTag](db, "jtags")
					arts = data.NewStore[JArticle](db, "jarticles")
				}})
				t1, t2 := JTag{Name: "One"}, JTag{Name: "Two"}
				if err := tags.Create(ctx, &t1); err != nil {
					t.Fatal(err)
				}
				if err := tags.Create(ctx, &t2); err != nil {
					t.Fatal(err)
				}
				art := JArticle{Title: "Two Links", TagIDs: []int64{t1.ID, t2.ID}}
				if err := arts.Create(ctx, &art); err != nil {
					t.Fatalf("Create with two links after PK DROP COLUMN failed: %v", err)
				}
				cOk.App.Stop(ctx)
			}
		})

		// 5b. R2-C2 & R2-M1: Extra UNIQUE column without default offers DROP COLUMN or DROP NOT NULL (never constant SET DEFAULT),
		// and types without a known safe default (such as INTERVAL / UUID / ENUM) offer only DROP COLUMN.
		t.Run("extra unique column and unknown-default types", func(t *testing.T) {
			if vars["DB_DRIVER"] == "sqlite" {
				return
			}
			var uniqDDL, specialDDL string
			switch vars["DB_DRIVER"] {
			case "postgres":
				uniqDDL = `CREATE TABLE "jarticles_jtags" ("jarticle_id" BIGINT NOT NULL REFERENCES "jarticles" ("id") ON DELETE CASCADE, "jtag_id" BIGINT NOT NULL REFERENCES "jtags" ("id") ON DELETE CASCADE, "ext_code" VARCHAR(80) NOT NULL UNIQUE, UNIQUE ("jarticle_id", "jtag_id"))`
				specialDDL = `CREATE TABLE "jarticles_jtags" ("jarticle_id" BIGINT NOT NULL REFERENCES "jarticles" ("id") ON DELETE CASCADE, "jtag_id" BIGINT NOT NULL REFERENCES "jtags" ("id") ON DELETE CASCADE, "span" INTERVAL NOT NULL, UNIQUE ("jarticle_id", "jtag_id"))`
			case "mysql":
				uniqDDL = "CREATE TABLE `jarticles_jtags` (`jarticle_id` BIGINT NOT NULL, `jtag_id` BIGINT NOT NULL, `ext_code` VARCHAR(80) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL UNIQUE COMMENT 'external code', UNIQUE KEY `u` (`jarticle_id`, `jtag_id`), FOREIGN KEY (`jarticle_id`) REFERENCES `jarticles` (`id`) ON DELETE CASCADE, FOREIGN KEY (`jtag_id`) REFERENCES `jtags` (`id`) ON DELETE CASCADE)"
				specialDDL = "CREATE TABLE `jarticles_jtags` (`jarticle_id` BIGINT NOT NULL, `jtag_id` BIGINT NOT NULL, `kind` ENUM('a','b') NOT NULL, UNIQUE KEY `u` (`jarticle_id`, `jtag_id`), FOREIGN KEY (`jarticle_id`) REFERENCES `jarticles` (`id`) ON DELETE CASCADE, FOREIGN KEY (`jtag_id`) REFERENCES `jtags` (`id`) ON DELETE CASCADE)"
			}
			errUniq := recreateWithJoin(uniqDDL)
			if errUniq == nil || strings.Contains(errUniq.Error(), "SET DEFAULT") {
				t.Fatalf("extra unique column Start = %v (must not offer constant SET DEFAULT)", errUniq)
			}
			// Run the second alternative (making the unique column nullable) and verify two distinct links succeed!
			_, afterOr, ok1 := strings.Cut(errUniq.Error(), ", or ")
			nullStmt, _, ok2 := strings.Cut(afterOr, "; before starting")
			if !ok1 || !ok2 {
				t.Fatalf("expected nullable ALTER in unique error: %v", errUniq)
			}
			if vars["DB_DRIVER"] == "mysql" && (!strings.Contains(nullStmt, "CHARACTER SET utf8mb4") || !strings.Contains(nullStmt, "COLLATE utf8mb4_bin") || !strings.Contains(nullStmt, "COMMENT 'external code'")) {
				t.Fatalf("MySQL unique nullable ALTER lost charset/collation/comment: %s", nullStmt)
			}
			execRaw(nullStmt)
			if vars["DB_DRIVER"] == "mysql" {
				sqlDB, err := sql.Open("mysql", strings.TrimPrefix(vars["DB_URL"], "mysql://"))
				if err != nil {
					t.Fatal(err)
				}
				var cs, coll, comm string
				if err := sqlDB.QueryRowContext(ctx, "SELECT COALESCE(CHARACTER_SET_NAME, ''), COALESCE(COLLATION_NAME, ''), COALESCE(COLUMN_COMMENT, '') FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'jarticles_jtags' AND COLUMN_NAME = 'ext_code'").Scan(&cs, &coll, &comm); err != nil {
					sqlDB.Close()
					t.Fatal(err)
				}
				sqlDB.Close()
				if cs != "utf8mb4" || coll != "utf8mb4_bin" || comm != "external code" {
					t.Fatalf("MySQL ext_code after MODIFY COLUMN: charset=%q collation=%q comment=%q", cs, coll, comm)
				}
			}
			var tags *data.Store[JTag]
			var arts *data.Store[JArticle]
			cOk := warptest.New(t, vars, data.Module(), moduleFunc{"blog", func(app *warp.App) {
				db := data.For(app)
				tags = data.NewStore[JTag](db, "jtags")
				arts = data.NewStore[JArticle](db, "jarticles")
			}})
			t1, t2 := JTag{Name: "U1"}, JTag{Name: "U2"}
			if err := tags.Create(ctx, &t1); err != nil {
				t.Fatal(err)
			}
			if err := tags.Create(ctx, &t2); err != nil {
				t.Fatal(err)
			}
			art := JArticle{Title: "Two Unique-Nullable Links", TagIDs: []int64{t1.ID, t2.ID}}
			if err := arts.Create(ctx, &art); err != nil {
				t.Fatalf("Create with two links after making unique column nullable failed: %v", err)
			}
			cOk.App.Stop(ctx)

			// Special type without safe constant default (INTERVAL on PG, ENUM on MySQL): offers only DROP COLUMN.
			errSpec := recreateWithJoin(specialDDL)
			if errSpec == nil || strings.Contains(errSpec.Error(), "SET DEFAULT") || !strings.Contains(errSpec.Error(), "or give it a default of its type") {
				t.Fatalf("special type Start = %v", errSpec)
			}
			_, afterRun, ok1 := strings.Cut(errSpec.Error(), "run ")
			dropStmt, _, ok2 := strings.Cut(afterRun, ", or give it a default of its type")
			if !ok1 || !ok2 {
				t.Fatalf("expected runnable DROP COLUMN in special type error: %v", errSpec)
			}
			execRaw(dropStmt)
			appSpec := warp.New(warp.ConfigFrom(vars))
			appSpec.Use(data.Module(), moduleFunc{"blog", func(app *warp.App) {
				db := data.For(app)
				data.NewStore[JTag](db, "jtags")
				data.NewStore[JArticle](db, "jarticles")
			}})
			if err := appSpec.Start(ctx); err != nil {
				t.Fatalf("Start after special type DROP COLUMN (%s) failed: %v", dropStmt, err)
			}
			appSpec.Stop(ctx)

			// R3-M3, R4-M1, R4-M2, R4-M3: MySQL TIMESTAMP drop-only, verbatim COLUMN_TYPE (BIGINT UNSIGNED, ENUM('a','b'), DATETIME(0)) against a stored row,
			// MEDIUMTEXT CHARACTER SET latin1 with comment keeping charset/comment on default MODIFY, and single-quote comment escaping under NO_BACKSLASH_ESCAPES.
			if vars["DB_DRIVER"] == "mysql" {
				tsDDL := "CREATE TABLE `jarticles_jtags` (`jarticle_id` BIGINT NOT NULL, `jtag_id` BIGINT NOT NULL, `stamped_at` TIMESTAMP NOT NULL, UNIQUE KEY `u` (`jarticle_id`, `jtag_id`), FOREIGN KEY (`jarticle_id`) REFERENCES `jarticles` (`id`) ON DELETE CASCADE, FOREIGN KEY (`jtag_id`) REFERENCES `jtags` (`id`) ON DELETE CASCADE)"
				errTS := recreateWithJoin(tsDDL)
				if errTS == nil || strings.Contains(errTS.Error(), "SET DEFAULT") || !strings.Contains(errTS.Error(), "or give it a default of its type") {
					t.Fatalf("MySQL TIMESTAMP Start = %v, want drop-only guidance without SET DEFAULT", errTS)
				}

				for _, tc := range []struct {
					name    string
					colDef  string
					seedVal string
					wantSub string
				}{
					{"bigint_unsigned", "`note` BIGINT UNSIGNED NOT NULL UNIQUE", "18446744073709551615", "bigint unsigned"},
					{"enum_lower", "`note` ENUM('a','b') CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL UNIQUE", "'a'", "enum('a','b')"},
					{"datetime_0", "`note` DATETIME(0) NOT NULL UNIQUE", "'2026-01-02 03:04:05'", "datetime"},
				} {
					ddl := "CREATE TABLE `jarticles_jtags` (`jarticle_id` BIGINT NOT NULL, `jtag_id` BIGINT NOT NULL, " + tc.colDef + ", UNIQUE KEY `u` (`jarticle_id`, `jtag_id`), FOREIGN KEY (`jarticle_id`) REFERENCES `jarticles` (`id`) ON DELETE CASCADE, FOREIGN KEY (`jtag_id`) REFERENCES `jtags` (`id`) ON DELETE CASCADE)"
					errCase := recreateWithJoin(ddl)
					if errCase == nil {
						t.Fatalf("MySQL %s expected startup refusal", tc.name)
					}
					_, afterOr, ok1 := strings.Cut(errCase.Error(), ", or ")
					modStmt, _, ok2 := strings.Cut(afterOr, "; before starting")
					if !ok1 || !ok2 || !strings.Contains(modStmt, tc.wantSub) {
						t.Fatalf("MySQL %s printed statement = %q (from %v), want %q", tc.name, modStmt, errCase, tc.wantSub)
					}
					// Seed a row with the extreme/case-sensitive value, then run the printed MODIFY statement!
					execRaw("INSERT IGNORE INTO `jarticles` (`id`, `created_at`, `updated_at`, `title`) VALUES (100, '2026-01-01 00:00:00', '2026-01-01 00:00:00', 'A')")
					execRaw("INSERT IGNORE INTO `jtags` (`id`, `created_at`, `updated_at`, `name`) VALUES (200, '2026-01-01 00:00:00', '2026-01-01 00:00:00', 'T')")
					execRaw("INSERT INTO `jarticles_jtags` (`jarticle_id`, `jtag_id`, `note`) VALUES (100, 200, " + tc.seedVal + ")")
					execRaw(modStmt)
				}

				// R4-M2 & R4-M3: MEDIUMTEXT CHARACTER SET latin1 with single-quote comment, executed under NO_BACKSLASH_ESCAPES.
				mtDDL := "CREATE TABLE `jarticles_jtags` (`jarticle_id` BIGINT NOT NULL, `jtag_id` BIGINT NOT NULL, `note` MEDIUMTEXT CHARACTER SET latin1 COLLATE latin1_bin NOT NULL COMMENT 'it''s kept', UNIQUE KEY `u` (`jarticle_id`, `jtag_id`), FOREIGN KEY (`jarticle_id`) REFERENCES `jarticles` (`id`) ON DELETE CASCADE, FOREIGN KEY (`jtag_id`) REFERENCES `jtags` (`id`) ON DELETE CASCADE)"
				errMT := recreateWithJoin(mtDDL)
				if errMT == nil {
					t.Fatal("MySQL MEDIUMTEXT expected startup refusal")
				}
				_, afterRun, ok1 := strings.Cut(errMT.Error(), "run ")
				mtStmt, _, ok2 := strings.Cut(afterRun, ", or ALTER TABLE")
				if !ok1 || !ok2 || !strings.Contains(mtStmt, "CHARACTER SET latin1") || !strings.Contains(mtStmt, "COMMENT 'it''s kept'") {
					t.Fatalf("MySQL MEDIUMTEXT printed statement = %q (from %v)", mtStmt, errMT)
				}
				sqlDB, err := sql.Open("mysql", strings.TrimPrefix(vars["DB_URL"], "mysql://"))
				if err != nil {
					t.Fatal(err)
				}
				conn, err := sqlDB.Conn(ctx)
				if err != nil {
					sqlDB.Close()
					t.Fatal(err)
				}
				if _, err := conn.ExecContext(ctx, "SET SESSION sql_mode = CONCAT(@@sql_mode, ',NO_BACKSLASH_ESCAPES')"); err != nil {
					conn.Close()
					sqlDB.Close()
					t.Fatal(err)
				}
				if _, err := conn.ExecContext(ctx, mtStmt); err != nil {
					conn.Close()
					sqlDB.Close()
					t.Fatalf("executing MEDIUMTEXT MODIFY under NO_BACKSLASH_ESCAPES (%s): %v", mtStmt, err)
				}
				var cs, coll, comm string
				if err := conn.QueryRowContext(ctx, "SELECT COALESCE(CHARACTER_SET_NAME, ''), COALESCE(COLLATION_NAME, ''), COALESCE(COLUMN_COMMENT, '') FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'jarticles_jtags' AND COLUMN_NAME = 'note'").Scan(&cs, &coll, &comm); err != nil {
					conn.Close()
					sqlDB.Close()
					t.Fatal(err)
				}
				conn.Close()
				sqlDB.Close()
				if cs != "latin1" || coll != "latin1_bin" || comm != "it's kept" {
					t.Fatalf("MySQL MEDIUMTEXT after MODIFY: charset=%q collation=%q comment=%q", cs, coll, comm)
				}

				// R4-M3b: When a column comment contains a backslash, the printed MODIFY COLUMN omits COMMENT and tells the user to re-add it.
				bsDDL := "CREATE TABLE `jarticles_jtags` (`jarticle_id` BIGINT NOT NULL, `jtag_id` BIGINT NOT NULL, `note` VARCHAR(40) NOT NULL UNIQUE COMMENT 'path\\\\to\\\\code', UNIQUE KEY `u` (`jarticle_id`, `jtag_id`), FOREIGN KEY (`jarticle_id`) REFERENCES `jarticles` (`id`) ON DELETE CASCADE, FOREIGN KEY (`jtag_id`) REFERENCES `jtags` (`id`) ON DELETE CASCADE)"
				errBS := recreateWithJoin(bsDDL)
				if errBS == nil || strings.Contains(errBS.Error(), "COMMENT '") || !strings.Contains(errBS.Error(), "re-add its comment") {
					t.Fatalf("MySQL backslash comment Start = %v, want no COMMENT clause and re-add guidance", errBS)
				}
			}
		})

		// 6. S3R1-I1: Extra database-filled primary key (SQLite INTEGER PRIMARY KEY NOT NULL,
		// PostgreSQL GENERATED ALWAYS AS IDENTITY PRIMARY KEY, MySQL BIGINT AUTO_INCREMENT PRIMARY KEY)
		// is accepted on all three engines, and creating a record with tag_ids succeeds!
		t.Run("extra database-filled primary key accepted", func(t *testing.T) {
			var ddl string
			switch vars["DB_DRIVER"] {
			case "sqlite":
				ddl = `CREATE TABLE "jarticles_jtags" ("id" INTEGER NOT NULL PRIMARY KEY, "jarticle_id" INTEGER NOT NULL REFERENCES "jarticles" ("id") ON DELETE CASCADE, "jtag_id" INTEGER NOT NULL REFERENCES "jtags" ("id") ON DELETE CASCADE, UNIQUE ("jarticle_id", "jtag_id"))`
			case "postgres":
				ddl = `CREATE TABLE "jarticles_jtags" ("id" BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY, "jarticle_id" BIGINT NOT NULL REFERENCES "jarticles" ("id") ON DELETE CASCADE, "jtag_id" BIGINT NOT NULL REFERENCES "jtags" ("id") ON DELETE CASCADE, UNIQUE ("jarticle_id", "jtag_id"))`
			case "mysql":
				ddl = "CREATE TABLE `jarticles_jtags` (`id` BIGINT AUTO_INCREMENT PRIMARY KEY, `jarticle_id` BIGINT NOT NULL, `jtag_id` BIGINT NOT NULL, UNIQUE KEY `u` (`jarticle_id`, `jtag_id`), FOREIGN KEY (`jarticle_id`) REFERENCES `jarticles` (`id`) ON DELETE CASCADE, FOREIGN KEY (`jtag_id`) REFERENCES `jtags` (`id`) ON DELETE CASCADE)"
			}
			switch vars["DB_DRIVER"] {
			case "sqlite", "postgres":
				execRaw(`DROP TABLE IF EXISTS "jarticles_jtags"`)
			case "mysql":
				execRaw("DROP TABLE IF EXISTS `jarticles_jtags`")
			}
			execRaw(ddl)
			var tags *data.Store[JTag]
			var arts *data.Store[JArticle]
			cOk := warptest.New(t, vars, data.Module(), moduleFunc{"blog", func(app *warp.App) {
				db := data.For(app)
				tags = data.NewStore[JTag](db, "jtags")
				arts = data.NewStore[JArticle](db, "jarticles")
			}})
			tg := JTag{Name: "Go"}
			if err := tags.Create(ctx, &tg); err != nil {
				t.Fatal(err)
			}
			art := JArticle{Title: "Hello", TagIDs: []int64{tg.ID}}
			if err := arts.Create(ctx, &art); err != nil {
				t.Fatalf("Create with database-filled PK on join table = %v", err)
			}
			if !reflect.DeepEqual(art.TagIDs, []int64{tg.ID}) {
				t.Fatalf("art.TagIDs = %v, want [%d]", art.TagIDs, tg.ID)
			}
			cOk.App.Stop(ctx)
		})

		c0.App.Stop(ctx)
	})
}

// S3-I3: Two concurrent PATCHes on two articles listing the same tags in
// opposite orders ([1, 2, 3, 4] vs [4, 3, 2, 1]) lock target rows in sorted
// ID order so they never deadlock (30/30 pairs answer 200 + 200 on all three engines).
func TestManyToManyOppositeOrderPatchesDoNotDeadlock(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		var tags *data.Store[M2MTag]
		var cats *data.Store[M2MCategory]
		var arts *data.Store[M2MArticle]
		c := warptest.New(t, vars, data.Module(), moduleFunc{"blog", func(app *warp.App) {
			db := data.For(app)
			tags = data.NewStore[M2MTag](db, "tags")
			cats = data.NewStore[M2MCategory](db, "categories")
			arts = data.NewStore[M2MArticle](db, "articles")
			data.Resource(app, "/tags", tags)
			data.Resource(app, "/categories", cats)
			data.Resource(app, "/articles", arts)
		}})

		cat := M2MCategory{Name: "Guides"}
		if err := cats.Create(ctx, &cat); err != nil {
			t.Fatal(err)
		}
		var forward []int64
		for i := 1; i <= 4; i++ {
			tg := M2MTag{Name: fmt.Sprintf("T%d", i)}
			if err := tags.Create(ctx, &tg); err != nil {
				t.Fatal(err)
			}
			forward = append(forward, tg.ID)
		}
		reverse := []int64{forward[3], forward[2], forward[1], forward[0]}

		a1 := M2MArticle{Title: "A1", CategoryID: cat.ID}
		a2 := M2MArticle{Title: "A2", CategoryID: cat.ID}
		if err := arts.Create(ctx, &a1); err != nil {
			t.Fatal(err)
		}
		if err := arts.Create(ctx, &a2); err != nil {
			t.Fatal(err)
		}
		p1 := fmt.Sprintf("/api/articles/%d", a1.ID)
		p2 := fmt.Sprintf("/api/articles/%d", a2.ID)

		for i := range 30 {
			var s1, s2 int
			start := make(chan struct{})
			var wg sync.WaitGroup
			wg.Go(func() {
				<-start
				s1 = c.Patch(p1, map[string]any{"tag_ids": forward}).Status
			})
			wg.Go(func() {
				<-start
				s2 = c.Patch(p2, map[string]any{"tag_ids": reverse}).Status
			})
			close(start)
			wg.Wait()
			if s1 != 200 || s2 != 200 {
				t.Fatalf("iter %d: opposite-order PATCHes answered %d and %d, want 200 and 200", i, s1, s2)
			}
		}
	})
}

type HMCategory struct {
	data.SoftRecord
	Name       string     `json:"name" warp:"required,unique" data:"sort,search"`
	ArticleIDs []int64    `json:"article_ids" warp:"readonly" data:"has_many=articles"`
	Articles   []data.Ref `json:"articles" warp:"readonly" data:"has_many=articles:category_id"`
}

type HMArticle struct {
	data.SoftRecord
	Title      string    `json:"title" warp:"required,unique" data:"sort,search"`
	CategoryID int64     `json:"category_id" warp:"required" data:"sort,filter,belongs_to=categories"`
	Category   *data.Ref `json:"category,omitempty" warp:"readonly"`
}

// Task 4c: has_many (ArticleIDs []int64 + Articles []data.Ref, populated on
// Create, Get, First, List, and Update, ordered by child id ASC, excluding
// soft-deleted children, never nil).
func TestHasManyAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		var cats *data.Store[HMCategory]
		var arts *data.Store[HMArticle]
		c := warptest.New(t, vars, data.Module(), moduleFunc{"blog", func(app *warp.App) {
			db := data.For(app)
			cats = data.NewStore[HMCategory](db, "categories")
			arts = data.NewStore[HMArticle](db, "articles")
			data.Resource(app, "/categories", cats)
			data.Resource(app, "/articles", arts)
		}})

		var guides, news HMCategory
		c.Post("/api/categories", map[string]any{"name": "Guides"}).Want(201).JSON(&guides)
		c.Post("/api/categories", map[string]any{"name": "News"}).Want(201).JSON(&news)
		// Empty has_many slices are []int64{} and []data.Ref{}, never nil.
		if guides.ArticleIDs == nil || len(guides.ArticleIDs) != 0 || guides.Articles == nil || len(guides.Articles) != 0 {
			t.Fatalf("Create empty category has_many = %v, %v", guides.ArticleIDs, guides.Articles)
		}

		var a1, a2 HMArticle
		c.Post("/api/articles", map[string]any{"title": "Vapor Guide", "category_id": guides.ID}).Want(201).JSON(&a1)
		c.Post("/api/articles", map[string]any{"title": "Plain Note", "category_id": guides.ID}).Want(201).JSON(&a2)

		wantIDs := []int64{a1.ID, a2.ID}
		wantRefs := []data.Ref{
			{ID: a1.ID, Name: "Vapor Guide"},
			{ID: a2.ID, Name: "Plain Note"},
		}

		// Get, First, List, and Update on parent populate ArticleIDs and Articles in id ASC order.
		got, err := cats.Get(ctx, guides.ID)
		if err != nil || !reflect.DeepEqual(got.ArticleIDs, wantIDs) || !reflect.DeepEqual(got.Articles, wantRefs) {
			t.Fatalf("Get category has_many = %+v, %v; want %v %+v", got, err, wantIDs, wantRefs)
		}
		first, ok, err := cats.First(ctx, "name", "Guides")
		if err != nil || !ok || !reflect.DeepEqual(first.ArticleIDs, wantIDs) || !reflect.DeepEqual(first.Articles, wantRefs) {
			t.Fatalf("First category has_many = %+v, %v, %v", first, ok, err)
		}
		var patched HMCategory
		c.Patch(fmt.Sprintf("/api/categories/%d", guides.ID), map[string]any{"name": "All Guides"}).Want(200).JSON(&patched)
		if !reflect.DeepEqual(patched.ArticleIDs, wantIDs) || !reflect.DeepEqual(patched.Articles, wantRefs) {
			t.Fatalf("PATCH category has_many = %+v", patched)
		}
		var list data.List[HMCategory]
		c.Get("/api/categories?sort=id").Want(200).JSON(&list)
		if len(list.Items) != 2 || !reflect.DeepEqual(list.Items[0].ArticleIDs, wantIDs) || !reflect.DeepEqual(list.Items[0].Articles, wantRefs) ||
			list.Items[1].ArticleIDs == nil || len(list.Items[1].ArticleIDs) != 0 || list.Items[1].Articles == nil || len(list.Items[1].Articles) != 0 {
			t.Fatalf("List categories has_many = %+v", list.Items)
		}

		// Soft-deleting a child article removes it from the parent's has_many lists.
		c.Delete(fmt.Sprintf("/api/articles/%d", a1.ID)).Want(204)
		gotAfter, err := cats.Get(ctx, guides.ID)
		if err != nil || !reflect.DeepEqual(gotAfter.ArticleIDs, []int64{a2.ID}) || !reflect.DeepEqual(gotAfter.Articles, []data.Ref{{ID: a2.ID, Name: "Plain Note"}}) {
			t.Fatalf("Get category after soft-deleting child a1 = %+v, %v", gotAfter, err)
		}
	})
}

func TestHasManyListBatchesQueries(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		var cats *data.Store[HMCategory]
		var arts *data.Store[HMArticle]
		app := warp.New(warp.ConfigFrom(vars))
		app.Use(data.Module(), moduleFunc{"blog", func(app *warp.App) {
			db := data.For(app)
			cats = data.NewStore[HMCategory](db, "categories")
			arts = data.NewStore[HMArticle](db, "articles")
		}})
		if err := app.Start(ctx); err != nil {
			t.Fatal(err)
		}
		defer app.Stop(ctx)

		for i := 1; i <= 5; i++ {
			cat := HMCategory{Name: fmt.Sprintf("Cat %d", i)}
			if err := cats.Create(ctx, &cat); err != nil {
				t.Fatal(err)
			}
			for j := 1; j <= 4; j++ {
				a := HMArticle{
					Title:      fmt.Sprintf("Art %d-%d", i, j),
					CategoryID: cat.ID,
				}
				if err := arts.Create(ctx, &a); err != nil {
					t.Fatal(err)
				}
			}
		}

		var queries []string
		datahook.SetQuery(data.For(app), func(q string) {
			queries = append(queries, q)
		})
		defer datahook.SetQuery(data.For(app), nil)

		// List 5 categories (each has 2 has_many relations: ArticleIDs []int64 and Articles []data.Ref):
		// 1 count + 1 rows + 1 has_many ArticleIDs batch + 1 has_many Articles batch = 4 queries!
		catList, err := cats.List(ctx, data.Query{PerPage: 20})
		if err != nil {
			t.Fatal(err)
		}
		if len(catList.Items) != 5 {
			t.Fatalf("len(catList.Items) = %d, want 5", len(catList.Items))
		}
		for _, cat := range catList.Items {
			if len(cat.ArticleIDs) != 4 || len(cat.Articles) != 4 {
				t.Fatalf("category missing has_many items: %+v", cat)
			}
		}
		if len(queries) != 4 {
			t.Fatalf("List of 5 categories with 2 has_many fields ran %d queries, want 4:\n%v", len(queries), queries)
		}
	})
}

func TestRelationTargetAndColumnStartupChecksAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type ChildNoFK struct {
			data.Record
			Name string `json:"name"`
		}
		type ChildTextFK struct {
			data.Record
			Name   string `json:"name"`
			TeamID string `json:"team_id"`
		}
		type ParentMissingChild struct {
			data.Record
			Name     string  `json:"name"`
			GhostIDs []int64 `json:"ghost_ids" warp:"readonly" data:"has_many=ghosts"`
		}
		type ParentMissingFKCol struct {
			data.Record
			Name       string  `json:"name"`
			ProductIDs []int64 `json:"product_ids" warp:"readonly" data:"has_many=products:team_id"`
		}
		type ParentWrongFKType struct {
			data.Record
			Name       string  `json:"name"`
			ProductIDs []int64 `json:"product_ids" warp:"readonly" data:"has_many=products:team_id"`
		}
		type ChildMissingBelongsTo struct {
			data.Record
			Name   string `json:"name"`
			TeamID int64  `json:"team_id" data:"belongs_to=teams"`
		}
		type PostMissingManyToMany struct {
			data.Record
			Title  string  `json:"title"`
			TagIDs []int64 `json:"tag_ids" data:"many_to_many=tags"`
		}

		for _, tc := range []struct {
			name     string
			register func(db *data.DB)
			want     string
		}{
			{
				name: "has_many missing child store",
				register: func(db *data.DB) {
					data.NewStore[ParentMissingChild](db, "categories")
				},
				want: `warp: categories: ParentMissingChild.GhostIDs is tagged data:"has_many=ghosts", and no store keeps table ghosts; register a store for ghosts.`,
			},
			{
				name: "has_many missing fk column on child store",
				register: func(db *data.DB) {
					data.NewStore[ChildNoFK](db, "products")
					data.NewStore[ParentMissingFKCol](db, "categories")
				},
				want: `warp: categories: ParentMissingFKCol.ProductIDs is tagged data:"has_many=products:team_id", and products (ChildNoFK) has no column team_id; tag it has_many=products:<column>, or add the belongs_to field to ChildNoFK.`,
			},
			{
				name: "has_many non-integer fk column on child store",
				register: func(db *data.DB) {
					data.NewStore[ChildTextFK](db, "products")
					data.NewStore[ParentWrongFKType](db, "categories")
				},
				want: `warp: categories: ParentWrongFKType.ProductIDs is tagged data:"has_many=products:team_id", and products.team_id is not an integer column; use an int64 or *int64 belongs_to field on ChildTextFK.`,
			},
			{
				name: "belongs_to missing parent store",
				register: func(db *data.DB) {
					data.NewStore[ChildMissingBelongsTo](db, "tickets")
				},
				want: `warp: tickets: ChildMissingBelongsTo.TeamID is tagged data:"belongs_to=teams", and no store keeps table teams; register a store for teams.`,
			},
			{
				name: "many_to_many missing target store",
				register: func(db *data.DB) {
					data.NewStore[PostMissingManyToMany](db, "posts")
				},
				want: `warp: posts: PostMissingManyToMany.TagIDs is tagged data:"many_to_many=tags", and no store keeps table tags; register a store for tags.`,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := warp.New(warp.ConfigFrom(vars))
				app.Use(data.Module(), moduleFunc{"test", func(app *warp.App) {
					tc.register(data.For(app))
				}})
				err := app.Start(ctx)
				if err == nil {
					app.Stop(ctx)
					t.Fatalf("Start succeeded for %s, want error containing %q", tc.name, tc.want)
				}
				if err.Error() != tc.want {
					t.Fatalf("Start error = %q, want exact %q", err.Error(), tc.want)
				}
			})
		}
	})
}

func TestHasManyCreateRollsBackOnLoadFailureAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		var cats *data.Store[HMCategory]
		var arts *data.Store[HMArticle]
		c := warptest.New(t, vars, data.Module(), moduleFunc{"blog", func(app *warp.App) {
			db := data.For(app)
			cats = data.NewStore[HMCategory](db, "categories")
			arts = data.NewStore[HMArticle](db, "articles")
		}})
		_ = arts
		db := data.For(c.App)

		existing := HMCategory{Name: "Existing Category"}
		if err := cats.Create(ctx, &existing); err != nil {
			t.Fatal(err)
		}

		// Drop the child table after startup so loadHasMany fails during Create and Update of a parent with only has_many relations.
		switch vars["DB_DRIVER"] {
		case "sqlite", "postgres":
			if _, err := db.Exec(ctx, `DROP TABLE "articles"`); err != nil {
				t.Fatal(err)
			}
		case "mysql":
			if _, err := db.Exec(ctx, "DROP TABLE `articles`"); err != nil {
				t.Fatal(err)
			}
		}

		cat := HMCategory{Name: "Atomic Category"}
		err := cats.Create(ctx, &cat)
		if err == nil {
			t.Fatal("Create succeeded when child table was dropped")
		}
		if cat.ID != 0 {
			t.Fatalf("cat.ID = 0 after failed Create, got %d", cat.ID)
		}
		count, err := cats.Count(ctx)
		if err != nil || count != 1 {
			t.Fatalf("cats.Count after failed Create = %d, %v; want 1 (transaction rolled back)", count, err)
		}

		// R2-M2: Update of a parent with only has_many relations also rolls back when loadRelations fails.
		_, err = cats.Update(ctx, existing.ID, &HMCategory{Name: "Changed Name"}, []string{"name"})
		if err == nil {
			t.Fatal("Update succeeded when child table was dropped")
		}
		var rawName string
		q := `SELECT "name" FROM "categories" WHERE "id" = ?`
		if vars["DB_DRIVER"] == "postgres" {
			q = `SELECT "name" FROM "categories" WHERE "id" = $1`
		} else if vars["DB_DRIVER"] == "mysql" {
			q = "SELECT `name` FROM `categories` WHERE `id` = ?"
		}
		if err := db.QueryRow(ctx, q, existing.ID).Scan(&rawName); err != nil {
			t.Fatal(err)
		}
		if rawName != "Existing Category" {
			t.Fatalf("name in DB after failed Update = %q, want Existing Category (transaction rolled back)", rawName)
		}
	})
}
