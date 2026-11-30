package dbtest

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/flakerimi/weft/internal/datahook"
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
			wantOrder := `migration "2026_02_rename_and_drop_tables" (module v2) is listed before "2026_01_rename_and_drop_columns" (module v2), which ran first on this database; every module's migrations run as one list, in the order app/modules.go lists the modules, so keep that order: add a new migration after the last that ran, in its module or one listed later.`
			if errOrder == nil || !strings.Contains(errOrder.Error(), wantOrder) {
				t.Fatalf("Start with out-of-order migrations = %v, want %q", errOrder, wantOrder)
			}

			// 4c. Call 1 (Round 3) & Call 4 (Immutability digest and explicit steps_total completion):
			// - Removing a step from a completed 2-step migration refuses with "ran with 2 steps on this database; add a new migration for the new step instead of changing it."
			// - Appending a step to a completed 2-step migration refuses with the same sentence on every engine, running no DDL.
			// - Editing or reordering the steps of a completed 2-step migration (keeping 2 steps) refuses with "ran on this database with other steps; keep its steps as they ran, and put the change in a new migration."
			wantCountErr := `migration "2026_02_rename_and_drop_tables" ran with 2 steps on this database; add a new migration for the new step instead of changing it.`
			appRemovedStep := warp.New(warp.ConfigFrom(vars))
			appRemovedStep.Use(data.Module(), moduleFunc{"v2", func(app *warp.App) {
				db := data.For(app)
				db.Migrate(
					migrations[0],
					data.Migration{
						Name:  "2026_02_rename_and_drop_tables",
						Steps: []data.Step{data.RenameTable("mig_old_notes", "mig_notes")},
					},
				)
				data.NewStore[migProductV2](db, "mig_products")
				data.NewStore[migNewNote](db, "mig_notes")
			}})
			if err := appRemovedStep.Start(ctx); err == nil || !strings.Contains(err.Error(), wantCountErr) {
				t.Fatalf("Start with removed step from completed migration = %v, want %q", err, wantCountErr)
			}

			appAppendedStep := warp.New(warp.ConfigFrom(vars))
			appAppendedStep.Use(data.Module(), moduleFunc{"v2", func(app *warp.App) {
				db := data.For(app)
				db.Migrate(
					migrations[0],
					data.Migration{
						Name: "2026_02_rename_and_drop_tables",
						Steps: []data.Step{
							data.RenameTable("mig_old_notes", "mig_notes"),
							data.DropTable("mig_legacy_logs"),
							data.RenameTable("mig_notes", "mig_notes_stolen"),
						},
					},
				)
				data.NewStore[migProductV2](db, "mig_products")
			}})
			if err := appAppendedStep.Start(ctx); err == nil || !strings.Contains(err.Error(), wantCountErr) {
				if err == nil {
					appAppendedStep.Stop(ctx)
				}
				t.Fatalf("Start with appended step on completed migration = %v, want %q", err, wantCountErr)
			}

			wantDigestErr := `migration "2026_02_rename_and_drop_tables" ran on this database with other steps; keep its steps as they ran, and put the change in a new migration.`
			appReorderedSteps := warp.New(warp.ConfigFrom(vars))
			appReorderedSteps.Use(data.Module(), moduleFunc{"v2", func(app *warp.App) {
				db := data.For(app)
				db.Migrate(
					migrations[0],
					data.Migration{
						Name: "2026_02_rename_and_drop_tables",
						Steps: []data.Step{
							data.DropTable("mig_legacy_logs"),
							data.RenameTable("mig_old_notes", "mig_notes"),
						},
					},
				)
				data.NewStore[migProductV2](db, "mig_products")
				data.NewStore[migNewNote](db, "mig_notes")
			}})
			if err := appReorderedSteps.Start(ctx); err == nil || !strings.Contains(err.Error(), wantDigestErr) {
				t.Fatalf("Start with reordered steps on completed migration = %v, want %q", err, wantDigestErr)
			}

			// 5. Call 2 (Round 3) & 00:35 Clarification: Preflight checks every pending step against a projected schema before any DDL on every engine.
			// 5a. A chain whose 2nd or 3rd step fails preflight is refused before any DDL runs, leaving step 1 unexecuted on every engine (including MySQL).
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
			if errFail == nil || !strings.Contains(errFail.Error(), `"2026_03_atomic_rollback"`) || !strings.Contains(errFail.Error(), "step 2") || !strings.Contains(errFail.Error(), "no_such_column_ever") {
				if errFail == nil {
					appFail.Stop(ctx)
				}
				t.Fatalf("expected preflight to refuse step 2 in 2026_03_atomic_rollback before any DDL, got: %v", errFail)
			}
			cAfter := warptest.New(t, vars, data.Module(), moduleFunc{"v2", func(app *warp.App) {
				db := data.For(app)
				db.Migrate(migrations...)
				data.NewStore[migProductV2](db, "mig_products")
				notesV2 = data.NewStore[migNewNote](db, "mig_notes")
			}})
			if got, err := notesV2.Get(ctx, n1.ID); err != nil || got.Body != "First note" {
				t.Fatalf("after preflight-refused migration, Get note = %+v, %v", got, err)
			}
			cAfter.App.Stop(ctx)

			// 5b. Preflight valid chain (RenameTable A -> B, then RenameColumn on B whose source only exists in B after step 1) vs invalid 3-step chain (nothing run).
			t.Run("preflight projected schema valid chain and invalid 3rd step", func(t *testing.T) {
				pfVars := eng.vars(t)
				var pV1 *data.Store[migPersonV1]
				cPF1 := warptest.New(t, pfVars, data.Module(), moduleFunc{"pf1", func(app *warp.App) {
					db := data.For(app)
					pV1 = data.NewStore[migPersonV1](db, "pf_people_old")
				}})
				ada := migPersonV1{Name: "Ada", FullName: "Ada Lovelace"}
				if err := pV1.Create(ctx, &ada); err != nil {
					t.Fatal(err)
				}
				cPF1.App.Stop(ctx)

				// First attempt: 3-step chain where step 1 renames pf_people_old -> pf_people, step 2 drops pf_people.name, and step 3 tries to rename missing column pf_people.ghost -> name.
				// Preflight must refuse step 3 BEFORE step 1 or step 2 runs on any engine!
				appPFBad := warp.New(warp.ConfigFrom(pfVars))
				appPFBad.Use(data.Module(), moduleFunc{"pf2", func(app *warp.App) {
					db := data.For(app)
					db.Migrate(data.Migration{
						Name: "2026_01_chain",
						Steps: []data.Step{
							data.RenameTable("pf_people_old", "pf_people"),
							data.DropColumn("pf_people", "name"),
							data.RenameColumn("pf_people", "ghost", "name"),
						},
					})
					data.NewStore[migPersonV2](db, "pf_people")
				}})
				errPFBad := appPFBad.Start(ctx)
				if errPFBad == nil || !strings.Contains(errPFBad.Error(), `"2026_01_chain"`) || !strings.Contains(errPFBad.Error(), "step 3") || !strings.Contains(errPFBad.Error(), "pf_people.ghost") {
					if errPFBad == nil {
						appPFBad.Stop(ctx)
					}
					t.Fatalf("preflight invalid 3rd step Start = %v, want refusal naming migration, step 3, and pf_people.ghost", errPFBad)
				}

				// Now run the valid projected chain: RenameTable pf_people_old -> pf_people, DropColumn pf_people.name, RenameColumn pf_people.full_name -> name.
				// Because step 1 and step 2 never ran during the failed attempt above, pf_people_old and its name/full_name columns are intact!
				var pV2 *data.Store[migPersonV2]
				cPFOk := warptest.New(t, pfVars, data.Module(), moduleFunc{"pf2", func(app *warp.App) {
					db := data.For(app)
					db.Migrate(data.Migration{
						Name: "2026_01_chain",
						Steps: []data.Step{
							data.RenameTable("pf_people_old", "pf_people"),
							data.DropColumn("pf_people", "name"),
							data.RenameColumn("pf_people", "full_name", "name"),
						},
					})
					pV2 = data.NewStore[migPersonV2](db, "pf_people")
				}})
				gotAda, err := pV2.Get(ctx, ada.ID)
				if err != nil || gotAda.Name != "Ada Lovelace" {
					t.Fatalf("after valid projected chain, Get Ada = %+v, %v (want Ada Lovelace)", gotAda, err)
				}
				cPFOk.App.Stop(ctx)
			})

			// 5c. Call 5 (Round 3): Store-clash check runs at start for pending migrations only; an applied migration's old column name may be reused later by the model.
			t.Run("store clash for pending migrations only and reusing renamed column later", func(t *testing.T) {
				clashVars := eng.vars(t)
				type reuseV1 struct {
					data.SoftRecord
					Name   string `json:"name"`
					OldSku string `json:"old_sku"`
				}
				type reuseV2 struct {
					data.SoftRecord
					Name string `json:"name"`
					Sku  string `json:"sku"`
				}
				type reuseV3 struct {
					data.SoftRecord
					Name   string `json:"name"`
					Sku    string `json:"sku"`
					OldSku string `json:"old_sku"`
				}
				var sV1 *data.Store[reuseV1]
				c1 := warptest.New(t, clashVars, data.Module(), moduleFunc{"r1", func(app *warp.App) {
					db := data.For(app)
					sV1 = data.NewStore[reuseV1](db, "reuse_items")
				}})
				item1 := reuseV1{Name: "Widget", OldSku: "W-1"}
				if err := sV1.Create(ctx, &item1); err != nil {
					t.Fatal(err)
				}
				c1.App.Stop(ctx)

				// Pending migration clashing with registered store (renaming table, dropping table, renaming kept column, dropping kept column, dropping deleted_at on SoftRecord):
				for _, tc := range []struct {
					step data.Step
					want string
				}{
					{
						step: data.RenameTable("reuse_items", "reuse_archive"),
						want: `db.Migrate: migration "2026_01_clash" renames table reuse_items, which the reuse_items store (reuseV1) still keeps; register the store as reuse_archive, or remove the RenameTable.`,
					},
					{
						step: data.DropTable("reuse_items"),
						want: `db.Migrate: migration "2026_01_clash" drops table reuse_items, which the reuse_items store (reuseV1) still keeps; remove the store, or remove the DropTable.`,
					},
					{
						step: data.RenameColumn("reuse_items", "name", "title"),
						want: `db.Migrate: migration "2026_01_clash" renames reuse_items.name, which reuseV1.Name of the reuse_items store still keeps; rename the field to json:"title", or remove the RenameColumn.`,
					},
					{
						step: data.DropColumn("reuse_items", "old_sku"),
						want: `db.Migrate: migration "2026_01_clash" drops reuse_items.old_sku, which reuseV1.OldSku of the reuse_items store still keeps; remove the field, or remove the DropColumn.`,
					},
					{
						step: data.DropColumn("reuse_items", "deleted_at"),
						want: `db.Migrate: migration "2026_01_clash" drops reuse_items.deleted_at, which reuseV1.deleted_at of the reuse_items store still keeps; remove the field, or remove the DropColumn.`,
					},
				} {
					appClash := warp.New(warp.ConfigFrom(clashVars))
					appClash.Use(data.Module(), moduleFunc{"r1", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{Name: "2026_01_clash", Steps: []data.Step{tc.step}})
						data.NewStore[reuseV1](db, "reuse_items")
					}})
					errClash := appClash.Start(ctx)
					if errClash == nil || !strings.Contains(errClash.Error(), tc.want) {
						if errClash == nil {
							appClash.Stop(ctx)
						}
						t.Fatalf("pending store clash Start (%+v) = %v, want %q", tc.step, errClash, tc.want)
					}
				}

				// Now apply the valid migration RenameColumn(reuse_items, old_sku -> sku) with reuseV2:
				c2 := warptest.New(t, clashVars, data.Module(), moduleFunc{"r2", func(app *warp.App) {
					db := data.For(app)
					db.Migrate(data.Migration{
						Name:  "2026_01_rename_old_sku",
						Steps: []data.Step{data.RenameColumn("reuse_items", "old_sku", "sku")},
					})
					data.NewStore[reuseV2](db, "reuse_items")
				}})
				c2.App.Stop(ctx)

				// Attempt appending a 2nd step to the completed 1-step migration 2026_01_rename_old_sku: must refuse with singular "ran with 1 step on this database"!
				appOneStepAppended := warp.New(warp.ConfigFrom(clashVars))
				appOneStepAppended.Use(data.Module(), moduleFunc{"r2b", func(app *warp.App) {
					db := data.For(app)
					db.Migrate(data.Migration{
						Name: "2026_01_rename_old_sku",
						Steps: []data.Step{
							data.RenameColumn("reuse_items", "old_sku", "sku"),
							data.DropColumn("reuse_items", "name"),
						},
					})
					data.NewStore[reuseV2](db, "reuse_items")
				}})
				wantOneStep := `migration "2026_01_rename_old_sku" ran with 1 step on this database; add a new migration for the new step instead of changing it.`
				if err := appOneStepAppended.Start(ctx); err == nil || !strings.Contains(err.Error(), wantOneStep) {
					if err == nil {
						appOneStepAppended.Stop(ctx)
					}
					t.Fatalf("appending to completed 1-step migration = %v, want %q", err, wantOneStep)
				}

				// Months later, reuseV3 reuses the old column name "old_sku" while keeping the applied migration in db.Migrate. Start must succeed!
				var sV3 *data.Store[reuseV3]
				c3 := warptest.New(t, clashVars, data.Module(), moduleFunc{"r3", func(app *warp.App) {
					db := data.For(app)
					db.Migrate(data.Migration{
						Name:  "2026_01_rename_old_sku",
						Steps: []data.Step{data.RenameColumn("reuse_items", "old_sku", "sku")},
					})
					sV3 = data.NewStore[reuseV3](db, "reuse_items")
				}})
				gotItem, err := sV3.Get(ctx, item1.ID)
				if err != nil || gotItem.Sku != "W-1" || gotItem.OldSku != "" {
					t.Fatalf("after reusing old_sku column name, Get = %+v, %v", gotItem, err)
				}
				c3.App.Stop(ctx)
			})

			// 6. Call 3 & Call 4 (MySQL per-step recording, stored in-flight step, synchronous DDL error clearing, prefix digest check, and failed step 1 leaving no row):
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
					// Create a 1-column helper table mig_onecol so DropColumn("mig_onecol", "only_col") passes preflight (table and column exist) and fails synchronously in MySQL DDL (Error 1090: can't delete all columns),
					// and create FK-linked tables mig_fk_parent and mig_fk_child so DropTable("mig_fk_parent") passes preflight and fails synchronously in MySQL DDL (Error 3730)!
					if _, err := data.For(cSwap1.App).Exec(ctx, "CREATE TABLE `mig_onecol` (`only_col` INT NOT NULL)"); err != nil {
						t.Fatal(err)
					}
					if _, err := data.For(cSwap1.App).Exec(ctx, "CREATE TABLE `mig_fk_parent` (`id` INT PRIMARY KEY, `tag` VARCHAR(32) NOT NULL DEFAULT '')"); err != nil {
						t.Fatal(err)
					}
					if _, err := data.For(cSwap1.App).Exec(ctx, "CREATE TABLE `mig_fk_child` (`id` INT PRIMARY KEY, `parent_id` INT, FOREIGN KEY (`parent_id`) REFERENCES `mig_fk_parent` (`id`))"); err != nil {
						t.Fatal(err)
					}
					cSwap1.App.Stop(ctx)

					// 6a. Call 4 & R3-M1 (Failed step 1 leaves no row; failed step 2 clears in_flight right after the failing start, before any restart):
					appFailStep1 := warp.New(warp.ConfigFrom(swapVars))
					appFailStep1.Use(data.Module(), moduleFunc{"p1", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{
							Name:  "2026_00_abandoned_step1",
							Steps: []data.Step{data.DropTable("mig_fk_parent")},
						})
						data.NewStore[migPersonV1](db, "mig_people")
					}})
					if err := appFailStep1.Start(ctx); err == nil {
						appFailStep1.Stop(ctx)
						t.Fatal("expected step 1 DropTable on FK-referenced parent to fail MySQL DDL")
					}
					// Check immediately before any restart via db.Diff that 2026_00_abandoned_step1 has NO row in _warp_migrations!
					appCheckNoRow := warp.New(warp.ConfigFrom(swapVars))
					appCheckNoRow.Use(data.Module(), moduleFunc{"p1", func(app *warp.App) {
						db := data.For(app)
						data.NewStore[migPersonV1](db, "mig_people")
					}})
					noRowDiffs, err := data.For(appCheckNoRow).Diff(ctx)
					if err != nil || len(noRowDiffs) != 0 {
						t.Fatalf("after failed step 1 before any restart, Diff = %+v, %v (expected 0 rows in _warp_migrations)", noRowDiffs, err)
					}

					// Now run a 2-step migration where step 1 renames mig_fk_parent.tag -> label and step 2 fails synchronously via DropTable("mig_fk_parent"),
					// and check immediately before any restart that the error says "step 1 ran and is recorded" (singular) and in_flight is cleared to '' in _warp_migrations!
					appFkStep2 := warp.New(warp.ConfigFrom(swapVars))
					appFkStep2.Use(data.Module(), moduleFunc{"p1", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{
							Name: "2026_00_fk_step2",
							Steps: []data.Step{
								data.RenameColumn("mig_fk_parent", "tag", "label"),
								data.DropTable("mig_fk_parent"),
							},
						})
						data.NewStore[migPersonV1](db, "mig_people")
					}})
					errFk2 := appFkStep2.Start(ctx)
					if errFk2 == nil || !strings.Contains(errFk2.Error(), `migration "2026_00_fk_step2" stopped after step 1 of 2 on MySQL (step 2:`) || !strings.Contains(errFk2.Error(), "step 1 ran and is recorded, so fix step 2 in db.Migrate and start again.") {
						if errFk2 == nil {
							appFkStep2.Stop(ctx)
						}
						t.Fatalf("MySQL step 2 FK failure Start = %v, want singular 'step 1 ran and is recorded'", errFk2)
					}
					var gotInFlight string
					var gotStepsDone, gotStepsTotal int
					datahook.SetDiff(func(ctx context.Context, q datahook.Querier) error {
						return q.QueryRowContext(ctx, "SELECT `steps_done`, `steps_total`, `in_flight` FROM `_warp_migrations` WHERE `name` = '2026_00_fk_step2'").Scan(&gotStepsDone, &gotStepsTotal, &gotInFlight)
					})
					_, errHook := data.For(appCheckNoRow).Diff(ctx)
					datahook.SetDiff(nil)
					if errHook != nil || gotStepsDone != 1 || gotStepsTotal != 2 || gotInFlight != "" {
						t.Fatalf("immediately after failed step 2 before any restart: steps_done=%d steps_total=%d in_flight=%q err=%v (want 1, 2, \"\", nil)", gotStepsDone, gotStepsTotal, gotInFlight, errHook)
					}
					// Complete 2026_00_fk_step2 by dropping mig_fk_child in step 2 and removing it so subsequent subtests start with clean history, or clean up the row:
					cFkFinish := warptest.New(t, swapVars, data.Module(), moduleFunc{"p1", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{
							Name: "2026_00_fk_step2",
							Steps: []data.Step{
								data.RenameColumn("mig_fk_parent", "tag", "label"),
								data.DropTable("mig_fk_child"),
							},
						})
						data.NewStore[migPersonV1](db, "mig_people")
					}})
					if _, err := data.For(cFkFinish.App).Exec(ctx, "DELETE FROM `_warp_migrations` WHERE `name` = '2026_00_fk_step2'"); err != nil {
						t.Fatal(err)
					}
					cFkFinish.App.Stop(ctx)

					// 6b. Attempt migration where steps 1 and 2 succeed (DropColumn name, RenameColumn full_name -> name) and step 3 fails synchronously in MySQL DDL (Error 1090).
					// Notice 2026_00_abandoned_step1 is omitted here, proving failed step 1 left no row!
					appSwapFail := warp.New(warp.ConfigFrom(swapVars))
					appSwapFail.Use(data.Module(), moduleFunc{"p2", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{
							Name: "2026_01_swap_name",
							Steps: []data.Step{
								data.DropColumn("mig_people", "name"),
								data.RenameColumn("mig_people", "full_name", "name"),
								data.DropColumn("mig_onecol", "only_col"),
							},
						})
						data.NewStore[migPersonV2](db, "mig_people")
					}})
					errSwap := appSwapFail.Start(ctx)
					if errSwap == nil || !strings.Contains(errSwap.Error(), `migration "2026_01_swap_name" stopped after step 2 of 3 on MySQL (step 3:`) || !strings.Contains(errSwap.Error(), "1090") || !strings.Contains(errSwap.Error(), "steps 1..2 ran and are recorded, so fix step 3 in db.Migrate and start again.") {
						t.Fatalf("MySQL partial failure Start = %v, want stopped after step 2 of 3 with engine Error 1090", errSwap)
					}

					// 6c. T5R2-I1: Restarting the exact same app unchanged must fail again (in_flight was cleared on DDL error, so step 3 is never mistaken for done).
					appSwapUnchanged := warp.New(warp.ConfigFrom(swapVars))
					appSwapUnchanged.Use(data.Module(), moduleFunc{"p2", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{
							Name: "2026_01_swap_name",
							Steps: []data.Step{
								data.DropColumn("mig_people", "name"),
								data.RenameColumn("mig_people", "full_name", "name"),
								data.DropColumn("mig_onecol", "only_col"),
							},
						})
						data.NewStore[migPersonV2](db, "mig_people")
					}})
					if err := appSwapUnchanged.Start(ctx); err == nil || !strings.Contains(err.Error(), "stopped after step 2 of 3 on MySQL") {
						if err == nil {
							appSwapUnchanged.Stop(ctx)
						}
						t.Fatalf("restarting unchanged failed MySQL migration = %v, want same step 3 failure", err)
					}

					// 6d. T5R2-M4 (Prefix digest check): Editing step 1 (which already ran!) in a part-run MySQL migration must be refused!
					appSwapEditedPrefix := warp.New(warp.ConfigFrom(swapVars))
					appSwapEditedPrefix.Use(data.Module(), moduleFunc{"p2", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{
							Name: "2026_01_swap_name",
							Steps: []data.Step{
								data.DropColumn("mig_people", "other_name"),
								data.RenameColumn("mig_people", "full_name", "name"),
								data.DropTable("mig_onecol"),
							},
						})
						data.NewStore[migPersonV2](db, "mig_people")
					}})
					if err := appSwapEditedPrefix.Start(ctx); err == nil || !strings.Contains(err.Error(), `migration "2026_01_swap_name" ran on this database with other steps; keep its steps as they ran, and put the change in a new migration.`) {
						if err == nil {
							appSwapEditedPrefix.Stop(ctx)
						}
						t.Fatalf("editing already-run step 1 of part-run MySQL migration = %v, want immutability refusal", err)
					}

					// 6e. Fix step 3 by removing the unexecuted trailing step (so steps_done == 2 == len(Steps)) AND adding a second migration, then start TWICE to verify the first row is finalized to 2/2 and the second start succeeds!
					var pV2 *data.Store[migPersonV2]
					cSwapOk := warptest.New(t, swapVars, data.Module(), moduleFunc{"p2", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(
							data.Migration{
								Name: "2026_01_swap_name",
								Steps: []data.Step{
									data.DropColumn("mig_people", "name"),
									data.RenameColumn("mig_people", "full_name", "name"),
								},
							},
							data.Migration{
								Name:  "2026_02_drop_onecol",
								Steps: []data.Step{data.DropTable("mig_onecol")},
							},
						)
						pV2 = data.NewStore[migPersonV2](db, "mig_people")
					}})
					gotAda, err := pV2.Get(ctx, ada.ID)
					if err != nil || gotAda.Name != "Ada Lovelace" {
						t.Fatalf("after MySQL resume, Get Ada = %+v, %v (want Ada Lovelace)", gotAda, err)
					}
					cSwapOk.App.Stop(ctx)

					// Start the identical app a SECOND time to verify 2026_01_swap_name was finalized as complete (2/2) before 2026_02_drop_onecol!
					cSwapSecond := warptest.New(t, swapVars, data.Module(), moduleFunc{"p2", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(
							data.Migration{
								Name: "2026_01_swap_name",
								Steps: []data.Step{
									data.DropColumn("mig_people", "name"),
									data.RenameColumn("mig_people", "full_name", "name"),
								},
							},
							data.Migration{
								Name:  "2026_02_drop_onecol",
								Steps: []data.Step{data.DropTable("mig_onecol")},
							},
						)
						pV2 = data.NewStore[migPersonV2](db, "mig_people")
					}})
					cSwapSecond.App.Stop(ctx)

					// Call 22:55 & Round 3 Call 3 (Boundary: stop after DDL commits and before steps_done update, for a rename, a drop, an edited in-flight step, and an ambiguous state):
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
					datahook.SetMigrationStep(func(migName string, stepNum int) error {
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
						datahook.SetMigrationStep(nil)
						t.Fatal("expected injected stop after step 1 DDL to fail Start")
					}

					// R2-C2 (Codex 06:52 Case 2): While step 1 is stored in-flight (its DDL committed before the crash), try restarting with step 1 edited to something else!
					// Reconciling the stored in-flight step must record step 1 as done and refuse the edited step 1!
					datahook.SetMigrationStep(nil)
					appCrashEditedInFlight := warp.New(warp.ConfigFrom(boundVars))
					appCrashEditedInFlight.Use(data.Module(), moduleFunc{"p2", func(app *warp.App) {
						db := data.For(app)
						db.Migrate(data.Migration{
							Name: "2026_01_boundary",
							Steps: []data.Step{
								data.DropColumn("mig_people", "name"),
								data.RenameColumn("mig_people", "full_name", "name"),
							},
						})
						data.NewStore[migPersonV2](db, "mig_people")
					}})
					if err := appCrashEditedInFlight.Start(ctx); err == nil || !strings.Contains(err.Error(), `"2026_01_boundary"`) {
						if err == nil {
							appCrashEditedInFlight.Stop(ctx)
						}
						t.Fatalf("editing in-flight step after DDL commit = %v, want immutability refusal", err)
					}

					// Next, crash right after step 3 (RenameColumn full_name -> name) commits, before steps_done is updated!
					datahook.SetMigrationStep(func(migName string, stepNum int) error {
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
						datahook.SetMigrationStep(nil)
						t.Fatal("expected injected stop after step 3 DDL to fail Start")
					}
					datahook.SetMigrationStep(nil)

					// Now restart without the hook: step 1 (DropColumn) was already recorded, and step 3 (RenameColumn) is reconciled from in_flight, recorded, and completed!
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

					// 2) Ambiguous rename state on resume (stored in_flight step is RenameColumn full_name -> name while BOTH full_name and name exist on mig_people): must refuse naming migration, step, both names, and hand check!
					ambigVars := eng.vars(t)
					cAmbig1 := warptest.New(t, ambigVars, data.Module(), moduleFunc{"p1", func(app *warp.App) {
						db := data.For(app)
						pV1 = data.NewStore[migPersonV1](db, "mig_people")
					}})
					if _, err := data.For(cAmbig1.App).Exec(ctx, "CREATE TABLE IF NOT EXISTS `_warp_migrations` (`seq` INTEGER NOT NULL, `name` VARCHAR(255) PRIMARY KEY, `applied_at` DATETIME(6) NOT NULL, `steps_done` INTEGER NOT NULL DEFAULT 0, `steps_total` INTEGER NOT NULL DEFAULT 0, `digest` TEXT NOT NULL, `in_flight` TEXT NOT NULL, `baseline` TINYINT(1) NOT NULL DEFAULT 0)"); err != nil {
						t.Fatal(err)
					}
					if _, err := data.For(cAmbig1.App).Exec(ctx, "INSERT INTO `_warp_migrations` (`seq`, `name`, `applied_at`, `steps_done`, `steps_total`, `digest`, `in_flight`, `baseline`) VALUES (1, '2026_01_ambig', '2026-01-01 00:00:00', 0, 1, '', 'rename_column mig_people full_name name', 0)"); err != nil {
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
