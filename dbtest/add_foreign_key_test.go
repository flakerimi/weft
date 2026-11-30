package dbtest

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/warptest"
)

// The tables of a 0.0.25 app, whose scaffold had no relations: a product kept
// its category as a plain category_id. Then, on 0.3.0, a many_to_many to tags
// and a review that belongs to a product, so the rebuild on SQLite has join
// rows and children pointing at the table it rebuilds.
type afkCategory struct {
	data.Record
	Name string `json:"name" warp:"required"`
}

type afkTag struct {
	data.Record
	Name string `json:"name" warp:"required"`
}

type afkProductV1 struct {
	data.Record
	Name       string  `json:"name" warp:"required,unique"`
	CategoryID int64   `json:"category_id" data:"sort,filter"`
	TagIDs     []int64 `json:"tag_ids" data:"many_to_many=afk_tags"`
}

type afkProductV2 struct {
	data.Record
	Name       string     `json:"name" warp:"required,unique"`
	CategoryID int64      `json:"category_id" data:"sort,filter,belongs_to=afk_categories"`
	Category   *data.Ref  `json:"category,omitempty" warp:"readonly"`
	TagIDs     []int64    `json:"tag_ids" data:"many_to_many=afk_tags"`
	Tags       []data.Ref `json:"tags" warp:"readonly"`
}

type afkReview struct {
	data.Record
	Body      string `json:"body" warp:"required"`
	ProductID int64  `json:"product_id" data:"belongs_to=products"`
}

// afkAt starts the app over vars with the products model P and the given
// migrations, returning the stores; app.Start's error is returned, not failed on.
func afkAt[P any](t *testing.T, vars map[string]string, migrations ...data.Migration) (*warp.App, *data.Store[afkCategory], *data.Store[afkTag], *data.Store[P], *data.Store[afkReview], error) {
	t.Helper()
	var cats *data.Store[afkCategory]
	var tags *data.Store[afkTag]
	var prods *data.Store[P]
	var reviews *data.Store[afkReview]
	app := warp.New(warp.ConfigFrom(vars))
	app.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
		db := data.For(app)
		if len(migrations) > 0 {
			db.Migrate(migrations...)
		}
		cats = data.NewStore[afkCategory](db, "afk_categories")
		tags = data.NewStore[afkTag](db, "afk_tags")
		prods = data.NewStore[P](db, "products")
		reviews = data.NewStore[afkReview](db, "afk_reviews")
	}})
	err := app.Start(ctx)
	if err == nil {
		t.Cleanup(func() { app.Stop(ctx) })
	}
	return app, cats, tags, prods, reviews, err
}

var addCategoryFK = data.Migration{Name: "2026_11_products_category_id_fkey", Steps: []data.Step{data.AddForeignKey("products", "category_id")}}

// A 0.0.25 app's plain category_id becomes a belongs_to with
// data.AddForeignKey, on every engine: the rows, their ids, the join rows,
// the children, the unique index and the id sequence are kept, the foreign
// key is in force afterwards, and db.Diff (weft db) finds the database as the
// models say. A row pointing at no category refuses the step first, with the
// count and the first ids, changing nothing.
func TestAddForeignKeyAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		driver := vars["DB_DRIVER"]
		q := func(name string) string { return quoteIdent(driver, name) }

		// 1. The 0.0.25-shaped table, populated.
		app1, cats, tags, prods1, reviews, err := afkAt[afkProductV1](t, vars)
		if err != nil {
			t.Fatal(err)
		}
		lighting, kitchen := afkCategory{Name: "Lighting"}, afkCategory{Name: "Kitchen"}
		for _, c := range []*afkCategory{&lighting, &kitchen} {
			if err := cats.Create(ctx, c); err != nil {
				t.Fatal(err)
			}
		}
		brass := afkTag{Name: "Brass"}
		if err := tags.Create(ctx, &brass); err != nil {
			t.Fatal(err)
		}
		lamp := afkProductV1{Name: "Lamp", CategoryID: lighting.ID, TagIDs: []int64{brass.ID}}
		kettle := afkProductV1{Name: "Kettle", CategoryID: kitchen.ID}
		orphan := afkProductV1{Name: "Orphan", CategoryID: 990}
		stray := afkProductV1{Name: "Stray", CategoryID: 991}
		gone := afkProductV1{Name: "Gone", CategoryID: kitchen.ID}
		for _, p := range []*afkProductV1{&lamp, &kettle, &orphan, &stray, &gone} {
			if err := prods1.Create(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		// The last id is deleted, so a rebuild that loses the sequence gives it again.
		if err := prods1.Delete(ctx, gone.ID); err != nil {
			t.Fatal(err)
		}
		review := afkReview{Body: "Bright", ProductID: lamp.ID}
		if err := reviews.Create(ctx, &review); err != nil {
			t.Fatal(err)
		}
		// An index of the app's own, which no store makes again.
		if _, err := data.For(app1).Exec(ctx, fmt.Sprintf("CREATE INDEX %s ON %s (%s)", q("afk_products_category_idx"), q("products"), q("category_id"))); err != nil {
			t.Fatal(err)
		}
		app1.Stop(ctx)

		// 2. Two rows point at no category: the step refuses, in one sentence,
		// with their count and ids, and nothing changes.
		_, _, _, _, _, err = afkAt[afkProductV2](t, vars, addCategoryFK)
		want := fmt.Sprintf(`warp: module "data" could not migrate: migration "2026_11_products_category_id_fkey" cannot run step 1 (AddForeignKey products.category_id) because table products has 2 rows whose category_id has no record in afk_categories (ids %d and %d); point them at a record in afk_categories or delete them, and start again.`, orphan.ID, stray.ID)
		if err == nil || err.Error() != want {
			t.Fatalf("start with dangling rows = %v\nwant %s", err, want)
		}

		// 3. Fixed in the old app, the step runs.
		app3, _, _, prods3, _, err := afkAt[afkProductV1](t, vars)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []afkProductV1{orphan, stray} {
			if _, err := prods3.Update(ctx, p.ID, &afkProductV1{CategoryID: kitchen.ID}, []string{"category_id"}); err != nil {
				t.Fatal(err)
			}
		}
		app3.Stop(ctx)

		app4, cats4, _, prods4, reviews4, err := afkAt[afkProductV2](t, vars, addCategoryFK)
		if err != nil {
			t.Fatalf("start with data.AddForeignKey: %v", err)
		}
		db4 := data.For(app4)
		if diffs, err := db4.Diff(ctx); err != nil || len(diffs) != 0 {
			t.Fatalf("Diff after AddForeignKey = %v, %v\n%s", diffs, err, data.FormatDiff(diffs))
		}
		// Every row and id is kept, with its category and its tags.
		list, err := prods4.List(ctx, data.Query{Sort: "id"})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, p := range list.Items {
			cat := ""
			if p.Category != nil {
				cat = p.Category.Name
			}
			got = append(got, fmt.Sprintf("%d %s %s %v", p.ID, p.Name, cat, p.TagIDs))
		}
		wantRows := []string{
			fmt.Sprintf("%d Lamp Lighting [%d]", lamp.ID, brass.ID),
			fmt.Sprintf("%d Kettle Kitchen []", kettle.ID),
			fmt.Sprintf("%d Orphan Kitchen []", orphan.ID),
			fmt.Sprintf("%d Stray Kitchen []", stray.ID),
		}
		if !slices.Equal(got, wantRows) {
			t.Fatalf("products after AddForeignKey:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(wantRows, "\n"))
		}
		if r, err := reviews4.Get(ctx, review.ID); err != nil || r.ProductID != lamp.ID {
			t.Fatalf("review after AddForeignKey = %+v, %v", r, err)
		}
		// The foreign key is in force: a referenced category is refused, in
		// the store and in raw SQL, and so is a row pointing at none.
		var we *warp.Error
		if err := cats4.Delete(ctx, lighting.ID); !errors.As(err, &we) || we.Status != http.StatusConflict {
			t.Fatalf("Delete a referenced category = %v, want 409", err)
		}
		foreignKey := func(err error) bool {
			return err != nil && strings.Contains(strings.ToLower(err.Error()), "foreign key")
		}
		if _, err := db4.Exec(ctx, fmt.Sprintf("DELETE FROM %s WHERE %s = %d", q("afk_categories"), q("id"), kitchen.ID)); !foreignKey(err) {
			t.Fatalf("raw DELETE of a referenced category = %v, want a foreign key error", err)
		}
		if _, err := db4.Exec(ctx, fmt.Sprintf("INSERT INTO %s (%s, %s, %s, %s) VALUES ('Bad', 992, '2026-01-01 00:00:00', '2026-01-01 00:00:00')", q("products"), q("name"), q("category_id"), q("created_at"), q("updated_at"))); !foreignKey(err) {
			t.Fatalf("raw INSERT with category_id 992 = %v, want a foreign key error", err)
		}
		// The app's own index is kept.
		indexQuery := map[string]string{
			"sqlite":   `SELECT count(*) FROM sqlite_master WHERE "type" = 'index' AND "name" = 'afk_products_category_idx'`,
			"postgres": `SELECT count(*) FROM pg_indexes WHERE indexname = 'afk_products_category_idx'`,
			"mysql":    `SELECT count(DISTINCT index_name) FROM information_schema.statistics WHERE table_schema = DATABASE() AND index_name = 'afk_products_category_idx'`,
		}[driver]
		var indexes int
		if err := db4.QueryRow(ctx, indexQuery).Scan(&indexes); err != nil || indexes != 1 {
			t.Fatalf("afk_products_category_idx after AddForeignKey: %d, %v; want it kept", indexes, err)
		}
		// The unique index is kept, and the next id is new.
		if err := prods4.Create(ctx, &afkProductV2{Name: "Lamp", CategoryID: lighting.ID}); err == nil {
			t.Fatal("a second Lamp was made; the unique index on name is gone")
		}
		fresh := afkProductV2{Name: "Desk", CategoryID: kitchen.ID}
		if err := prods4.Create(ctx, &fresh); err != nil {
			t.Fatal(err)
		}
		if fresh.ID <= gone.ID {
			t.Fatalf("a new product got id %d, at or below the deleted %d: the id sequence was lost", fresh.ID, gone.ID)
		}
		// On SQLite, the table as the rebuild left it, to compare after a
		// second AddForeignKey, which must not rebuild it again.
		var created string
		if driver == "sqlite" {
			if err := db4.QueryRow(ctx, `SELECT "sql" FROM sqlite_master WHERE "type" = 'table' AND "name" = 'products'`).Scan(&created); err != nil {
				t.Fatal(err)
			}
		}
		app4.Stop(ctx)

		// 4. The migration ran once; a second AddForeignKey on a column that has
		// its foreign key already changes nothing, and the database still matches.
		again := data.Migration{Name: "2026_11_again", Steps: []data.Step{data.AddForeignKey("products", "category_id")}}
		app5, _, _, prods5, _, err := afkAt[afkProductV2](t, vars, addCategoryFK, again)
		if err != nil {
			t.Fatalf("start with a second AddForeignKey: %v", err)
		}
		if diffs, err := data.For(app5).Diff(ctx); err != nil || len(diffs) != 0 {
			t.Fatalf("Diff after a second AddForeignKey = %v, %v\n%s", diffs, err, data.FormatDiff(diffs))
		}
		if n, err := prods5.Count(ctx); err != nil || n != 5 {
			t.Fatalf("Count after a second AddForeignKey = %d, %v; want 5", n, err)
		}
		if driver == "sqlite" {
			db5 := data.For(app5)
			var again string
			if err := db5.QueryRow(ctx, `SELECT "sql" FROM sqlite_master WHERE "type" = 'table' AND "name" = 'products'`).Scan(&again); err != nil || again != created {
				t.Fatalf("products after a second AddForeignKey:\n%s\nwant it as the first left it:\n%s (%v)", again, created, err)
			}
			var keys int
			if err := db5.QueryRow(ctx, `SELECT count(*) FROM pragma_foreign_key_list('products') WHERE "from" = 'category_id'`).Scan(&keys); err != nil || keys != 1 {
				t.Fatalf("foreign keys on products.category_id after a second AddForeignKey: %d, %v; want 1", keys, err)
			}
		}
	})
}

// The step checks what it needs before anything runs: the column, the table
// it points at, and a store whose field on it is a belongs_to.
func TestAddForeignKeyPreflightAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		app1, _, _, _, _, err := afkAt[afkProductV1](t, vars)
		if err != nil {
			t.Fatal(err)
		}
		app1.Stop(ctx)
		for _, tc := range []struct {
			step data.Step
			want string
		}{
			{data.AddForeignKey("products", "brand_id"), `warp: module "data" could not migrate: migration "2026_11_check" cannot run step 1 (AddForeignKey products.brand_id) because column products.brand_id does not exist; fix the migration in db.Migrate, or the database if it was changed by hand, and start again.`},
			{data.AddForeignKey("afk_missing", "category_id"), `warp: module "data" could not migrate: migration "2026_11_check" cannot run step 1 (AddForeignKey afk_missing.category_id) because table afk_missing does not exist; fix the migration in db.Migrate, or the database if it was changed by hand, and start again.`},
			{data.AddForeignKey("products", "name"), `warp: module "data" could not migrate: migration "2026_11_check" cannot run step 1 (AddForeignKey products.name) because no store's field on products.name is tagged belongs_to; tag the field data:"belongs_to=<table>", or remove the step.`},
		} {
			_, _, _, _, _, err := afkAt[afkProductV2](t, vars, data.Migration{Name: "2026_11_check", Steps: []data.Step{tc.step}})
			if err == nil || err.Error() != tc.want {
				t.Errorf("start with %+v = %v\nwant %s", tc.step, err, tc.want)
			}
		}
	})
}

// A belongs_to whose target table is not there yet is refused before the
// step runs: the store makes it only after the migrations.
func TestAddForeignKeyTargetMissingAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type plain struct {
			data.Record
			Name    string `json:"name"`
			BrandID int64  `json:"brand_id"`
		}
		type tagged struct {
			data.Record
			Name    string `json:"name"`
			BrandID int64  `json:"brand_id" data:"belongs_to=afk_brands"`
		}
		c := warptest.New(t, vars, data.Module(), stores{"products", func(db *data.DB) { data.NewStore[plain](db, "products") }})
		c.App.Stop(ctx)
		app := warp.New(warp.ConfigFrom(vars))
		app.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db := data.For(app)
			db.Migrate(data.Migration{Name: "2026_11_brand", Steps: []data.Step{data.AddForeignKey("products", "brand_id")}})
			data.NewStore[afkCategory](db, "afk_brands")
			data.NewStore[tagged](db, "products")
		}})
		err := app.Start(ctx)
		want := `warp: module "data" could not migrate: migration "2026_11_brand" cannot run step 1 (AddForeignKey products.brand_id) because table afk_brands, which products.brand_id belongs to, does not exist yet; start once without the step and with the field not tagged belongs_to, so the store makes afk_brands, then put both back.`
		if err == nil || err.Error() != want {
			if err == nil {
				app.Stop(ctx)
			}
			t.Fatalf("start = %v\nwant %s", err, want)
		}
	})
}

// On SQLite the rebuild drops the table before it renames the new one, and
// SQLite then refuses the rename while a view, or another table's trigger,
// reads the table. The preflight finds them first and refuses, changing
// nothing, naming each to drop and make again after the migration.
func TestAddForeignKeyRefusesWhatReadsTheTableOnSQLite(t *testing.T) {
	vars := env(dbFile(t))
	app1, cats, _, prods, _, err := afkAt[afkProductV1](t, vars)
	if err != nil {
		t.Fatal(err)
	}
	cat := afkCategory{Name: "Lighting"}
	if err := cats.Create(ctx, &cat); err != nil {
		t.Fatal(err)
	}
	if err := prods.Create(ctx, &afkProductV1{Name: "Lamp", CategoryID: cat.ID}); err != nil {
		t.Fatal(err)
	}
	db1 := data.For(app1)
	for _, sql := range []string{
		`CREATE VIEW "afk_cheap" AS SELECT "id", "name" FROM "products"`,
		`CREATE TRIGGER "afk_reviews_check" BEFORE INSERT ON "afk_reviews" BEGIN SELECT RAISE(ABORT, 'no such product') WHERE NOT EXISTS (SELECT 1 FROM products WHERE id = NEW.product_id); END`,
		// The review's case: it says products, but reads only the categories.
		`CREATE VIEW "category_names" AS SELECT "name" AS products FROM "afk_categories"`,
	} {
		if _, err := db1.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	app1.Stop(ctx)

	_, _, _, _, _, err = afkAt[afkProductV2](t, vars, addCategoryFK)
	want := `warp: module "data" could not migrate: migration "2026_11_products_category_id_fkey" cannot run step 1 (AddForeignKey products.category_id) because table products is read by view afk_cheap and trigger afk_reviews_check, which SQLite's rebuild of the table would break; drop them before this migration, and make them again after it.`
	if err == nil || err.Error() != want {
		t.Fatalf("start with a view and a trigger reading products = %v\nwant %s", err, want)
	}

	// Nothing changed: the view and the trigger are there, the column has no key.
	app2, _, _, _, _, err := afkAt[afkProductV1](t, vars)
	if err != nil {
		t.Fatal(err)
	}
	db2 := data.For(app2)
	var objects, keys int
	if err := db2.QueryRow(ctx, `SELECT count(*) FROM sqlite_master WHERE "name" IN ('afk_cheap', 'afk_reviews_check')`).Scan(&objects); err != nil || objects != 2 {
		t.Fatalf("the view and the trigger after the refusal: %d, %v", objects, err)
	}
	if err := db2.QueryRow(ctx, `SELECT count(*) FROM pragma_foreign_key_list('products')`).Scan(&keys); err != nil || keys != 0 {
		t.Fatalf("products' foreign keys after the refusal: %d, %v", keys, err)
	}
	// Dropped, the step runs.
	for _, sql := range []string{`DROP VIEW "afk_cheap"`, `DROP TRIGGER "afk_reviews_check"`} {
		if _, err := db2.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	app2.Stop(ctx)
	app3, _, _, _, _, err := afkAt[afkProductV2](t, vars, addCategoryFK)
	if err != nil {
		t.Fatalf("start once they are dropped: %v", err)
	}
	// The view that reads only the categories was never in the way, and is there.
	var name string
	if err := data.For(app3).QueryRow(ctx, `SELECT products FROM "category_names"`).Scan(&name); err != nil || name != "Lighting" {
		t.Fatalf("category_names after the rebuild = %q, %v", name, err)
	}
}

// A trigger on the table itself goes with it when the rebuild drops it, and is
// made again: it is there afterwards, and it fires.
func TestAddForeignKeyKeepsTheTablesTriggerOnSQLite(t *testing.T) {
	vars := env(dbFile(t))
	app1, cats, _, prods, _, err := afkAt[afkProductV1](t, vars)
	if err != nil {
		t.Fatal(err)
	}
	cat := afkCategory{Name: "Lighting"}
	if err := cats.Create(ctx, &cat); err != nil {
		t.Fatal(err)
	}
	lamp := afkProductV1{Name: "Lamp", CategoryID: cat.ID}
	if err := prods.Create(ctx, &lamp); err != nil {
		t.Fatal(err)
	}
	db1 := data.For(app1)
	for _, sql := range []string{
		`CREATE TABLE "afk_log" ("name" TEXT)`,
		`CREATE TRIGGER "afk_products_renamed" AFTER UPDATE OF "name" ON "products" BEGIN INSERT INTO "afk_log" ("name") VALUES (NEW."name"); END`,
	} {
		if _, err := db1.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	app1.Stop(ctx)

	app2, _, _, prods2, _, err := afkAt[afkProductV2](t, vars, addCategoryFK)
	if err != nil {
		t.Fatal(err)
	}
	db2 := data.For(app2)
	var keys int
	if err := db2.QueryRow(ctx, `SELECT count(*) FROM pragma_foreign_key_list('products')`).Scan(&keys); err != nil || keys != 1 {
		t.Fatalf("products' foreign keys after the step: %d, %v; want the rebuild to have run", keys, err)
	}
	var triggers int
	if err := db2.QueryRow(ctx, `SELECT count(*) FROM sqlite_master WHERE "type" = 'trigger' AND "name" = 'afk_products_renamed' AND "tbl_name" = 'products'`).Scan(&triggers); err != nil || triggers != 1 {
		t.Fatalf("the table's trigger after the rebuild: %d, %v", triggers, err)
	}
	if _, err := prods2.Update(ctx, lamp.ID, &afkProductV2{Name: "Brass lamp"}, []string{"name"}); err != nil {
		t.Fatal(err)
	}
	var logged string
	if err := db2.QueryRow(ctx, `SELECT "name" FROM "afk_log"`).Scan(&logged); err != nil || logged != "Brass lamp" {
		t.Fatalf("the trigger after the rebuild logged %q, %v; want it to fire", logged, err)
	}
}

// db.Diff reports a column with more than one foreign key, on every engine,
// even when each is the one its belongs_to needs.
func TestDiffReportsTwoForeignKeysAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type tagged struct {
			data.Record
			Name       string `json:"name"`
			CategoryID int64  `json:"category_id" data:"belongs_to=afk_categories"`
		}
		driver := vars["DB_DRIVER"]
		if driver == "sqlite" {
			// SQLite adds no key to a table: this one is made with two.
			path := strings.TrimPrefix(vars["DB_URL"], "file:")
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			raw, err := sql.Open("sqlite", vars["DB_URL"])
			if err != nil {
				t.Fatal(err)
			}
			_, err = raw.Exec(`CREATE TABLE "products" ("id" INTEGER PRIMARY KEY AUTOINCREMENT, "created_at" TEXT NOT NULL DEFAULT '', "updated_at" TEXT NOT NULL DEFAULT '', "name" TEXT NOT NULL DEFAULT '', "category_id" INTEGER NOT NULL REFERENCES "afk_categories" ("id") ON DELETE RESTRICT, FOREIGN KEY ("category_id") REFERENCES "afk_categories" ("id") ON DELETE RESTRICT)`)
			raw.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		app := warp.New(warp.ConfigFrom(vars))
		app.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db := data.For(app)
			data.NewStore[afkCategory](db, "afk_categories")
			data.NewStore[tagged](db, "products")
		}})
		if err := app.Start(ctx); err != nil {
			t.Fatal(err)
		}
		defer app.Stop(ctx)
		db := data.For(app)
		if driver != "sqlite" {
			q := func(name string) string { return quoteIdent(driver, name) }
			if _, err := db.Exec(ctx, fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s FOREIGN KEY (%s) REFERENCES %s (%s) ON DELETE RESTRICT", q("products"), q("products_category_id_again"), q("category_id"), q("afk_categories"), q("id"))); err != nil {
				t.Fatal(err)
			}
		}
		diffs, err := db.Diff(ctx)
		want := []data.Difference{{Table: "products", Item: "category_id", Database: "2 foreign keys", Model: "REFERENCES afk_categories (id) ON DELETE RESTRICT"}}
		if err != nil || !slices.Equal(diffs, want) {
			t.Fatalf("Diff = %+v, %v\nwant %+v", diffs, err, want)
		}
	})
}
