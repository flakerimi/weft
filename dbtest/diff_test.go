package dbtest

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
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
			ctx := context.Background()

			// 0. For SQLite, a non-existent database file reports all tables as missing without creating the file or directory.
			if eng.name == "sqlite" {
				missingPath := filepath.Join(t.TempDir(), "nonexistent_dir", "missing.db")
				missingVars := env(missingPath)
				appMissing := warp.New(warp.ConfigFrom(missingVars))
				appMissing.Use(data.Module(), moduleFunc{"shop", func(app *warp.App) {
					db := data.For(app)
					data.NewStore[diffCategory](db, "diff_categories")
					data.NewStore[diffOrder](db, "diff_orders")
				}})
				var buf bytes.Buffer
				var mod warp.Differ
				for _, m := range []warp.Module{data.Module()} {
					_ = m
				}
				// Also test via data.For(appMissing).Diff(ctx) directly:
				diffs, err := data.For(appMissing).Diff(ctx)
				if err != nil {
					t.Fatalf("Diff on non-existent SQLite file: %v", err)
				}
				if len(diffs) != 2 || diffs[0].Table != "diff_categories" || diffs[0].Item != "table" || diffs[0].Database != "missing" || diffs[0].Model != "table" {
					t.Fatalf("Diff on non-existent SQLite file = %+v", diffs)
				}
				if _, err := os.Stat(filepath.Dir(missingPath)); !os.IsNotExist(err) {
					t.Fatalf("Diff created directory for non-existent SQLite file: %v", err)
				}
				_ = buf
				_ = mod
			}

			// 1. Start V1 app to create diff_categories, diff_tags, and diff_products (with V1 schema: price TEXT, legacy_code TEXT, no sku, no unique index on name).
			c1 := warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
				db := data.For(app)
				data.NewStore[diffCategory](db, "diff_categories")
				data.NewStore[diffTag](db, "diff_tags")
				data.NewStore[diffProductV1](db, "diff_products")
			}})
			// Also add an extra unique index warp made earlier on diff_products.legacy_code so Diff reports it as "not in model".
			db1 := data.For(c1.App)
			switch eng.name {
			case "sqlite", "postgres":
				if _, err := db1.Exec(ctx, `CREATE UNIQUE INDEX "diff_products_legacy_code_unique" ON "diff_products" ("legacy_code")`); err != nil {
					t.Fatal(err)
				}
			case "mysql":
				if _, err := db1.Exec(ctx, "ALTER TABLE `diff_products` MODIFY `legacy_code` VARCHAR(255) NOT NULL DEFAULT ''"); err != nil {
					t.Fatal(err)
				}
				if _, err := db1.Exec(ctx, "CREATE UNIQUE INDEX `diff_products_legacy_code_unique` ON `diff_products` (`legacy_code`)"); err != nil {
					t.Fatal(err)
				}
			}
			c1.App.Stop(ctx)

			// 2. Compare V1 database against V2 app (without migrating!):
			// V2 has:
			// - diff_categories (matches)
			// - diff_tags (matches)
			// - diff_products: price is float64 (REAL / DOUBLE PRECISION / DOUBLE) instead of TEXT, sku is missing, legacy_code is not in model, diff_products_name_unique is missing, diff_products_legacy_code_unique is not in model, category_id is missing, join table diff_products_diff_tags is missing
			// - diff_orders: table is missing
			// - migration "2026_01_drop_legacy": unapplied in _warp_migrations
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
			out := data.FormatDiff(diffs)
			for _, wantLine := range []string{
				"TABLE",
				"_warp_migrations", "2026_01_drop_legacy", "missing", "migration",
				"diff_products", "price",
				"diff_products", "sku", "missing",
				"diff_products", "category_id", "missing",
				"diff_products", "legacy_code", "not in model",
				"diff_products", "diff_products_name_unique", "missing", "unique index",
				"diff_products", "diff_products_legacy_code_unique", "unique index", "not in model",
				"diff_orders", "table", "missing", "table",
				"diff_products_diff_tags", "table", "missing", "table",
			} {
				if !strings.Contains(out, wantLine) {
					t.Fatalf("FormatDiff missing %q:\n%s", wantLine, out)
				}
			}

			// 3. Now start a fully synced app and verify Diff returns 0 differences and FormatDiff prints "The database matches the app's records.\n".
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
