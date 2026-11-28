package dbtest

import (
	"context"
	"errors"
	"fmt"
	"sync"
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

// TimedParent is a soft parent with a time of its own, for DeleteBy and
// DeleteBefore against the records that belong to it.
type TimedParent struct {
	data.SoftRecord
	Code  string    `json:"code"`
	Label string    `json:"label" data:"title"`
	At    time.Time `json:"at"`
}

// TimedChild belongs to a TimedParent.
type TimedChild struct {
	data.Record
	Name     string `json:"name"`
	ParentID int64  `json:"parent_id" data:"belongs_to=timed_parents"`
}

// A parent that starts to match while DeleteBy or DeleteBefore runs, moved
// there by another transaction, is not deleted: only those checked for
// children are. On PostgreSQL and MySQL the other transaction holds its
// change until the delete waits on it; SQLite runs one writer at a time, so
// there the delete runs after it, sees the child and refuses.
func TestDeleteWhereSparesAParentThatStartsToMatch(t *testing.T) {
	base := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	for _, by := range []struct {
		name   string
		moved  TimedParent // what the other transaction writes to parent 2
		fields []string
		del    func(s *data.Store[TimedParent]) (int, error)
	}{
		{"DeleteBy", TimedParent{Code: "A"}, []string{"code"}, func(s *data.Store[TimedParent]) (int, error) { return s.DeleteBy(ctx, "code", "A") }},
		{"DeleteBefore", TimedParent{At: base}, []string{"at"}, func(s *data.Store[TimedParent]) (int, error) {
			return s.DeleteBefore(ctx, "at", base.Add(time.Minute))
		}},
	} {
		t.Run(by.name, func(t *testing.T) {
			engines(t, func(t *testing.T, vars map[string]string) {
				var parents *data.Store[TimedParent]
				var children *data.Store[TimedChild]
				var db *data.DB
				warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
					db = data.For(app)
					parents = data.NewStore[TimedParent](db, "timed_parents")
					children = data.NewStore[TimedChild](db, "timed_children")
				}})
				first := TimedParent{Code: "A", Label: "First", At: base}
				second := TimedParent{Code: "B", Label: "Second", At: base.Add(time.Hour)}
				for _, p := range []*TimedParent{&first, &second} {
					if err := parents.Create(ctx, p); err != nil {
						t.Fatal(err)
					}
				}
				if err := children.Create(ctx, &TimedChild{Name: "Kept", ParentID: second.ID}); err != nil {
					t.Fatal(err)
				}

				moved := make(chan struct{})
				var wg sync.WaitGroup
				wg.Go(func() {
					err := db.Tx(ctx, func(ctx context.Context) error {
						change := by.moved
						if _, err := parents.Update(ctx, second.ID, &change, by.fields); err != nil {
							return err
						}
						close(moved)
						time.Sleep(300 * time.Millisecond) // the delete reads and checks meanwhile
						return nil
					})
					if err != nil {
						t.Error(err)
					}
				})
				<-moved
				n, err := by.del(parents)
				wg.Wait()

				var we *warp.Error
				switch {
				case vars["DB_DRIVER"] == "sqlite":
					if !errors.As(err, &we) || we.Status != 409 || n != 0 {
						t.Fatalf("%s = %d, %v; want the 409 for the child, after the change", by.name, n, err)
					}
					if _, err := parents.Get(ctx, first.ID); err != nil {
						t.Fatalf("a refused %s deleted the first parent: %v", by.name, err)
					}
				case err != nil || n != 1:
					t.Fatalf("%s = %d, %v; want 1, the first parent alone", by.name, n, err)
				}
				if _, err := parents.Get(ctx, second.ID); err != nil {
					t.Fatalf("the parent that started to match, with its child, is gone: %v", err)
				}
				if n, err := parents.Count(ctx); err != nil || (vars["DB_DRIVER"] != "sqlite" && n != 1) {
					t.Fatalf("Count = %d, %v", n, err)
				}
			})
		})
	}
}

// A DeleteBy or DeleteBefore refused for one record's children deletes none
// of the others it matched.
func TestDeleteWhereRefusedChangesNothing(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		var parents *data.Store[TimedParent]
		var children *data.Store[TimedChild]
		warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db := data.For(app)
			parents = data.NewStore[TimedParent](db, "timed_parents")
			children = data.NewStore[TimedChild](db, "timed_children")
		}})
		base := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
		var made []TimedParent
		for i := range 3 {
			p := TimedParent{Code: "A", Label: fmt.Sprint("Parent ", i), At: base}
			if err := parents.Create(ctx, &p); err != nil {
				t.Fatal(err)
			}
			made = append(made, p)
		}
		if err := children.Create(ctx, &TimedChild{Name: "Kept", ParentID: made[2].ID}); err != nil {
			t.Fatal(err)
		}
		for name, del := range map[string]func() (int, error){
			"DeleteBy":     func() (int, error) { return parents.DeleteBy(ctx, "code", "A") },
			"DeleteBefore": func() (int, error) { return parents.DeleteBefore(ctx, "at", base.Add(time.Minute)) },
		} {
			var we *warp.Error
			if n, err := del(); !errors.As(err, &we) || we.Status != 409 || n != 0 {
				t.Fatalf("%s = %d, %v; want 0 and the 409", name, n, err)
			}
			for _, p := range made {
				got, err := parents.Get(ctx, p.ID)
				if err != nil || got != p {
					t.Fatalf("after a refused %s, parent %d is %+v, %v; want it as it was", name, p.ID, got, err)
				}
			}
		}
	})
}

// More records than one statement names are deleted in batches, in the one
// transaction, and counted whole.
func TestDeleteWhereInBatches(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		var parents *data.Store[TimedParent]
		var db *data.DB
		warptest.New(t, vars, data.Module(), moduleFunc{"shop", func(app *warp.App) {
			db = data.For(app)
			parents = data.NewStore[TimedParent](db, "timed_parents")
			data.NewStore[TimedChild](db, "timed_children")
		}})
		const many = 1001
		err := db.Tx(ctx, func(ctx context.Context) error {
			for i := range many {
				if err := parents.Create(ctx, &TimedParent{Code: "A", Label: fmt.Sprint(i)}); err != nil {
					return err
				}
			}
			return parents.Create(ctx, &TimedParent{Code: "B", Label: "other"})
		})
		if err != nil {
			t.Fatal(err)
		}
		if n, err := parents.DeleteBy(ctx, "code", "A"); err != nil || n != many {
			t.Fatalf("DeleteBy = %d, %v; want %d", n, err, many)
		}
		if n, err := parents.Count(ctx); err != nil || n != 1 {
			t.Fatalf("Count = %d, %v; want the other alone", n, err)
		}
	})
}
