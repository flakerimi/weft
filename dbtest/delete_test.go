package dbtest

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/warptest"
)

// Visit is a model with a time field of its own, for DeleteBefore.
type Visit struct {
	data.Record
	Who  string    `json:"who"`
	At   time.Time `json:"at"`
	Note string    `json:"note"`
}

func visits(t *testing.T, vars map[string]string) (*data.DB, *data.Store[Visit]) {
	t.Helper()
	var s *data.Store[Visit]
	c := warptest.New(t, vars, data.Module(), stores{"visits", func(db *data.DB) { s = data.NewStore[Visit](db, "visits") }})
	return data.For(c.App), s
}

func TestDeleteByRemovesOnlyMatches(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		_, s := visits(t, vars)
		for _, who := range []string{"ana", "ben", "ana", "cy", "ana"} {
			if err := s.Create(ctx, &Visit{Who: who}); err != nil {
				t.Fatal(err)
			}
		}
		n, err := s.DeleteBy(ctx, "who", "ana")
		if err != nil || n != 3 {
			t.Fatalf("DeleteBy(who, ana) = %d, %v; want 3", n, err)
		}
		left, err := s.List(ctx, data.Query{Sort: "id"})
		if err != nil || left.Total != 2 || left.Items[0].Who != "ben" || left.Items[1].Who != "cy" {
			t.Fatalf("left = %+v, %v; want ben and cy", left, err)
		}
		// A value is a value, never SQL; and none matching is 0, not an error.
		if n, err := s.DeleteBy(ctx, "who", `ben" OR 1=1 --`); err != nil || n != 0 {
			t.Fatalf("DeleteBy with SQL in the value = %d, %v; want 0", n, err)
		}
		// A pointer is what it points to.
		cy := "cy"
		if n, err := s.DeleteBy(ctx, "who", &cy); err != nil || n != 1 {
			t.Fatalf("DeleteBy(who, &cy) = %d, %v; want 1", n, err)
		}
	})
}

func TestDeleteBeforeRemovesOlder(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		_, s := visits(t, vars)
		at := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
		for _, v := range []Visit{
			{Who: "old", At: at.Add(-time.Hour)},
			{Who: "just", At: at.Add(-time.Nanosecond)},
			{Who: "at", At: at},
			{Who: "new", At: at.Add(time.Hour)},
		} {
			if err := s.Create(ctx, &v); err != nil {
				t.Fatal(err)
			}
		}
		// A time in another zone is the same instant.
		n, err := s.DeleteBefore(ctx, "at", at.In(time.FixedZone("CET", 3600)))
		if err != nil || n != 2 {
			t.Fatalf("DeleteBefore(at) = %d, %v; want 2", n, err)
		}
		left, err := s.List(ctx, data.Query{Sort: "id"})
		if err != nil || left.Total != 2 || left.Items[0].Who != "at" || left.Items[1].Who != "new" {
			t.Fatalf("left = %+v, %v; want at and new", left, err)
		}
	})
}

func TestDeleteByUnknownField(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		_, s := visits(t, vars)
		if _, err := s.DeleteBy(ctx, "usr_id", 1); err == nil || err.Error() != `data: visits has no field "usr_id" to delete by` {
			t.Fatalf("DeleteBy(usr_id) = %v", err)
		}
		if _, err := s.DeleteBefore(ctx, "when", time.Now()); err == nil || err.Error() != `data: visits has no field "when" to delete by` {
			t.Fatalf("DeleteBefore(when) = %v", err)
		}
		// A value the column does not hold is refused as First refuses it.
		if _, err := s.DeleteBy(ctx, "who", 7); err == nil {
			t.Fatal("DeleteBy(who, 7) was taken")
		}
	})
}

func TestDeleteBeforeNotATime(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		_, s := visits(t, vars)
		want := `data: visits cannot delete by "note" before a time, since it is not a time; name a time field.`
		if _, err := s.DeleteBefore(ctx, "note", time.Now()); err == nil || err.Error() != want {
			t.Fatalf("DeleteBefore(note) = %v, want %q", err, want)
		}
	})
}

func TestDeleteByInTx(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		db, s := visits(t, vars)
		at := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
		for _, who := range []string{"ana", "ben"} {
			if err := s.Create(ctx, &Visit{Who: who, At: at}); err != nil {
				t.Fatal(err)
			}
		}
		failed := errors.New("rolled back")
		err := db.Tx(ctx, func(ctx context.Context) error {
			if n, err := s.DeleteBy(ctx, "who", "ana"); err != nil || n != 1 {
				t.Errorf("DeleteBy inside = %d, %v", n, err)
			}
			if n, err := s.DeleteBefore(ctx, "at", at.Add(time.Second)); err != nil || n != 1 {
				t.Errorf("DeleteBefore inside = %d, %v; want 1, since ana is gone in the transaction", n, err)
			}
			return failed
		})
		if !errors.Is(err, failed) {
			t.Fatal(err)
		}
		if left, err := s.List(ctx, data.Query{Sort: "id"}); err != nil || left.Total != 2 {
			t.Fatalf("after the rollback = %+v, %v; want both", left, err)
		}
	})
}

// SoftVisit is a Visit kept with data.SoftRecord.
type SoftVisit struct {
	data.SoftRecord
	UserID int64     `json:"user_id"`
	At     time.Time `json:"at"`
	Note   string    `json:"note"`
}

// On a soft store, DeleteBy and DeleteBefore delete as Delete does: they mark
// the records deleted, which reads then miss, and count only those not
// deleted already.
func TestDeleteByAndBeforeOnASoftStore(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		var s *data.Store[SoftVisit]
		var db *data.DB
		warptest.New(t, vars, data.Module(), stores{"visits", func(d *data.DB) { db, s = d, data.NewStore[SoftVisit](d, "visits") }})
		base := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
		for i, v := range []SoftVisit{{UserID: 1, At: base}, {UserID: 1, At: base.Add(time.Hour)}, {UserID: 2, At: base}, {UserID: 3, At: base.Add(2 * time.Hour)}} {
			v.Note = fmt.Sprint(i)
			if err := s.Create(ctx, &v); err != nil {
				t.Fatal(err)
			}
		}
		if n, err := s.DeleteBy(ctx, "user_id", 1); err != nil || n != 2 {
			t.Fatalf("DeleteBy = %d, %v; want 2", n, err)
		}
		if n, err := s.DeleteBy(ctx, "user_id", 1); err != nil || n != 0 {
			t.Fatalf("DeleteBy again = %d, %v; want 0, since they are deleted", n, err)
		}
		if n, err := s.DeleteBefore(ctx, "at", base.Add(90*time.Minute)); err != nil || n != 1 {
			t.Fatalf("DeleteBefore = %d, %v; want 1, user 2's", n, err)
		}
		if n, err := s.Count(ctx); err != nil || n != 1 {
			t.Fatalf("Count = %d, %v; want user 3's alone", n, err)
		}
		if _, err := s.Get(ctx, 1); !isNotFound(err) {
			t.Fatalf("Get of a visit DeleteBy deleted = %v, want 404", err)
		}
		var kept int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM `+quoteIdent(vars["DB_DRIVER"], "visits")+` WHERE `+quoteIdent(vars["DB_DRIVER"], "deleted_at")+` IS NOT NULL`).Scan(&kept); err != nil || kept != 3 {
			t.Fatalf("%d rows marked deleted, %v; want 3 kept as soft records are", kept, err)
		}
	})
}

// DeleteBy of a parent that records still belong to is the 409 Delete
// answers, and deletes nothing, on a soft parent too.
func TestDeleteByReferencedParent(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		var cats *data.Store[RelCategory]
		var brands *data.Store[RelBrand]
		var prods *data.Store[RelProduct]
		warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db := data.For(app)
			cats = data.NewStore[RelCategory](db, "categories")
			brands = data.NewStore[RelBrand](db, "brands")
			prods = data.NewStore[RelProduct](db, "products")
		}})
		cat, other := RelCategory{Code: "A", Label: "Lamps"}, RelCategory{Code: "A", Label: "Desks"}
		brand := RelBrand{Name: "Acme"}
		for _, err := range []error{cats.Create(ctx, &cat), cats.Create(ctx, &other), brands.Create(ctx, &brand)} {
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := prods.Create(ctx, &RelProduct{Name: "Lamp", CategoryID: cat.ID, BrandID: &brand.ID}); err != nil {
			t.Fatal(err)
		}
		var we *warp.Error
		if n, err := cats.DeleteBy(ctx, "code", "A"); !errors.As(err, &we) || we.Status != 409 || n != 0 {
			t.Fatalf("DeleteBy of a soft parent with a child = %d, %v; want 0 and a 409", n, err)
		}
		if n, err := cats.Count(ctx); err != nil || n != 2 {
			t.Fatalf("Count = %d, %v; want both categories kept", n, err)
		}
		if n, err := brands.DeleteBy(ctx, "name", "Acme"); !errors.As(err, &we) || we.Status != 409 || n != 0 {
			t.Fatalf("DeleteBy of a parent with a child = %d, %v; want 0 and a 409", n, err)
		}
		if _, err := brands.Get(ctx, brand.ID); err != nil {
			t.Fatalf("the brand is gone: %v", err)
		}
	})
}
