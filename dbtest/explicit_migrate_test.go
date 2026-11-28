package dbtest

import (
	"context"
	"strings"
	"testing"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/warptest"
)

type migProductV1 struct {
	data.Record
	Name       string `json:"name" warp:"required"`
	LegacyCode string `json:"legacy_code" warp:"required"`
	OldSku     string `json:"old_sku" warp:"required,unique"`
}

type migOldNote struct {
	data.Record
	Body string `json:"body" warp:"required"`
}

type migLegacyLog struct {
	data.Record
	Entry string `json:"entry" warp:"required"`
}

type migProductV2 struct {
	data.Record
	Name  string `json:"name" warp:"required"`
	Sku   string `json:"sku" warp:"required,unique"`
	Price int64  `json:"price"`
}

type migNewNote struct {
	data.Record
	Body string `json:"body" warp:"required"`
}

func TestExplicitMigrationsAllEngines(t *testing.T) {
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

			// 1. V1 app creates tables and inserts initial data (including a NOT NULL column legacy_code without a default once we strip its default, or via raw DDL, plus old_sku and old_notes and legacy_logs).
			var prodsV1 *data.Store[migProductV1]
			var notesV1 *data.Store[migOldNote]
			var logsV1 *data.Store[migLegacyLog]
			c1 := warptest.New(t, vars, data.Module(), moduleFunc{"v1", func(app *warp.App) {
				db := data.For(app)
				prodsV1 = data.NewStore[migProductV1](db, "mig_products")
				notesV1 = data.NewStore[migOldNote](db, "mig_old_notes")
				logsV1 = data.NewStore[migLegacyLog](db, "mig_legacy_logs")
			}})
			db1 := data.For(c1.App)
			p1 := migProductV1{Name: "Kettle", LegacyCode: "L-100", OldSku: "SKU-KETTLE"}
			if err := prodsV1.Create(ctx, &p1); err != nil {
				t.Fatalf("v1 Create product: %v", err)
			}
			n1 := migOldNote{Body: "First note"}
			if err := notesV1.Create(ctx, &n1); err != nil {
				t.Fatalf("v1 Create note: %v", err)
			}
			l1 := migLegacyLog{Entry: "boot"}
			if err := logsV1.Create(ctx, &l1); err != nil {
				t.Fatalf("v1 Create log: %v", err)
			}
			// Add a raw NOT NULL column with no default to mig_products so that without DropColumn, V2 startup would refuse!
			switch vars["DB_DRIVER"] {
			case "sqlite", "postgres":
				if _, err := db1.Exec(ctx, `ALTER TABLE "mig_products" ADD COLUMN "strict_legacy" TEXT`); err != nil {
					t.Fatal(err)
				}
			case "mysql":
				if _, err := db1.Exec(ctx, "ALTER TABLE `mig_products` ADD COLUMN `strict_legacy` VARCHAR(64) NOT NULL"); err != nil {
					t.Fatal(err)
				}
			}
			if vars["DB_DRIVER"] == "postgres" {
				if _, err := db1.Exec(ctx, `UPDATE "mig_products" SET "strict_legacy" = 'x'`); err != nil {
					t.Fatal(err)
				}
				if _, err := db1.Exec(ctx, `ALTER TABLE "mig_products" ALTER COLUMN "strict_legacy" SET NOT NULL`); err != nil {
					t.Fatal(err)
				}
			}
			c1.App.Stop(ctx)

			migrations := []data.Migration{
				{
					Name: "2026_01_rename_and_drop_columns",
					Steps: []data.Step{
						data.RenameColumn("mig_products", "old_sku", "sku"),
						data.DropColumn("mig_products", "legacy_code"),
						data.DropColumn("mig_products", "strict_legacy"),
					},
				},
				{
					Name: "2026_02_rename_and_drop_tables",
					Steps: []data.Step{
						data.RenameTable("mig_old_notes", "mig_notes"),
						data.DropTable("mig_legacy_logs"),
					},
				},
			}

			// 2. V2 app registers db.Migrate and V2 stores: RenameColumn preserves SKU-KETTLE, DropColumn drops legacy_code and strict_legacy so new rows succeed, RenameTable preserves First note in mig_notes, and DropTable drops mig_legacy_logs.
			var prodsV2 *data.Store[migProductV2]
			var notesV2 *data.Store[migNewNote]
			c2 := warptest.New(t, vars, data.Module(), moduleFunc{"v2", func(app *warp.App) {
				db := data.For(app)
				db.Migrate(migrations...)
				prodsV2 = data.NewStore[migProductV2](db, "mig_products")
				notesV2 = data.NewStore[migNewNote](db, "mig_notes")
			}})
			gotP1, err := prodsV2.Get(ctx, p1.ID)
			if err != nil {
				t.Fatalf("v2 Get product: %v", err)
			}
			if gotP1.Name != "Kettle" || gotP1.Sku != "SKU-KETTLE" {
				t.Fatalf("v2 Get product = %+v, want Kettle / SKU-KETTLE", gotP1)
			}
			p2 := migProductV2{Name: "Toaster", Sku: "SKU-TOASTER", Price: 45}
			if err := prodsV2.Create(ctx, &p2); err != nil {
				t.Fatalf("v2 Create product after DropColumn: %v", err)
			}
			gotN1, err := notesV2.Get(ctx, n1.ID)
			if err != nil || gotN1.Body != "First note" {
				t.Fatalf("v2 Get renamed note = %+v, %v", gotN1, err)
			}
			c2.App.Stop(ctx)

			// 3. Starting V2 a second time skips already-applied migrations idempotently.
			c3 := warptest.New(t, vars, data.Module(), moduleFunc{"v2", func(app *warp.App) {
				db := data.For(app)
				db.Migrate(migrations...)
				prodsV2 = data.NewStore[migProductV2](db, "mig_products")
				notesV2 = data.NewStore[migNewNote](db, "mig_notes")
			}})
			if _, err := prodsV2.Get(ctx, p2.ID); err != nil {
				t.Fatalf("v2 second start Get product: %v", err)
			}
			c3.App.Stop(ctx)

			// 4. Removing an applied migration from db.Migrate stops Start with the exact drift message.
			appMissing := warp.New(warp.ConfigFrom(vars))
			appMissing.Use(data.Module(), moduleFunc{"v2", func(app *warp.App) {
				db := data.For(app)
				db.Migrate(migrations[0]) // 2026_02_rename_and_drop_tables omitted!
				data.NewStore[migProductV2](db, "mig_products")
				data.NewStore[migNewNote](db, "mig_notes")
			}})
			errMissing := appMissing.Start(ctx)
			wantMissing := `Migration "2026_02_rename_and_drop_tables" ran on this database but is not in the app; keep it in db.Migrate.`
			if errMissing == nil || !strings.Contains(errMissing.Error(), wantMissing) {
				t.Fatalf("Start with missing applied migration = %v, want %q", errMissing, wantMissing)
			}

			// 5. On SQLite and PostgreSQL, a multi-step migration where step 2 fails rolls back step 1 and is not recorded in _warp_migrations.
			if vars["DB_DRIVER"] == "sqlite" || vars["DB_DRIVER"] == "postgres" {
				appFail := warp.New(warp.ConfigFrom(vars))
				appFail.Use(data.Module(), moduleFunc{"v2", func(app *warp.App) {
					db := data.For(app)
					db.Migrate(
						migrations[0],
						migrations[1],
						data.Migration{
							Name: "2026_03_atomic_rollback",
							Steps: []data.Step{
								data.RenameColumn("mig_notes", "body", "content"),
								data.DropColumn("mig_notes", "no_such_column_ever"),
							},
						},
					)
					data.NewStore[migProductV2](db, "mig_products")
					data.NewStore[migNewNote](db, "mig_notes")
				}})
				if err := appFail.Start(ctx); err == nil {
					appFail.Stop(ctx)
					t.Fatal("expected failing step 2 in 2026_03_atomic_rollback to fail Start")
				}
				// Verify step 1 (RenameColumn body -> content) was rolled back so mig_notes still has column "body"!
				cAfter := warptest.New(t, vars, data.Module(), moduleFunc{"v2", func(app *warp.App) {
					db := data.For(app)
					db.Migrate(migrations...)
					data.NewStore[migProductV2](db, "mig_products")
					notesV2 = data.NewStore[migNewNote](db, "mig_notes")
				}})
				if got, err := notesV2.Get(ctx, n1.ID); err != nil || got.Body != "First note" {
					t.Fatalf("after rolled-back migration, Get note = %+v, %v", got, err)
				}
				cAfter.App.Stop(ctx)
			}
		})
	}
}
