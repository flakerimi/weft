package dbtest

import (
	"context"
	"strings"
	"sync"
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

type migNewNoteV3 struct {
	data.Record
	Content string `json:"content" warp:"required"`
}

type migPersonV1 struct {
	data.Record
	Name     string `json:"name" warp:"required"`
	FullName string `json:"full_name" warp:"required"`
}

type migPersonV2 struct {
	data.Record
	Name string `json:"name" warp:"required"`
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

			// 0. Call 1 (Baseline): A fresh, empty database with historical migrations starts cleanly by baselining _warp_migrations
			// (marking baseline=true without running steps), then additive sync creates the current schema; a second start succeeds,
			// and appending a new migration runs only the new migration!
			t.Run("fresh database baseline and second start", func(t *testing.T) {
				freshVars := eng.vars(t)
				var prods *data.Store[migProductV2]
				var notes *data.Store[migNewNote]
				cFresh := warptest.New(t, freshVars, data.Module(), moduleFunc{"v2", func(app *warp.App) {
					db := data.For(app)
					db.Migrate(migrations...)
					prods = data.NewStore[migProductV2](db, "mig_products")
					notes = data.NewStore[migNewNote](db, "mig_notes")
				}})
				p := migProductV2{Name: "Fresh Kettle", Sku: "SKU-FRESH", Price: 30}
				if err := prods.Create(ctx, &p); err != nil {
					t.Fatalf("fresh Create product: %v", err)
				}
				n := migNewNote{Body: "Fresh note"}
				if err := notes.Create(ctx, &n); err != nil {
					t.Fatalf("fresh Create note: %v", err)
				}
				var baselineCount int
				if err := data.For(cFresh.App).QueryRow(ctx, "SELECT count(*) FROM _warp_migrations WHERE baseline = "+boolLit(eng.name, true)).Scan(&baselineCount); err != nil {
					t.Fatalf("query baseline count: %v", err)
				}
				if baselineCount != 2 {
					t.Fatalf("baseline count = %d, want 2", baselineCount)
				}
				cFresh.App.Stop(ctx)

				// Second start on the baselined database succeeds idempotently.
				cFresh2 := warptest.New(t, freshVars, data.Module(), moduleFunc{"v2", func(app *warp.App) {
					db := data.For(app)
					db.Migrate(migrations...)
					prods = data.NewStore[migProductV2](db, "mig_products")
					notes = data.NewStore[migNewNote](db, "mig_notes")
				}})
				cFresh2.App.Stop(ctx)

				// Appending a 3rd migration to the baselined database runs only the 3rd migration (with baseline=false).
				var notesV3 *data.Store[migNewNoteV3]
				cFresh3 := warptest.New(t, freshVars, data.Module(), moduleFunc{"v3", func(app *warp.App) {
					db := data.For(app)
					db.Migrate(append(migrations, data.Migration{
						Name:  "2026_03_rename_note_body",
						Steps: []data.Step{data.RenameColumn("mig_notes", "body", "content")},
					})...)
					data.NewStore[migProductV2](db, "mig_products")
					notesV3 = data.NewStore[migNewNoteV3](db, "mig_notes")
				}})
				gotN, err := notesV3.Get(ctx, n.ID)
				if err != nil || gotN.Content != "Fresh note" {
					t.Fatalf("v3 Get note after appended migration = %+v, %v", gotN, err)
				}
				cFresh3.App.Stop(ctx)
			})

			// 1. V1 app creates tables and inserts initial data (populated legacy database is migrated, NOT baselined).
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

			// 4b. Call 7 (Out-of-order migration refusal): Swapping two applied migrations reports the exact order refusal.
			appOrder := warp.New(warp.ConfigFrom(vars))
			appOrder.Use(data.Module(), moduleFunc{"v2", func(app *warp.App) {
				db := data.For(app)
				db.Migrate(migrations[1], migrations[0])
				data.NewStore[migProductV2](db, "mig_products")
				data.NewStore[migNewNote](db, "mig_notes")
			}})
			errOrder := appOrder.Start(ctx)
			wantOrder := `migration "2026_01_rename_and_drop_columns" ran before "2026_02_rename_and_drop_tables" on this database; keep db.Migrate in the order they ran.`
			if errOrder == nil || !strings.Contains(errOrder.Error(), wantOrder) {
				t.Fatalf("Start with out-of-order migrations = %v, want %q", errOrder, wantOrder)
			}

			// 4c. Call 4 (Immutability digest): Changing an applied migration's steps stops Start naming the migration and saying to add a new migration instead.
			appEdited := warp.New(warp.ConfigFrom(vars))
			appEdited.Use(data.Module(), moduleFunc{"v2", func(app *warp.App) {
				db := data.For(app)
				db.Migrate(
					migrations[0],
					data.Migration{
						Name:  "2026_02_rename_and_drop_tables",
						Steps: []data.Step{data.RenameTable("mig_old_notes", "mig_notes")}, // DropTable removed!
					},
				)
				data.NewStore[migProductV2](db, "mig_products")
				data.NewStore[migNewNote](db, "mig_notes")
			}})
			errEdited := appEdited.Start(ctx)
			if errEdited == nil || !strings.Contains(errEdited.Error(), `"2026_02_rename_and_drop_tables"`) || !strings.Contains(errEdited.Error(), "new migration") {
				t.Fatalf("Start with edited applied migration = %v", errEdited)
			}

			// 5. On SQLite and PostgreSQL, a multi-step migration where step 2 fails rolls back step 1 and is not recorded in _warp_migrations.
			if vars["DB_DRIVER"] == "sqlite" || vars["DB_DRIVER"] == "postgres" {
				appFail := warp.New(warp.ConfigFrom(vars))
				appFail.Use(data.Module(), moduleFunc{"v3", func(app *warp.App) {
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
					data.NewStore[migNewNoteV3](db, "mig_notes")
				}})
				errFail := appFail.Start(ctx)
				if errFail == nil || !strings.Contains(errFail.Error(), "or the database if it was changed by hand") {
					if errFail == nil {
						appFail.Stop(ctx)
					}
					t.Fatalf("expected failing step 2 in 2026_03_atomic_rollback to fail Start with hand-changed note, got: %v", errFail)
				}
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

			// 6. Call 3 (MySQL per-step recording and resume): Test both the rename case and the swap case (DropColumn(name), RenameColumn(full_name->name), bad step 3).
			if vars["DB_DRIVER"] == "mysql" {
				t.Run("mysql partial failure and resume", func(t *testing.T) {
					swapVars := eng.vars(t)
					var pV1 *data.Store[migPersonV1]
					cSwap1 := warptest.New(t, swapVars, data.Module(), moduleFunc{"p1", func(app *warp.App) {
						db := data.For(app)
						pV1 = data.NewStore[migPersonV1](db, "mig_people")
					}})
					ada := migPersonV1{Name: "Ada", FullName: "Ada Lovelace"}
					if err := pV1.Create(ctx, &ada); err != nil {
						t.Fatal(err)
					}
					cSwap1.App.Stop(ctx)

					// Attempt migration where steps 1 and 2 succeed (DropColumn name, RenameColumn full_name -> name) and step 3 fails.
					appSwapFail := warp.New(warp.ConfigFrom(swapVars))
					appSwapFail.Use(data.Module(), moduleFunc{"p2", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{
							Name: "2026_01_swap_name",
							Steps: []data.Step{
								data.DropColumn("mig_people", "name"),
								data.RenameColumn("mig_people", "full_name", "name"),
								data.DropColumn("mig_people", "ghost_col"),
							},
						})
						data.NewStore[migPersonV2](db, "mig_people")
					}})
					errSwap := appSwapFail.Start(ctx)
					wantSwapErr := `migration "2026_01_swap_name" stopped after step 2 of 3 on MySQL; steps 1..2 ran and are recorded, so fix step 3 in db.Migrate and start again.`
					if errSwap == nil || !strings.Contains(errSwap.Error(), wantSwapErr) {
						t.Fatalf("MySQL partial failure Start = %v, want %q", errSwap, wantSwapErr)
					}

					// Fix step 3 (replace ghost_col drop with a real drop or remove it) and restart: must resume after step 2 without re-running DropColumn(name), preserving "Ada Lovelace"!
					var pV2 *data.Store[migPersonV2]
					cSwapOk := warptest.New(t, swapVars, data.Module(), moduleFunc{"p2", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{
							Name: "2026_01_swap_name",
							Steps: []data.Step{
								data.DropColumn("mig_people", "name"),
								data.RenameColumn("mig_people", "full_name", "name"),
							},
						})
						pV2 = data.NewStore[migPersonV2](db, "mig_people")
					}})
					gotAda, err := pV2.Get(ctx, ada.ID)
					if err != nil || gotAda.Name != "Ada Lovelace" {
						t.Fatalf("after MySQL resume, Get Ada = %+v, %v (want Ada Lovelace)", gotAda, err)
					}
					cSwapOk.App.Stop(ctx)

					// Call 22:55 (Boundary: stop after DDL commits and before steps_done update, for a rename, a drop, and an ambiguous state):
					// 1) Rename boundary + Drop boundary:
					boundVars := eng.vars(t)
					cBound1 := warptest.New(t, boundVars, data.Module(), moduleFunc{"p1", func(app *warp.App) {
						db := data.For(app)
						pV1 = data.NewStore[migPersonV1](db, "mig_people")
					}})
					grace := migPersonV1{Name: "Grace", FullName: "Grace Hopper"}
					if err := pV1.Create(ctx, &grace); err != nil {
						t.Fatal(err)
					}
					// Also add an extra column temp_tag so we can test DropColumn boundary!
					if _, err := data.For(cBound1.App).Exec(ctx, "ALTER TABLE `mig_people` ADD COLUMN `temp_tag` VARCHAR(32) NOT NULL DEFAULT ''"); err != nil {
						t.Fatal(err)
					}
					cBound1.App.Stop(ctx)

					// Crash right after step 1 (DropColumn temp_tag) commits, before steps_done is updated!
					data.SetMigrationStepHook(func(migName string, stepNum int) error {
						if migName == "2026_01_boundary" && stepNum == 1 {
							return context.Canceled
						}
						return nil
					})
					appCrash1 := warp.New(warp.ConfigFrom(boundVars))
					appCrash1.Use(data.Module(), moduleFunc{"p2", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{
							Name: "2026_01_boundary",
							Steps: []data.Step{
								data.DropColumn("mig_people", "temp_tag"),
								data.DropColumn("mig_people", "name"),
								data.RenameColumn("mig_people", "full_name", "name"),
							},
						})
						data.NewStore[migPersonV2](db, "mig_people")
					}})
					if err := appCrash1.Start(ctx); err == nil {
						appCrash1.Stop(ctx)
						data.SetMigrationStepHook(nil)
						t.Fatal("expected injected stop after step 1 DDL to fail Start")
					}

					// Next, crash right after step 3 (RenameColumn full_name -> name) commits, before steps_done is updated!
					data.SetMigrationStepHook(func(migName string, stepNum int) error {
						if migName == "2026_01_boundary" && stepNum == 3 {
							return context.Canceled
						}
						return nil
					})
					appCrash2 := warp.New(warp.ConfigFrom(boundVars))
					appCrash2.Use(data.Module(), moduleFunc{"p2", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{
							Name: "2026_01_boundary",
							Steps: []data.Step{
								data.DropColumn("mig_people", "temp_tag"),
								data.DropColumn("mig_people", "name"),
								data.RenameColumn("mig_people", "full_name", "name"),
							},
						})
						data.NewStore[migPersonV2](db, "mig_people")
					}})
					if err := appCrash2.Start(ctx); err == nil {
						appCrash2.Stop(ctx)
						data.SetMigrationStepHook(nil)
						t.Fatal("expected injected stop after step 3 DDL to fail Start")
					}
					data.SetMigrationStepHook(nil)

					// Now restart without the hook: step 1 (DropColumn) was already recorded on the previous run, and step 3 (RenameColumn) is detected as already applied, recorded, and completed!
					cBoundOk := warptest.New(t, boundVars, data.Module(), moduleFunc{"p2", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{
							Name: "2026_01_boundary",
							Steps: []data.Step{
								data.DropColumn("mig_people", "temp_tag"),
								data.DropColumn("mig_people", "name"),
								data.RenameColumn("mig_people", "full_name", "name"),
							},
						})
						pV2 = data.NewStore[migPersonV2](db, "mig_people")
					}})
					gotGrace, err := pV2.Get(ctx, grace.ID)
					if err != nil || gotGrace.Name != "Grace Hopper" {
						t.Fatalf("after boundary resume, Get Grace = %+v, %v (want Grace Hopper)", gotGrace, err)
					}
					cBoundOk.App.Stop(ctx)

					// 2) Ambiguous rename state on resume (both source and target exist when resuming step 1): must refuse naming migration, step, both names, and hand check!
					ambigVars := eng.vars(t)
					cAmbig1 := warptest.New(t, ambigVars, data.Module(), moduleFunc{"p1", func(app *warp.App) {
						db := data.For(app)
						pV1 = data.NewStore[migPersonV1](db, "mig_people")
					}})
					// Insert an in-progress row in _warp_migrations with steps_done = 0 while BOTH full_name and name exist on mig_people!
					if _, err := data.For(cAmbig1.App).Exec(ctx, "CREATE TABLE IF NOT EXISTS `_warp_migrations` (`seq` INTEGER NOT NULL, `name` VARCHAR(255) PRIMARY KEY, `applied_at` DATETIME(6) NOT NULL, `steps_done` INTEGER NOT NULL DEFAULT 0, `digest` TEXT NOT NULL, `baseline` TINYINT(1) NOT NULL DEFAULT 0)"); err != nil {
						t.Fatal(err)
					}
					if _, err := data.For(cAmbig1.App).Exec(ctx, "INSERT INTO `_warp_migrations` (`seq`, `name`, `applied_at`, `steps_done`, `digest`, `baseline`) VALUES (1, '2026_01_ambig', '2026-01-01 00:00:00', 0, '', 0)"); err != nil {
						t.Fatal(err)
					}
					cAmbig1.App.Stop(ctx)

					appAmbig := warp.New(warp.ConfigFrom(ambigVars))
					appAmbig.Use(data.Module(), moduleFunc{"p2", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{
							Name: "2026_01_ambig",
							Steps: []data.Step{
								data.RenameColumn("mig_people", "full_name", "name"),
							},
						})
						data.NewStore[migPersonV2](db, "mig_people")
					}})
					errAmbig := appAmbig.Start(ctx)
					if errAmbig == nil || !strings.Contains(errAmbig.Error(), `"2026_01_ambig"`) || !strings.Contains(errAmbig.Error(), "step 1") || !strings.Contains(errAmbig.Error(), "full_name") || !strings.Contains(errAmbig.Error(), "name") || !strings.Contains(errAmbig.Error(), "by hand") {
						t.Fatalf("ambiguous resume Start = %v, want refusal naming migration, step 1, both columns, and hand check", errAmbig)
					}
				})
			}

			// 7. Call 2 (Lock first: 6 concurrent starts, 3 trials per engine, with the drop-then-rename swap migration): all 6 start and data is intact.
			t.Run("six concurrent starts on drop-then-rename", func(t *testing.T) {
				for trial := 1; trial <= 3; trial++ {
					concVars := eng.vars(t)
					var pV1 *data.Store[migPersonV1]
					cInit := warptest.New(t, concVars, data.Module(), moduleFunc{"p1", func(app *warp.App) {
						db := data.For(app)
						pV1 = data.NewStore[migPersonV1](db, "mig_people")
					}})
					ada := migPersonV1{Name: "Ada", FullName: "Ada Lovelace"}
					if err := pV1.Create(ctx, &ada); err != nil {
						t.Fatal(err)
					}
					cInit.App.Stop(ctx)

					const nProcs = 6
					apps := make([]*warp.App, nProcs)
					stores := make([]*data.Store[migPersonV2], nProcs)
					for i := range nProcs {
						idx := i
						a := warp.New(warp.ConfigFrom(concVars))
						a.Use(data.Module(), moduleFunc{"p2", func(app *warp.App) {
							db := data.For(app)
							db.Migrate(data.Migration{
								Name: "2026_01_swap_name",
								Steps: []data.Step{
									data.DropColumn("mig_people", "name"),
									data.RenameColumn("mig_people", "full_name", "name"),
								},
							})
							stores[idx] = data.NewStore[migPersonV2](db, "mig_people")
						}})
						apps[i] = a
					}
					release := make(chan struct{})
					errs := make([]error, nProcs)
					var wg sync.WaitGroup
					for i := range nProcs {
						wg.Add(1)
						go func(idx int) {
							defer wg.Done()
							<-release
							errs[idx] = apps[idx].Start(ctx)
						}(i)
					}
					close(release)
					wg.Wait()
					for i, err := range errs {
						if err != nil {
							t.Fatalf("trial %d app %d Start failed: %v", trial, i, err)
						}
					}
					gotAda, err := stores[0].Get(ctx, ada.ID)
					if err != nil || gotAda.Name != "Ada Lovelace" {
						t.Fatalf("trial %d after 6 concurrent starts, Get Ada = %+v, %v", trial, gotAda, err)
					}
					for i := range nProcs {
						apps[i].Stop(ctx)
					}
				}
			})
		})
	}
}

func boolLit(driver string, v bool) string {
	if driver == "postgres" {
		if v {
			return "TRUE"
		}
		return "FALSE"
	}
	if v {
		return "1"
	}
	return "0"
}
