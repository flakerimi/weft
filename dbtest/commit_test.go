package dbtest

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
)

func TestTxRunsHooksAfterCommitAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		c, s := shopAt[Product](t, vars)
		db := data.For(c.App)

		// 1. A store write plus warp.AfterCommit inside db.Tx:
		// the hook sees the committed row from a second connection;
		// a nested Tx hook runs once, after the outer commit.
		var events []string
		var createdID int64
		err := db.Tx(ctx, func(txCtx context.Context) error {
			p := Product{Name: "Lamp", Price: 15, Status: "live"}
			if err := s.Create(txCtx, &p); err != nil {
				return err
			}
			createdID = p.ID
			warp.AfterCommit(txCtx, func() {
				// The transaction's connection has already been released back
				// to the pool, so InUse is 0 before the hook takes a connection.
				if inUse := db.SQL().Stats().InUse; inUse != 0 {
					t.Errorf("pool InUse inside AfterCommit hook = %d, want 0", inUse)
				}
				// Open a second connection while holding the first so we prove
				// another connection sees the committed row.
				c1, err := db.SQL().Conn(context.Background())
				if err != nil {
					t.Errorf("first connection: %v", err)
					return
				}
				defer c1.Close()
				c2, err := db.SQL().Conn(context.Background())
				if err != nil {
					t.Errorf("second connection: %v", err)
					return
				}
				defer c2.Close()
				var name string
				if err := c2.QueryRowContext(context.Background(), "SELECT name FROM products WHERE id = 1").Scan(&name); err != nil {
					t.Errorf("hook reading committed row on second connection: %v", err)
					return
				}
				events = append(events, "outer:"+name)
			})
			return db.Tx(txCtx, func(innerCtx context.Context) error {
				warp.AfterCommit(innerCtx, func() {
					events = append(events, "inner")
				})
				return nil
			})
		})
		if err != nil {
			t.Fatalf("Tx = %v", err)
		}
		if createdID != 1 {
			t.Fatalf("createdID = %d, want 1", createdID)
		}
		if want := []string{"outer:Lamp", "inner"}; !reflect.DeepEqual(events, want) {
			t.Fatalf("events = %v, want %v", events, want)
		}

		// 2. After fn returns an error, the hook never runs.
		boom := errors.New("rollback please")
		ranOnError := false
		err = db.Tx(ctx, func(txCtx context.Context) error {
			if err := s.Create(txCtx, &Product{Name: "Desk", Price: 40, Status: "live"}); err != nil {
				return err
			}
			warp.AfterCommit(txCtx, func() {
				ranOnError = true
			})
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("Tx = %v, want %v", err, boom)
		}
		if ranOnError {
			t.Fatal("AfterCommit hook ran when Tx returned an error")
		}
	})
}
