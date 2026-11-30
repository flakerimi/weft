package dbtest

import (
	"testing"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
)

// A 0.0.25 app's relations, kept as plain ids, in three modules that
// app/modules.go lists as categories, products, reviews.
type moCategory struct {
	data.Record
	Name string `json:"name"`
}

type moProductPlain struct {
	data.Record
	Name       string `json:"name"`
	CategoryID int64  `json:"category_id"`
}

type moProductTagged struct {
	data.Record
	Name       string `json:"name"`
	CategoryID int64  `json:"category_id" data:"belongs_to=mo_categories"`
}

type moReviewPlain struct {
	data.Record
	Body      string `json:"body"`
	ProductID int64  `json:"product_id"`
}

type moReviewTagged struct {
	data.Record
	Body      string `json:"body"`
	ProductID int64  `json:"product_id" data:"belongs_to=mo_products"`
}

// moStart starts the three modules over vars, the products and the reviews
// tagged or not, each module with its own migrations, and returns the app,
// stopped again at the test's end, and Start's error.
func moStart(t *testing.T, vars map[string]string, productsTagged, reviewsTagged bool, productMigs, reviewMigs []data.Migration) (*warp.App, error) {
	t.Helper()
	app := warp.New(warp.ConfigFrom(vars))
	app.Use(data.Module(),
		moduleFunc{"categories", func(app *warp.App) { data.NewStore[moCategory](data.For(app), "mo_categories") }},
		moduleFunc{"products", func(app *warp.App) {
			db := data.For(app)
			if len(productMigs) > 0 {
				db.Migrate(productMigs...)
			}
			if productsTagged {
				data.NewStore[moProductTagged](db, "mo_products")
			} else {
				data.NewStore[moProductPlain](db, "mo_products")
			}
		}},
		moduleFunc{"reviews", func(app *warp.App) {
			db := data.For(app)
			if len(reviewMigs) > 0 {
				db.Migrate(reviewMigs...)
			}
			if reviewsTagged {
				data.NewStore[moReviewTagged](db, "mo_reviews")
			} else {
				data.NewStore[moReviewPlain](db, "mo_reviews")
			}
		}},
	)
	err := app.Start(ctx)
	if err == nil {
		t.Cleanup(func() { app.Stop(ctx) })
	}
	return app, err
}

// The reviewer's case: each <name>_id is given the step start prints, one
// start at a time, the later module's first. Every module's migrations run as
// one list in app/modules.go's order, so the printed sentence names the
// module whose db.Migrate keeps that order, and a migration put where it
// would not is refused naming both migrations and their modules.
func TestMigrationsKeepTheModulesOrderAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		sqlite := vars["DB_DRIVER"] == "sqlite"
		app, err := moStart(t, vars, false, false, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		app.Stop(ctx)
		reviewFK := data.Migration{Name: "mo_reviews_product_id_fkey", Steps: []data.Step{data.AddForeignKey("mo_reviews", "product_id")}}
		productFK := data.Migration{Name: "mo_products_category_id_fkey", Steps: []data.Step{data.AddForeignKey("mo_products", "category_id")}}

		// 1. The reviews' column first: no migration is listed, so its own module.
		_, err = moStart(t, vars, false, true, nil, nil)
		if sqlite {
			want := `warp: module "data" could not migrate: table mo_reviews already has column product_id without a foreign key to mo_products, which SQLite cannot add with ALTER TABLE; add the step data.AddForeignKey("mo_reviews", "product_id") to the db.Migrate of module reviews, after its migrations, since every module's migrations run as one list in the order app/modules.go lists them, as in db.Migrate(data.Migration{Name: "mo_reviews_product_id_fkey", Steps: []data.Step{data.AddForeignKey("mo_reviews", "product_id")}}), and start again.`
			if err == nil || err.Error() != want {
				t.Fatalf("start with the reviews tagged = %v\nwant %s", err, want)
			}
		} else if err != nil {
			t.Fatal(err)
		}
		if _, err := moStart(t, vars, false, true, nil, []data.Migration{reviewFK}); err != nil {
			t.Fatalf("start with the reviews' step: %v", err)
		}

		// 2. Then the products' column: products come before reviews, whose
		// migration ran, so the step goes after it, in module reviews.
		_, err = moStart(t, vars, true, true, nil, []data.Migration{reviewFK})
		if sqlite {
			want := `warp: module "data" could not migrate: table mo_products already has column category_id without a foreign key to mo_categories, which SQLite cannot add with ALTER TABLE; add the step data.AddForeignKey("mo_products", "category_id") to the db.Migrate of module reviews, after its migrations, since every module's migrations run as one list in the order app/modules.go lists them, as in db.Migrate(data.Migration{Name: "mo_products_category_id_fkey", Steps: []data.Step{data.AddForeignKey("mo_products", "category_id")}}), and start again.`
			if err == nil || err.Error() != want {
				t.Fatalf("start with the products tagged = %v\nwant %s", err, want)
			}
		} else if err != nil {
			t.Fatal(err)
		}

		// 3. Put in the products' own module instead, it would run before the
		// reviews' migration that ran already: refused, naming both.
		_, err = moStart(t, vars, true, true, []data.Migration{productFK}, []data.Migration{reviewFK})
		want := `warp: module "data" could not migrate: migration "mo_products_category_id_fkey" (module products) is listed before "mo_reviews_product_id_fkey" (module reviews), which ran first on this database; every module's migrations run as one list, in the order app/modules.go lists the modules, so keep that order: add a new migration after the last that ran, in its module or one listed later.`
		if err == nil || err.Error() != want {
			t.Fatalf("start with the products' step in module products = %v\nwant %s", err, want)
		}

		// 4. Where the sentence said, it runs, and the database matches.
		app, err = moStart(t, vars, true, true, nil, []data.Migration{reviewFK, productFK})
		if err != nil {
			t.Fatalf("start with both steps in module reviews: %v", err)
		}
		if diffs, err := data.For(app).Diff(ctx); err != nil || len(diffs) != 0 {
			t.Fatalf("Diff = %v, %v\n%s", diffs, err, data.FormatDiff(diffs))
		}
	})
}
