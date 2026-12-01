package dbtest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/events"
	"github.com/flakerimi/weft/warp/warptest"
)

func TestStoreEventsAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		var products *data.Store[Product]
		var softItems *data.Store[SoftItem]
		c := warptest.New(t, vars, data.Module(), events.Module(), moduleFunc{"products", func(app *warp.App) {
			db := data.For(app)
			products = data.NewStore[Product](db, "products")
			softItems = data.NewStore[SoftItem](db, "soft_items")
			data.Resource(app, "/products", products, data.Each(warp.Permission("products:read")))
		}})
		db := data.For(c.App)
		bus := events.For(c.App)
		if bus == nil {
			t.Fatal("events.For(c.App) = nil")
		}

		// data.Resource declared the store's topic with the list route's permission.
		perm, ok := bus.Permission("products")
		if !ok || perm != "products:read" {
			t.Fatalf("bus.Permission(products) = (%q, %v), want (\"products:read\", true)", perm, ok)
		}

		var got []string
		bus.On("*", func(_ context.Context, e events.Event) {
			got = append(got, e.Name+":"+string(e.Data))
		})

		// 1. Create, update and delete give products.created, .updated and .deleted
		// with {"id":n}, in order, after commit.
		err := db.Tx(ctx, func(txCtx context.Context) error {
			p := Product{Name: "Lamp", Price: 12, Status: "live"}
			if err := products.Create(txCtx, &p); err != nil {
				return err
			}
			if _, err := products.Update(txCtx, p.ID, &Product{Price: 18}, []string{"price"}); err != nil {
				return err
			}
			// Nothing delivered before Tx commits.
			if len(got) != 0 {
				t.Fatalf("events delivered before commit: %v", got)
			}
			return products.Delete(txCtx, p.ID)
		})
		if err != nil {
			t.Fatalf("Tx = %v", err)
		}
		want := []string{
			`products.created:{"id":1}`,
			`products.updated:{"id":1}`,
			`products.deleted:{"id":1}`,
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("events after create/update/delete = %v, want %v", got, want)
		}

		// 2. A soft delete gives deleted, and DeleteBy on a soft store gives changed.
		got = nil
		s1 := SoftItem{Name: "Chair", Price: 30, Status: "draft"}
		s2 := SoftItem{Name: "Stool", Price: 20, Status: "draft"}
		if err := softItems.Create(ctx, &s1); err != nil {
			t.Fatal(err)
		}
		if err := softItems.Create(ctx, &s2); err != nil {
			t.Fatal(err)
		}
		if err := softItems.Delete(ctx, s1.ID); err != nil {
			t.Fatal(err)
		}
		n, err := softItems.DeleteBy(ctx, "status", "draft")
		if err != nil || n != 1 {
			t.Fatalf("soft DeleteBy = (%d, %v), want (1, nil)", n, err)
		}
		wantSoft := []string{
			`soft_items.created:{"id":1}`,
			`soft_items.created:{"id":2}`,
			`soft_items.deleted:{"id":1}`,
			`soft_items.changed:{"count":1}`,
		}
		if !reflect.DeepEqual(got, wantSoft) {
			t.Fatalf("events on soft store = %v, want %v", got, wantSoft)
		}

		// 3. DeleteBy and DeleteBefore give one products.changed with {"count":n}
		// (and nothing when count == 0).
		got = nil
		p1 := Product{Name: "A", Price: 10, Status: "draft"}
		p2 := Product{Name: "B", Price: 20, Status: "draft"}
		p3 := Product{Name: "C", Price: 30, Status: "live"}
		for _, p := range []*Product{&p1, &p2, &p3} {
			if err := products.Create(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		got = nil
		n, err = products.DeleteBy(ctx, "status", "draft")
		if err != nil || n != 2 {
			t.Fatalf("DeleteBy = (%d, %v), want (2, nil)", n, err)
		}
		n0, err := products.DeleteBy(ctx, "status", "draft")
		if err != nil || n0 != 0 {
			t.Fatalf("DeleteBy empty = (%d, %v), want (0, nil)", n0, err)
		}
		nBefore, err := products.DeleteBefore(ctx, "created_at", time.Now().UTC().Add(time.Hour))
		if err != nil || nBefore != 1 {
			t.Fatalf("DeleteBefore = (%d, %v), want (1, nil)", nBefore, err)
		}
		wantBulk := []string{
			`products.changed:{"count":2}`,
			`products.changed:{"count":1}`,
		}
		if !reflect.DeepEqual(got, wantBulk) {
			t.Fatalf("events after DeleteBy/DeleteBefore = %v, want %v", got, wantBulk)
		}

		// 4. A store write inside a Tx that returns an error gives nothing.
		got = nil
		boom := errors.New("abort tx")
		err = db.Tx(ctx, func(txCtx context.Context) error {
			p := Product{Name: "Ghost", Price: 50, Status: "live"}
			if err := products.Create(txCtx, &p); err != nil {
				return err
			}
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("rollback Tx = %v, want %v", err, boom)
		}
		if len(got) != 0 {
			t.Fatalf("events after rollback = %v, want none", got)
		}

		// 4b. warp.AfterTx and warp.AfterTxFor run on both commit (committed=true)
		// and rollback (committed=false) of db.Tx on all three engines.
		var txHooks []string
		if err := db.Tx(ctx, func(txCtx context.Context) error {
			warp.AfterTx(txCtx, func(_ context.Context, committed bool) {
				if committed {
					txHooks = append(txHooks, "afterTx:commit")
				} else {
					txHooks = append(txHooks, "afterTx:rollback")
				}
			})
			warp.AfterTxFor(txCtx, db, func(_ context.Context, committed bool) {
				if committed {
					txHooks = append(txHooks, "afterTxFor:commit")
				} else {
					txHooks = append(txHooks, "afterTxFor:rollback")
				}
			})
			return nil
		}); err != nil {
			t.Fatalf("AfterTx commit Tx = %v", err)
		}
		_ = db.Tx(ctx, func(txCtx context.Context) error {
			warp.AfterTx(txCtx, func(_ context.Context, committed bool) {
				if committed {
					txHooks = append(txHooks, "afterTx:commit")
				} else {
					txHooks = append(txHooks, "afterTx:rollback")
				}
			})
			warp.AfterTxFor(txCtx, db, func(_ context.Context, committed bool) {
				if committed {
					txHooks = append(txHooks, "afterTxFor:commit")
				} else {
					txHooks = append(txHooks, "afterTxFor:rollback")
				}
			})
			return boom
		})
		wantHooks := []string{"afterTx:commit", "afterTxFor:commit", "afterTx:rollback", "afterTxFor:rollback"}
		if !reflect.DeepEqual(txHooks, wantHooks) {
			t.Fatalf("AfterTx hooks across commit and rollback = %v, want %v", txHooks, wantHooks)
		}

		// 5. Module order: events.Module() listed last (after data.Resource), or not at all.
		// Listed last:
		var lastStore *data.Store[Product]
		var publicStore *data.Store[SoftItem]
		cLast := warptest.New(t, vars, data.Module(), moduleFunc{"products", func(app *warp.App) {
			db := data.For(app)
			lastStore = data.NewStore[Product](db, "last_products")
			publicStore = data.NewStore[SoftItem](db, "public_items")
			data.Resource(app, "/last_products", lastStore, data.Each(warp.Permission("products:read")))
			data.Resource(app, "/public_items", publicStore)
		}}, events.Module())
		busLast := events.For(cLast.App)
		if perm, ok := busLast.Permission("last_products"); !ok || perm != "products:read" {
			t.Fatalf("events listed last: Permission(last_products) = (%q, %v), want (\"products:read\", true)", perm, ok)
		}
		if perm, ok := busLast.Permission("public_items"); !ok || perm != events.Public {
			t.Fatalf("events listed last: Permission(public_items) = (%q, %v), want (%q, true)", perm, ok, events.Public)
		}
		var lastEvents []string
		busLast.On("*", func(_ context.Context, e events.Event) {
			lastEvents = append(lastEvents, e.Name)
		})
		lp := Product{Name: "Last", Price: 11, Status: "live"}
		if err := lastStore.Create(ctx, &lp); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(lastEvents, []string{"last_products.created"}) {
			t.Fatalf("events listed last emitted %v, want [last_products.created]", lastEvents)
		}

		// Not listed at all:
		_, plainStore := withResourceAt[Product](t, vars)
		plain := Product{Name: "Plain", Price: 5, Status: "live"}
		if err := plainStore.Create(ctx, &plain); err != nil {
			t.Fatalf("plain Create without events.Module() = %v", err)
		}
		if _, err := plainStore.Update(ctx, plain.ID, &Product{Price: 6}, []string{"price"}); err != nil {
			t.Fatalf("plain Update without events.Module() = %v", err)
		}
		if err := plainStore.Delete(ctx, plain.ID); err != nil {
			t.Fatalf("plain Delete without events.Module() = %v", err)
		}
	})
}
