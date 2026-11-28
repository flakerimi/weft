package dbtest

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/warptest"
)

type diffCategory struct {
	data.Record
	Name string `json:"name" warp:"required,unique"`
}

type diffTag struct {
	data.Record
	Name string `json:"name" warp:"required,unique"`
}

type diffProduct struct {
	data.Record
	Name       string  `json:"name" warp:"required,unique"`
	Price      float64 `json:"price"`
	Sku        string  `json:"sku"`
	CategoryID *int64  `json:"category_id" data:"belongs_to=diff_categories"`
	TagIDs     []int64 `json:"tag_ids" data:"many_to_many=diff_tags"`
}

type diffProductV1 struct {
	data.Record
	Name       string `json:"name" warp:"required"`
	Price      string `json:"price"`
	LegacyCode string `json:"legacy_code" warp:"required"`
}

type diffOrder struct {
	data.Record
	Total int64 `json:"total"`
}

func TestDiffAllEngines(t *testing.T) {
	engines := []struct {
		name      string
		vars      func(t *testing.T) map[string]string
		textType  string
		uniqType  string
		floatType string
		intType   string
	}{
		{
			name:      "sqlite",
			vars:      func(t *testing.T) map[string]string { return env(dbFile(t)) },
			textType:  "TEXT",
			uniqType:  "TEXT",
			floatType: "REAL",
			intType:   "INTEGER",
		},
		{
			name:      "postgres",
			vars:      pgEnv,
			textType:  "TEXT",
			uniqType:  "TEXT",
			floatType: "DOUBLE PRECISION",
			intType:   "BIGINT",
		},
		{
			name:      "mysql",
			vars:      mysqlEnv,
			textType:  "LONGTEXT",
			uniqType:  "VARCHAR(255)",
			floatType: "DOUBLE",
			intType:   "BIGINT",
		},
	}
	for _, eng := range engines {
		t.Run(eng.name, func(t *testing.T) {
			vars := eng.vars(t)
			ctx := context.Background()

			// 0. For SQLite:
			// - A non-existent database file reports all tables as missing and migrations as "none (baselined at start)" without creating the file or directory.
			// - An existing database file in DELETE journal mode is inspected read-only: header bytes 18 and 19 stay 01 01 and no -wal or -shm file is created.
			// - A DB_URL with ?mode=ro works.
			// - A WAL database with a committed row/schema held open by a live writing connection is seen by cold Diff.
			if eng.name == "sqlite" {
				missingPath := filepath.Join(t.TempDir(), "nonexistent_dir", "missing.db")
				missingVars := env(missingPath)
				appMissing := warp.New(warp.ConfigFrom(missingVars))
				appMissing.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
					db := data.For(app)
					db.Migrate(data.Migration{
						Name:  "2026_01_drop_legacy",
						Steps: []data.Step{data.DropColumn("diff_orders", "old_col")},
					})
					data.NewStore[diffCategory](db, "diff_categories")
					data.NewStore[diffOrder](db, "diff_orders")
				}})
				diffs, err := data.For(appMissing).Diff(ctx)
				if err != nil {
					t.Fatalf("Diff on non-existent SQLite file: %v", err)
				}
				wantMissing := []data.Difference{
					{Table: "_warp_migrations", Item: "2026_01_drop_legacy", Database: "none (baselined at start)", Model: "migration"},
					{Table: "diff_categories", Item: "table", Database: "missing", Model: "table"},
					{Table: "diff_orders", Item: "table", Database: "missing", Model: "table"},
				}
				if !reflect.DeepEqual(diffs, wantMissing) {
					t.Fatalf("Diff on non-existent SQLite file =\n%+v\nwant\n%+v", diffs, wantMissing)
				}
				if _, err := os.Stat(filepath.Dir(missingPath)); !os.IsNotExist(err) {
					t.Fatalf("Diff created directory for non-existent SQLite file: %v", err)
				}

				// Existing DELETE-mode SQLite file: header bytes 18 and 19 must stay 01 01.
				delPath := filepath.Join(t.TempDir(), "delete_mode.db")
				rawConn, err := sql.Open("sqlite", "file:"+delPath)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := rawConn.ExecContext(ctx, `PRAGMA journal_mode=DELETE; CREATE TABLE marker (v INTEGER); INSERT INTO marker VALUES (23);`); err != nil {
					rawConn.Close()
					t.Fatal(err)
				}
				rawConn.Close()
				beforeBytes, err := os.ReadFile(delPath)
				if err != nil {
					t.Fatal(err)
				}
				if len(beforeBytes) < 20 || beforeBytes[18] != 1 || beforeBytes[19] != 1 {
					t.Fatalf("expected DELETE mode header 01 01 before Diff, got %02x %02x", beforeBytes[18], beforeBytes[19])
				}
				appDel := warp.New(warp.ConfigFrom(env(delPath)))
				appDel.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[diffOrder](db, "diff_orders")
				}})
				if _, err := data.For(appDel).Diff(ctx); err != nil {
					t.Fatalf("Diff on DELETE-mode SQLite file: %v", err)
				}
				afterBytes, err := os.ReadFile(delPath)
				if err != nil {
					t.Fatal(err)
				}
				if afterBytes[18] != 1 || afterBytes[19] != 1 {
					t.Fatalf("Diff mutated SQLite journal header bytes 18..19 from 01 01 to %02x %02x", afterBytes[18], afterBytes[19])
				}
				if _, err := os.Stat(delPath + "-wal"); !os.IsNotExist(err) {
					t.Fatalf("Diff created -wal file on DELETE-mode database")
				}

				// ?mode=ro in DB_URL works on a synced database, and a live writer holding open a WAL transaction/connection does not hide committed WAL schema.
				walPath := dbFile(t)
				cWal := warptest.New(t, env(walPath), data.Module(), moduleFunc{"shop", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[diffOrder](db, "diff_orders")
				}})
				if _, err := data.For(cWal.App).Exec(ctx, `INSERT INTO "diff_orders" ("created_at", "updated_at", "total") VALUES ('2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 42)`); err != nil {
					t.Fatal(err)
				}
				// While cWal.App is still open (holding its WAL connection), run a cold Diff with ?mode=ro:
				roVars := map[string]string{"DB_DRIVER": "sqlite", "DB_URL": "file:" + walPath + "?mode=ro"}
				appRO := warp.New(warp.ConfigFrom(roVars))
				appRO.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[diffOrder](db, "diff_orders")
				}})
				roDiffs, err := data.For(appRO).Diff(ctx)
				if err != nil || len(roDiffs) != 0 {
					t.Fatalf("cold Diff with ?mode=ro beside live WAL writer = %+v, %v", roDiffs, err)
				}
				// Commit a new column into the WAL while cWal.App's writer stays open, and verify ?mode=ro&immutable=1 in DB_URL strips immutable=1 and still sees the new WAL column!
				if _, err := data.For(cWal.App).Exec(ctx, `PRAGMA wal_checkpoint(TRUNCATE); ALTER TABLE "diff_orders" ADD COLUMN "wal_extra" TEXT NOT NULL DEFAULT '';`); err != nil {
					t.Fatal(err)
				}
				immVars := map[string]string{"DB_DRIVER": "sqlite", "DB_URL": "file:" + walPath + "?mode=ro&immutable=1"}
				appImm := warp.New(warp.ConfigFrom(immVars))
				appImm.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[diffOrder](db, "diff_orders")
				}})
				immDiffs, err := data.For(appImm).Diff(ctx)
				wantImmDiffs := []data.Difference{
					{Table: "diff_orders", Item: "wal_extra", Database: "TEXT", Model: "not in model"},
				}
				if err != nil || !reflect.DeepEqual(immDiffs, wantImmDiffs) {
					t.Fatalf("cold Diff with ?mode=ro&immutable=1 beside live WAL writer = %+v, %v, want %+v", immDiffs, err, wantImmDiffs)
				}
				cWal.App.Stop(ctx)

				// R2-M1 (mode=ro in sqlite.readOnlyDSN): chmod a synced SQLite database file to 0400 (read-only on disk) and verify cold Diff without ?mode=ro in DB_URL succeeds (would fail with O_RDWR if mode=ro were omitted from readOnlyDSN)!
				roChmodPath := filepath.Join(t.TempDir(), "ro_chmod.db")
				rawROConn, err := sql.Open("sqlite", "file:"+roChmodPath)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := rawROConn.ExecContext(ctx, `PRAGMA journal_mode=DELETE; CREATE TABLE "diff_orders" ("id" INTEGER PRIMARY KEY, "created_at" TEXT NOT NULL DEFAULT '', "updated_at" TEXT NOT NULL DEFAULT '', "total" INTEGER NOT NULL DEFAULT 0);`); err != nil {
					rawROConn.Close()
					t.Fatal(err)
				}
				rawROConn.Close()
				if err := os.Chmod(roChmodPath, 0o400); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(roChmodPath, 0o600) })
				appChmodRO := warp.New(warp.ConfigFrom(env(roChmodPath)))
				appChmodRO.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[diffOrder](db, "diff_orders")
				}})
				chmodDiffs, err := data.For(appChmodRO).Diff(ctx)
				if err != nil || len(chmodDiffs) != 0 {
					t.Fatalf("cold Diff on chmod 0400 SQLite file = %+v, %v (mode=ro must be set by readOnlyDSN)", chmodDiffs, err)
				}

				// Named shared-memory SQLite URI (file:<temp>/named-memory?mode=memory&cache=shared): Diff must preserve mode=memory, see the in-memory table, and never create a file on disk!
				memFile := filepath.Join(t.TempDir(), "named-memory")
				memURL := "file:" + memFile + "?mode=memory&cache=shared"
				memVars := map[string]string{"DB_DRIVER": "sqlite", "DB_URL": memURL}
				cMem := warptest.New(t, memVars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[diffOrder](db, "diff_orders")
				}})
				appMemDiff := warp.New(warp.ConfigFrom(memVars))
				appMemDiff.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[diffOrder](db, "diff_orders")
				}})
				memDiffs, err := data.For(appMemDiff).Diff(ctx)
				if err != nil || len(memDiffs) != 0 {
					t.Fatalf("cold Diff on named shared-memory SQLite URI = %+v, %v", memDiffs, err)
				}
				if _, err := os.Stat(memFile); !os.IsNotExist(err) {
					t.Fatalf("cold Diff on named shared-memory SQLite URI created disk file %s", memFile)
				}
				cMem.App.Stop(ctx)
			}

			// 0b. Fresh empty database on all three engines: reports migrations as "none (baselined at start)" and tables as "missing".
			freshVars := eng.vars(t)
			appFresh := warp.New(warp.ConfigFrom(freshVars))
			appFresh.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
				db := data.For(app)
				db.Migrate(data.Migration{
					Name:  "2026_01_rename_old",
					Steps: []data.Step{data.RenameColumn("diff_orders", "old_total", "total")},
				})
				data.NewStore[diffOrder](db, "diff_orders")
			}})
			freshDiffs, err := data.For(appFresh).Diff(ctx)
			if err != nil {
				t.Fatalf("Diff on fresh DB: %v", err)
			}
			wantFresh := []data.Difference{
				{Table: "_warp_migrations", Item: "2026_01_rename_old", Database: "none (baselined at start)", Model: "migration"},
				{Table: "diff_orders", Item: "table", Database: "missing", Model: "table"},
			}
			if !reflect.DeepEqual(freshDiffs, wantFresh) {
				t.Fatalf("Diff on fresh DB =\n%+v\nwant\n%+v", freshDiffs, wantFresh)
			}
			// Starting the app baselines the fresh DB, after which Diff reports 0 differences.
			cFresh := warptest.New(t, freshVars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
				db := data.For(app)
				db.Migrate(data.Migration{
					Name:  "2026_01_rename_old",
					Steps: []data.Step{data.RenameColumn("diff_orders", "old_total", "total")},
				})
				data.NewStore[diffOrder](db, "diff_orders")
			}})
			cFresh.App.Stop(ctx)
			afterFreshDiffs, err := data.For(appFresh).Diff(ctx)
			if err != nil || len(afterFreshDiffs) != 0 {
				t.Fatalf("Diff on baselined DB = %+v, %v", afterFreshDiffs, err)
			}

			// 1. Start V1 app to create diff_categories, diff_tags, and diff_products (with V1 schema: price TEXT, legacy_code TEXT, no sku, no unique index on name).
			c1 := warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
				db := data.For(app)
				data.NewStore[diffCategory](db, "diff_categories")
				data.NewStore[diffTag](db, "diff_tags")
				data.NewStore[diffProductV1](db, "diff_products")
			}})
			db1 := data.For(c1.App)
			legacyType := eng.textType
			switch eng.name {
			case "sqlite", "postgres":
				if _, err := db1.Exec(ctx, `CREATE UNIQUE INDEX "diff_products_legacy_code_unique" ON "diff_products" ("legacy_code")`); err != nil {
					t.Fatal(err)
				}
			case "mysql":
				legacyType = "VARCHAR(255)"
				if _, err := db1.Exec(ctx, "ALTER TABLE `diff_products` MODIFY `legacy_code` VARCHAR(255) NOT NULL DEFAULT ''"); err != nil {
					t.Fatal(err)
				}
				if _, err := db1.Exec(ctx, "CREATE UNIQUE INDEX `diff_products_legacy_code_unique` ON `diff_products` (`legacy_code`)"); err != nil {
					t.Fatal(err)
				}
			}
			c1.App.Stop(ctx)

			// 2. Compare V1 database against V2 app (exact row slice check!).
			appV2 := warp.New(warp.ConfigFrom(vars))
			appV2.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
				db := data.For(app)
				db.Migrate(data.Migration{
					Name:  "2026_01_drop_legacy",
					Steps: []data.Step{data.DropColumn("diff_products", "legacy_code")},
				})
				data.NewStore[diffCategory](db, "diff_categories")
				data.NewStore[diffTag](db, "diff_tags")
				data.NewStore[diffProduct](db, "diff_products")
				data.NewStore[diffOrder](db, "diff_orders")
			}})
			diffs, err := data.For(appV2).Diff(ctx)
			if err != nil {
				t.Fatalf("Diff V1 vs V2: %v", err)
			}
			wantV2 := []data.Difference{
				{Table: "_warp_migrations", Item: "2026_01_drop_legacy", Database: "missing", Model: "migration"},
				{Table: "diff_products", Item: "price", Database: eng.textType, Model: eng.floatType},
				{Table: "diff_products", Item: "sku", Database: "missing", Model: eng.textType + " NOT NULL"},
				{Table: "diff_products", Item: "category_id", Database: "missing", Model: eng.intType},
				{Table: "diff_products", Item: "legacy_code", Database: legacyType, Model: "not in model"},
				{Table: "diff_products", Item: "diff_products_name_unique", Database: "missing", Model: "unique index"},
				{Table: "diff_products", Item: "diff_products_legacy_code_unique", Database: "unique index", Model: "not in model"},
				{Table: "diff_orders", Item: "table", Database: "missing", Model: "table"},
				{Table: "diff_products_diff_tags", Item: "table", Database: "missing", Model: "table"},
			}
			if eng.name == "mysql" {
				// On MySQL, V1 diff_products.name was non-unique (LONGTEXT), while V2 diff_products.name is unique (VARCHAR(255)).
				wantV2 = []data.Difference{
					{Table: "_warp_migrations", Item: "2026_01_drop_legacy", Database: "missing", Model: "migration"},
					{Table: "diff_products", Item: "name", Database: "LONGTEXT", Model: "VARCHAR(255)"},
					{Table: "diff_products", Item: "price", Database: eng.textType, Model: eng.floatType},
					{Table: "diff_products", Item: "sku", Database: "missing", Model: eng.textType + " NOT NULL"},
					{Table: "diff_products", Item: "category_id", Database: "missing", Model: eng.intType},
					{Table: "diff_products", Item: "legacy_code", Database: legacyType, Model: "not in model"},
					{Table: "diff_products", Item: "diff_products_name_unique", Database: "missing", Model: "unique index"},
					{Table: "diff_products", Item: "diff_products_legacy_code_unique", Database: "unique index", Model: "not in model"},
					{Table: "diff_orders", Item: "table", Database: "missing", Model: "table"},
					{Table: "diff_products_diff_tags", Item: "table", Database: "missing", Model: "table"},
				}
			}
			if !reflect.DeepEqual(diffs, wantV2) {
				t.Fatalf("Diff V1 vs V2 =\n%s\nwant:\n%s", data.FormatDiff(diffs), data.FormatDiff(wantV2))
			}

			// 3. Nullability mismatches in BOTH directions (C2), migration drift cases (not in db.Migrate, changed steps, out-of-order, part-run), and structural relation drift (I1 & C3):
			t.Run("nullability both directions and migration drift", func(t *testing.T) {
				nVars := eng.vars(t)
				type priceNull struct {
					data.Record
					Price *float64 `json:"price"`
				}
				type priceNotNull struct {
					data.Record
					Price float64 `json:"price"`
				}
				// Start with nullable price (*float64) and two applied migrations m1, m2.
				m1 := data.Migration{Name: "m1", Steps: []data.Step{data.DropColumn("null_items", "old1")}}
				m2 := data.Migration{Name: "m2", Steps: []data.Step{data.DropColumn("null_items", "old2")}}
				cN1 := warptest.New(t, nVars, data.Module(), moduleFunc{"n", func(app *warp.App) {
					db := data.For(app)
					db.Migrate(m1, m2)
					data.NewStore[priceNull](db, "null_items")
				}})
				cN1.App.Stop(ctx)

				// Inspect with non-nullable price (float64), m1 edited, m2 omitted:
				appToNotNull := warp.New(warp.ConfigFrom(nVars))
				appToNotNull.Use(data.Module(), moduleFunc{"n", func(app *warp.App) {
					db := data.For(app)
					db.Migrate(data.Migration{Name: "m1", Steps: []data.Step{data.DropColumn("null_items", "different")}})
					data.NewStore[priceNotNull](db, "null_items")
				}})
				gotN1, err := data.For(appToNotNull).Diff(ctx)
				if err != nil {
					t.Fatal(err)
				}
				wantN1 := []data.Difference{
					{Table: "_warp_migrations", Item: "m1", Database: "changed steps", Model: "migration"},
					{Table: "_warp_migrations", Item: "m2", Database: "applied", Model: "not in db.Migrate"},
					{Table: "null_items", Item: "price", Database: eng.floatType, Model: eng.floatType + " NOT NULL"},
				}
				if !reflect.DeepEqual(gotN1, wantN1) {
					t.Fatalf("Diff nullable DB vs non-nullable model =\n%+v\nwant\n%+v", gotN1, wantN1)
				}

				// Inspect with m2, m1 out of order:
				appOutOrder := warp.New(warp.ConfigFrom(nVars))
				appOutOrder.Use(data.Module(), moduleFunc{"n", func(app *warp.App) {
					db := data.For(app)
					db.Migrate(m2, m1)
					data.NewStore[priceNull](db, "null_items")
				}})
				gotOrder, err := data.For(appOutOrder).Diff(ctx)
				if err != nil {
					t.Fatal(err)
				}
				wantOrder := []data.Difference{
					{Table: "_warp_migrations", Item: "m1", Database: "applied #1", Model: "listed #2 in db.Migrate"},
					{Table: "_warp_migrations", Item: "m2", Database: "applied #2", Model: "listed #1 in db.Migrate"},
				}
				if !reflect.DeepEqual(gotOrder, wantOrder) {
					t.Fatalf("Diff out-of-order migrations =\n%+v\nwant\n%+v", gotOrder, wantOrder)
				}

				// Opposite nullability direction: start with non-nullable price (float64) and inspect with nullable (*float64).
				nVars2 := eng.vars(t)
				cN2 := warptest.New(t, nVars2, data.Module(), moduleFunc{"n", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[priceNotNull](db, "null_items")
				}})
				cN2.App.Stop(ctx)
				appToNull := warp.New(warp.ConfigFrom(nVars2))
				appToNull.Use(data.Module(), moduleFunc{"n", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[priceNull](db, "null_items")
				}})
				gotN2, err := data.For(appToNull).Diff(ctx)
				if err != nil {
					t.Fatal(err)
				}
				wantN2 := []data.Difference{
					{Table: "null_items", Item: "price", Database: eng.floatType + " NOT NULL", Model: eng.floatType},
				}
				if !reflect.DeepEqual(gotN2, wantN2) {
					t.Fatalf("Diff non-nullable DB vs nullable model =\n%+v\nwant\n%+v", gotN2, wantN2)
				}

				// R2-M1 (diff.go:333): a column whose type AND nullability BOTH differ (e.g. TEXT NOT NULL in DB against nullable *float64 in model):
				type priceTextNotNull struct {
					data.Record
					Price string `json:"price"`
				}
				nVars3 := eng.vars(t)
				cN3 := warptest.New(t, nVars3, data.Module(), moduleFunc{"n", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[priceTextNotNull](db, "null_items")
				}})
				cN3.App.Stop(ctx)
				appTypeAndNull := warp.New(warp.ConfigFrom(nVars3))
				appTypeAndNull.Use(data.Module(), moduleFunc{"n", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[priceNull](db, "null_items")
				}})
				gotN3, err := data.For(appTypeAndNull).Diff(ctx)
				if err != nil {
					t.Fatal(err)
				}
				wantN3 := []data.Difference{
					{Table: "null_items", Item: "price", Database: eng.textType + " NOT NULL", Model: eng.floatType},
				}
				if !reflect.DeepEqual(gotN3, wantN3) {
					t.Fatalf("Diff type+nullability mismatch =\n%+v\nwant\n%+v", gotN3, wantN3)
				}
			})

			// 4. Structural relation checks (I1, C3, and R2-M1): belongs_to missing FK, wrong FK target/ON DELETE, extra FK on model column and on extra column, join table column types (both NOT NULL and nullable)/FKs (missing and wrong ON DELETE)/unique/extra NOT NULL col, and MySQL deleted_flag & collation.
			t.Run("structural relation and join table drift", func(t *testing.T) {
				relVars := eng.vars(t)
				type relPlainProd struct {
					data.Record
					Name       string `json:"name" warp:"required,unique"`
					CategoryID *int64 `json:"category_id"`
				}
				type relFKProd struct {
					data.Record
					Name       string  `json:"name" warp:"required,unique"`
					CategoryID *int64  `json:"category_id" data:"belongs_to=diff_categories"`
					TagIDs     []int64 `json:"tag_ids" data:"many_to_many=diff_tags"`
				}
				// Start with plain *int64 category_id (no FK) and no join table:
				cR1 := warptest.New(t, relVars, data.Module(), moduleFunc{"r", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[diffCategory](db, "diff_categories")
					data.NewStore[diffTag](db, "diff_tags")
					data.NewStore[relPlainProd](db, "diff_products")
				}})
				// Create a broken join table diff_products_diff_tags where diff_product_id is VARCHAR(32) NOT NULL (wrong type, NOT NULL matches: R2-M1 relations.go:836) and diff_tag_id is nullable VARCHAR(32) (both type and nullability differ), no FKs, no unique index, and an extra NOT NULL column with no default!
				dbR1 := data.For(cR1.App)
				if _, err := dbR1.Exec(ctx, "CREATE TABLE diff_products_diff_tags (diff_product_id VARCHAR(32) NOT NULL, diff_tag_id VARCHAR(32), bad_extra VARCHAR(16) NOT NULL)"); err != nil {
					t.Fatal(err)
				}
				cR1.App.Stop(ctx)

				appRelFK := warp.New(warp.ConfigFrom(relVars))
				appRelFK.Use(data.Module(), moduleFunc{"r", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[diffCategory](db, "diff_categories")
					data.NewStore[diffTag](db, "diff_tags")
					data.NewStore[relFKProd](db, "diff_products")
				}})
				relDiffs, err := data.For(appRelFK).Diff(ctx)
				if err != nil {
					t.Fatal(err)
				}
				vc32 := "VARCHAR(32)"
				vc16 := "VARCHAR(16)"
				if eng.name == "postgres" {
					vc32 = "CHARACTER VARYING(32)"
					vc16 = "CHARACTER VARYING(16)"
				}
				wantRelDiffs := []data.Difference{
					{Table: "diff_products", Item: "category_id", Database: "no foreign key", Model: "REFERENCES diff_categories (id) ON DELETE RESTRICT"},
					{Table: "diff_products_diff_tags", Item: "diff_product_id", Database: vc32, Model: eng.intType},
					{Table: "diff_products_diff_tags", Item: "diff_tag_id", Database: vc32, Model: eng.intType + " NOT NULL"},
					{Table: "diff_products_diff_tags", Item: "bad_extra", Database: vc16 + " NOT NULL", Model: "not in model"},
					{Table: "diff_products_diff_tags", Item: "diff_product_id", Database: "no foreign key", Model: "REFERENCES diff_products (id) ON DELETE CASCADE"},
					{Table: "diff_products_diff_tags", Item: "diff_tag_id", Database: "no foreign key", Model: "REFERENCES diff_tags (id) ON DELETE CASCADE"},
					{Table: "diff_products_diff_tags", Item: "diff_products_diff_tags_unique", Database: "missing", Model: "unique index"},
				}
				if !reflect.DeepEqual(relDiffs, wantRelDiffs) {
					t.Fatalf("Diff structural relation drift =\n%s\nwant:\n%s", data.FormatDiff(relDiffs), data.FormatDiff(wantRelDiffs))
				}

				// R2-M1 (diff.go:456, diff.go:480, relations.go:942):
				// - belongs_to FK with wrong ON DELETE (ON DELETE CASCADE instead of ON DELETE RESTRICT)
				// - extra column not in model that has a foreign key (t.col(name) == nil)
				// - join table FK with wrong ON DELETE (ON DELETE RESTRICT instead of ON DELETE CASCADE)
				relVarsWrongFK := eng.vars(t)
				cWrongFK := warptest.New(t, relVarsWrongFK, data.Module(), moduleFunc{"r", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[diffCategory](db, "diff_categories")
					data.NewStore[diffTag](db, "diff_tags")
				}})
				dbWFK := data.For(cWrongFK.App)
				switch eng.name {
				case "sqlite":
					if _, err := dbWFK.Exec(ctx, `CREATE TABLE "diff_products" ("id" INTEGER PRIMARY KEY, "created_at" TEXT NOT NULL DEFAULT '', "updated_at" TEXT NOT NULL DEFAULT '', "name" TEXT NOT NULL DEFAULT '', "category_id" INTEGER REFERENCES "diff_categories" ("id") ON DELETE CASCADE, "orphan_fk_id" INTEGER REFERENCES "diff_categories" ("id") ON DELETE RESTRICT)`); err != nil {
						t.Fatal(err)
					}
					if _, err := dbWFK.Exec(ctx, `CREATE UNIQUE INDEX "diff_products_name_unique" ON "diff_products" ("name")`); err != nil {
						t.Fatal(err)
					}
					if _, err := dbWFK.Exec(ctx, `CREATE TABLE "diff_products_diff_tags" ("diff_product_id" INTEGER NOT NULL REFERENCES "diff_products" ("id") ON DELETE RESTRICT, "diff_tag_id" INTEGER NOT NULL REFERENCES "diff_tags" ("id") ON DELETE CASCADE, UNIQUE ("diff_product_id", "diff_tag_id"))`); err != nil {
						t.Fatal(err)
					}
				case "postgres":
					if _, err := dbWFK.Exec(ctx, `CREATE TABLE "diff_products" ("id" BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY, "created_at" TIMESTAMPTZ NOT NULL DEFAULT '0001-01-01T00:00:00Z', "updated_at" TIMESTAMPTZ NOT NULL DEFAULT '0001-01-01T00:00:00Z', "name" TEXT COLLATE "pg_c_utf8" NOT NULL DEFAULT '', "category_id" BIGINT REFERENCES "diff_categories" ("id") ON DELETE CASCADE, "orphan_fk_id" BIGINT REFERENCES "diff_categories" ("id") ON DELETE RESTRICT)`); err != nil {
						t.Fatal(err)
					}
					if _, err := dbWFK.Exec(ctx, `CREATE UNIQUE INDEX "diff_products_name_unique" ON "diff_products" ("name")`); err != nil {
						t.Fatal(err)
					}
					if _, err := dbWFK.Exec(ctx, `CREATE TABLE "diff_products_diff_tags" ("diff_product_id" BIGINT NOT NULL REFERENCES "diff_products" ("id") ON DELETE RESTRICT, "diff_tag_id" BIGINT NOT NULL REFERENCES "diff_tags" ("id") ON DELETE CASCADE, UNIQUE ("diff_product_id", "diff_tag_id"))`); err != nil {
						t.Fatal(err)
					}
				case "mysql":
					if _, err := dbWFK.Exec(ctx, "CREATE TABLE `diff_products` (`id` BIGINT AUTO_INCREMENT PRIMARY KEY, `created_at` DATETIME(6) NOT NULL DEFAULT '0001-01-01 00:00:00.000000', `updated_at` DATETIME(6) NOT NULL DEFAULT '0001-01-01 00:00:00.000000', `name` VARCHAR(255) NOT NULL DEFAULT '', `category_id` BIGINT, `orphan_fk_id` BIGINT, UNIQUE KEY `diff_products_name_unique` (`name`), FOREIGN KEY (`category_id`) REFERENCES `diff_categories` (`id`) ON DELETE CASCADE, FOREIGN KEY (`orphan_fk_id`) REFERENCES `diff_categories` (`id`) ON DELETE RESTRICT) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin"); err != nil {
						t.Fatal(err)
					}
					if _, err := dbWFK.Exec(ctx, "CREATE TABLE `diff_products_diff_tags` (`diff_product_id` BIGINT NOT NULL, `diff_tag_id` BIGINT NOT NULL, UNIQUE KEY `diff_products_diff_tags_unique` (`diff_product_id`, `diff_tag_id`), FOREIGN KEY (`diff_product_id`) REFERENCES `diff_products` (`id`) ON DELETE RESTRICT, FOREIGN KEY (`diff_tag_id`) REFERENCES `diff_tags` (`id`) ON DELETE CASCADE) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin"); err != nil {
						t.Fatal(err)
					}
				}
				cWrongFK.App.Stop(ctx)

				appWrongFK := warp.New(warp.ConfigFrom(relVarsWrongFK))
				appWrongFK.Use(data.Module(), moduleFunc{"r", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[diffCategory](db, "diff_categories")
					data.NewStore[diffTag](db, "diff_tags")
					data.NewStore[relFKProd](db, "diff_products")
				}})
				wrongFKDiffs, err := data.For(appWrongFK).Diff(ctx)
				if err != nil {
					t.Fatal(err)
				}
				wantWrongFKDiffs := []data.Difference{
					{Table: "diff_products", Item: "orphan_fk_id", Database: eng.intType, Model: "not in model"},
					{Table: "diff_products", Item: "category_id", Database: "REFERENCES diff_categories (id) ON DELETE CASCADE", Model: "REFERENCES diff_categories (id) ON DELETE RESTRICT"},
					{Table: "diff_products", Item: "orphan_fk_id", Database: "REFERENCES diff_categories (id) ON DELETE RESTRICT", Model: "no foreign key"},
					{Table: "diff_products_diff_tags", Item: "diff_product_id", Database: "REFERENCES diff_products (id) ON DELETE RESTRICT", Model: "REFERENCES diff_products (id) ON DELETE CASCADE"},
				}
				if !reflect.DeepEqual(wrongFKDiffs, wantWrongFKDiffs) {
					t.Fatalf("Diff wrong/orphan FKs =\n%s\nwant:\n%s", data.FormatDiff(wrongFKDiffs), data.FormatDiff(wantWrongFKDiffs))
				}

				// Now start a valid FK app on a fresh DB, then inspect with relPlainProd (extra FK in DB on a kept column that model no longer tags belongs_to):
				relVars2 := eng.vars(t)
				cR2 := warptest.New(t, relVars2, data.Module(), moduleFunc{"r", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[diffCategory](db, "diff_categories")
					data.NewStore[diffTag](db, "diff_tags")
					data.NewStore[relFKProd](db, "diff_products")
				}})
				cR2.App.Stop(ctx)
				appPlain := warp.New(warp.ConfigFrom(relVars2))
				appPlain.Use(data.Module(), moduleFunc{"r", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[diffCategory](db, "diff_categories")
					data.NewStore[diffTag](db, "diff_tags")
					data.NewStore[relPlainProd](db, "diff_products")
				}})
				// R2-M1 (diff.go:134): verify via TestingDiffHook that cold Diff runs inside a ReadOnly transaction on PostgreSQL and MySQL!
				roTxChecked := false
				data.TestingDiffHook(func(ctx context.Context, q interface {
					ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
					QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
				}) error {
					switch eng.name {
					case "sqlite":
						_, err := q.ExecContext(ctx, `DELETE FROM "diff_categories" WHERE 1 = 0`)
						if err == nil || !strings.Contains(strings.ToLower(err.Error()), "readonly") {
							t.Errorf("SQLite Diff write inside mode=ro connection = %v, want readonly database error", err)
						}
						roTxChecked = true
					case "postgres":
						var val string
						if err := q.QueryRowContext(ctx, "SHOW transaction_read_only").Scan(&val); err != nil {
							return err
						}
						if val != "on" {
							t.Errorf("PostgreSQL Diff transaction_read_only = %q, want \"on\"", val)
						}
						roTxChecked = true
					case "mysql":
						_, err := q.ExecContext(ctx, "DELETE FROM `diff_categories` WHERE 1 = 0")
						if err == nil || !strings.Contains(strings.ToUpper(err.Error()), "READ ONLY") {
							t.Errorf("MySQL Diff write inside ReadOnly tx = %v, want Error 1792 READ ONLY transaction", err)
						}
						roTxChecked = true
					}
					return nil
				})
				extraFKDiffs, err := data.For(appPlain).Diff(ctx)
				data.TestingDiffHook(nil)
				if err != nil {
					t.Fatal(err)
				}
				if !roTxChecked {
					t.Fatalf("expected TestingDiffHook to verify read-only mode on %s", eng.name)
				}
				wantExtraFK := []data.Difference{
					{Table: "diff_products", Item: "category_id", Database: "REFERENCES diff_categories (id) ON DELETE RESTRICT", Model: "no foreign key"},
				}
				if !reflect.DeepEqual(extraFKDiffs, wantExtraFK) {
					t.Fatalf("Diff extra FK in DB =\n%+v\nwant\n%+v", extraFKDiffs, wantExtraFK)
				}

				if eng.name == "mysql" {
					// On MySQL: test missing deleted_flag on a SoftRecord table (R2-M2: exact my.deletedFlagDef() format), wrong collation on a text column, and part-run migration ("step 1 of 2").
					myVars := eng.vars(t)
					type softItem struct {
						data.SoftRecord
						Name string `json:"name" warp:"required,unique"`
					}
					cMy := warptest.New(t, myVars, data.Module(), moduleFunc{"m", func(app *warp.App) {
						db := data.For(app)
						data.NewStore[diffCategory](db, "soft_items")
					}})
					dbMy := data.For(cMy.App)
					if _, err := dbMy.Exec(ctx, "ALTER TABLE `soft_items` MODIFY `name` VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci NOT NULL DEFAULT ''"); err != nil {
						t.Fatal(err)
					}
					if _, err := dbMy.Exec(ctx, "CREATE TABLE `_warp_migrations` (`seq` INTEGER NOT NULL, `name` VARCHAR(255) PRIMARY KEY, `applied_at` DATETIME(6) NOT NULL, `steps_done` INTEGER NOT NULL DEFAULT 0, `steps_total` INTEGER NOT NULL DEFAULT 0, `digest` TEXT NOT NULL, `in_flight` TEXT NOT NULL, `baseline` TINYINT(1) NOT NULL DEFAULT 0)"); err != nil {
						t.Fatal(err)
					}
					if _, err := dbMy.Exec(ctx, "INSERT INTO `_warp_migrations` (`seq`, `name`, `applied_at`, `steps_done`, `steps_total`, `digest`, `in_flight`, `baseline`) VALUES (1, '2026_01_part', '2026-01-01 00:00:00', 1, 2, '', '', 0)"); err != nil {
						t.Fatal(err)
					}
					cMy.App.Stop(ctx)

					appMySoft := warp.New(warp.ConfigFrom(myVars))
					appMySoft.Use(data.Module(), moduleFunc{"m", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{
							Name: "2026_01_part",
							Steps: []data.Step{
								data.DropColumn("soft_items", "c1"),
								data.DropColumn("soft_items", "c2"),
							},
						})
						data.NewStore[softItem](db, "soft_items")
					}})
					myDiffs, err := data.For(appMySoft).Diff(ctx)
					if err != nil {
						t.Fatal(err)
					}
					wantMyDiffs := []data.Difference{
						{Table: "_warp_migrations", Item: "2026_01_part", Database: "step 1 of 2", Model: "migration"},
						{Table: "soft_items", Item: "deleted_at", Database: "missing", Model: "DATETIME(6)"},
						{Table: "soft_items", Item: "name", Database: "COLLATE utf8mb4_general_ci", Model: "COLLATE utf8mb4_0900_bin"},
						{Table: "soft_items", Item: "deleted_flag", Database: "missing", Model: "TINYINT AS (CASE WHEN `deleted_at` IS NULL THEN 0 ELSE NULL END) VIRTUAL"},
						{Table: "soft_items", Item: "soft_items_name_unique", Database: "index on (name)", Model: "unique index"},
					}
					if !reflect.DeepEqual(myDiffs, wantMyDiffs) {
						t.Fatalf("Diff MySQL soft_items/collation/part-run =\n%s\nwant:\n%s", data.FormatDiff(myDiffs), data.FormatDiff(wantMyDiffs))
					}
				}
			})

			// 5. Start a fully synced app and verify Diff returns 0 differences and FormatDiff prints "The database matches the app's records.\n".
			syncedVars := eng.vars(t)
			cSynced := warptest.New(t, syncedVars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
				db := data.For(app)
				data.NewStore[diffCategory](db, "diff_categories")
				data.NewStore[diffTag](db, "diff_tags")
				data.NewStore[diffProduct](db, "diff_products")
				data.NewStore[diffOrder](db, "diff_orders")
			}})
			syncedDiffs, err := data.For(cSynced.App).Diff(ctx)
			if err != nil {
				t.Fatalf("Diff on synced DB: %v", err)
			}
			if len(syncedDiffs) != 0 {
				t.Fatalf("Diff on synced DB = %+v, want empty:\n%s", syncedDiffs, data.FormatDiff(syncedDiffs))
			}
			if got := data.FormatDiff(syncedDiffs); got != "The database matches the app's records.\n" {
				t.Fatalf("FormatDiff(empty) = %q", got)
			}
			cSynced.App.Stop(ctx)
		})
	}
}
