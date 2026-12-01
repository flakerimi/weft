package dbtest

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/warptest"
)

type AuditEntry struct {
	data.Record
	Action string `json:"action" warp:"required"`
	ItemID int64  `json:"item_id"`
}

func TestTxRunsHooksAfterCommitAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		var s *data.Store[Product]
		var audits *data.Store[AuditEntry]
		c := warptest.New(t, vars, data.Module(), stores{"products", func(db *data.DB) {
			s = data.NewStore[Product](db, "products")
			audits = data.NewStore[AuditEntry](db, "audits")
		}})
		db := data.For(c.App)

		// 1. A store write plus warp.AfterCommit inside db.Tx:
		// - the hook sees the committed row from a second connection;
		// - a nested Tx hook runs once, after the outer commit;
		// - I4: the hook receives a clean context (with outer values, no ended
		//   transaction) and can write an audit row in a transaction of its own.
		type reqKey struct{}
		reqCtx := context.WithValue(ctx, reqKey{}, "audit-trace")
		var events []string
		var createdID int64
		err := db.Tx(reqCtx, func(txCtx context.Context) error {
			p := Product{Name: "Lamp", Price: 15, Status: "live"}
			if err := s.Create(txCtx, &p); err != nil {
				return err
			}
			createdID = p.ID
			warp.AfterCommit(txCtx, func(hookCtx context.Context) {
				if got, _ := hookCtx.Value(reqKey{}).(string); got != "audit-trace" {
					t.Errorf("hookCtx lost outer value: got %q, want audit-trace", got)
				}
				// The transaction's connection has already been released back
				// to the pool, so InUse is 0 before the hook takes a connection.
				if inUse := db.SQL().Stats().InUse; inUse != 0 {
					t.Errorf("pool InUse inside AfterCommit hook = %d, want 0", inUse)
				}
				// Open a second connection while holding the first so we prove
				// another connection sees the committed row.
				c1, err := db.SQL().Conn(hookCtx)
				if err != nil {
					t.Errorf("first connection: %v", err)
					return
				}
				defer c1.Close()
				c2, err := db.SQL().Conn(hookCtx)
				if err != nil {
					t.Errorf("second connection: %v", err)
					return
				}
				defer c2.Close()
				var name string
				if err := c2.QueryRowContext(hookCtx, "SELECT name FROM products WHERE id = 1").Scan(&name); err != nil {
					t.Errorf("hook reading committed row on second connection: %v", err)
					return
				}
				c2.Close()
				c1.Close()
				// Write an audit row using hookCtx in a transaction of its own.
				if err := db.Tx(hookCtx, func(auditTxCtx context.Context) error {
					return audits.Create(auditTxCtx, &AuditEntry{Action: "created:" + name, ItemID: createdID})
				}); err != nil {
					t.Errorf("hook writing audit row in its own Tx: %v", err)
					return
				}
				events = append(events, "outer:"+name)
			})
			return db.Tx(txCtx, func(innerCtx context.Context) error {
				warp.AfterCommit(innerCtx, func(hookCtx context.Context) {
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
		auditRow, err := audits.Get(ctx, 1)
		if err != nil || auditRow.Action != "created:Lamp" || auditRow.ItemID != 1 {
			t.Fatalf("auditRow = %+v, %v; want created:Lamp item 1", auditRow, err)
		}

		// N3: Even when the outer request context is cancelled after the commit
		// completes (as when a handler returns or the client disconnects while
		// after-commit hooks run), the hook's ctx survives and can still write an
		// audit row in a transaction of its own.
		reqCancelCtx, cancelReq := context.WithCancel(ctx)
		if err := db.Tx(reqCancelCtx, func(txCtx context.Context) error {
			warp.AfterCommit(txCtx, func(hookCtx context.Context) {
				cancelReq()
				if hookCtx.Err() != nil {
					t.Errorf("hookCtx.Err() = %v after outer request context cancelled, want nil", hookCtx.Err())
				}
				if err := db.Tx(hookCtx, func(auditTxCtx context.Context) error {
					return audits.Create(auditTxCtx, &AuditEntry{Action: "after-req-cancel", ItemID: createdID})
				}); err != nil {
					t.Errorf("hook writing audit row after outer request context cancelled: %v", err)
				}
			})
			return nil
		}); err != nil {
			t.Fatalf("Tx with outer request context cancelled in hook = %v", err)
		}
		auditRow2, err := audits.Get(ctx, 2)
		if err != nil || auditRow2.Action != "after-req-cancel" {
			t.Fatalf("auditRow2 = %+v, %v; want after-req-cancel", auditRow2, err)
		}

		// 2. After fn returns an error, the hook never runs.
		boom := errors.New("rollback please")
		ranOnError := false
		err = db.Tx(ctx, func(txCtx context.Context) error {
			if err := s.Create(txCtx, &Product{Name: "Desk", Price: 40, Status: "live"}); err != nil {
				return err
			}
			warp.AfterCommit(txCtx, func(context.Context) {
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

		// 3. I3: Across two databases, each transaction's hooks and store writes
		// attach only to their own database's transaction.
		otherVars := map[string]string{
			"DB_DRIVER": "sqlite",
			"DB_URL":    "file:" + filepath.Join(t.TempDir(), "second.db"),
		}
		_, s2 := shopAt[Product](t, otherVars)
		db2 := data.For(s2DB(c, otherVars, t, &s2))

		// Case A: db1 outer rolls back after db2 inner commits -> db2's hook runs, db1's does not.
		var crossLog []string
		_ = db.Tx(ctx, func(ctx1 context.Context) error {
			warp.AfterCommitFor(ctx1, db, func(context.Context) { crossLog = append(crossLog, "db1-committed") })
			if err := db2.Tx(ctx1, func(ctx2 context.Context) error {
				if err := s2.Create(ctx2, &Product{Name: "InDB2", Price: 9, Status: "live"}); err != nil {
					return err
				}
				warp.AfterCommit(ctx2, func(context.Context) { crossLog = append(crossLog, "db2-committed") })
				return nil
			}); err != nil {
				return err
			}
			return boom
		})
		if !reflect.DeepEqual(crossLog, []string{"db2-committed"}) {
			t.Fatalf("cross-DB Case A hooks = %v, want [db2-committed]", crossLog)
		}

		// Case B: db2 inner rolls back inside db1 outer that commits -> db2's hook never runs, db1's does.
		crossLog = nil
		if err := db.Tx(ctx, func(ctx1 context.Context) error {
			warp.AfterCommitFor(ctx1, db, func(context.Context) { crossLog = append(crossLog, "db1-committed") })
			_ = db2.Tx(ctx1, func(ctx2 context.Context) error {
				if err := s2.Create(ctx2, &Product{Name: "InDB2Rollback", Price: 9, Status: "live"}); err != nil {
					return err
				}
				warp.AfterCommit(ctx2, func(context.Context) { crossLog = append(crossLog, "db2-should-not-run") })
				return boom
			})
			return nil
		}); err != nil {
			t.Fatalf("cross-DB Case B outer Tx = %v", err)
		}
		if !reflect.DeepEqual(crossLog, []string{"db1-committed"}) {
			t.Fatalf("cross-DB Case B hooks = %v, want [db1-committed]", crossLog)
		}

		// 4. warp.AfterTx and warp.AfterTxFor run on both commit (committed=true)
		// and rollback (committed=false) on all three engines.
		var txLog []string
		if err := db.Tx(ctx, func(txCtx context.Context) error {
			warp.AfterTx(txCtx, func(_ context.Context, committed bool) {
				if committed {
					txLog = append(txLog, "afterTx:commit")
				} else {
					txLog = append(txLog, "afterTx:rollback")
				}
			})
			warp.AfterTxFor(txCtx, db, func(_ context.Context, committed bool) {
				if committed {
					txLog = append(txLog, "afterTxFor:commit")
				} else {
					txLog = append(txLog, "afterTxFor:rollback")
				}
			})
			return nil
		}); err != nil {
			t.Fatalf("AfterTx commit Tx = %v", err)
		}
		_ = db.Tx(ctx, func(txCtx context.Context) error {
			warp.AfterTx(txCtx, func(_ context.Context, committed bool) {
				if committed {
					txLog = append(txLog, "afterTx:commit")
				} else {
					txLog = append(txLog, "afterTx:rollback")
				}
			})
			warp.AfterTxFor(txCtx, db, func(_ context.Context, committed bool) {
				if committed {
					txLog = append(txLog, "afterTxFor:commit")
				} else {
					txLog = append(txLog, "afterTxFor:rollback")
				}
			})
			return boom
		})
		wantTxLog := []string{"afterTx:commit", "afterTxFor:commit", "afterTx:rollback", "afterTxFor:rollback"}
		if !reflect.DeepEqual(txLog, wantTxLog) {
			t.Fatalf("AfterTx hooks across commit and rollback = %v, want %v", txLog, wantTxLog)
		}
	})
}

func s2DB(_ *warptest.Client, vars map[string]string, t *testing.T, s2 **data.Store[Product]) *warp.App {
	t.Helper()
	c2 := warptest.New(t, vars, data.Module(), stores{"products", func(db *data.DB) {
		*s2 = data.NewStore[Product](db, "products")
	}})
	return c2.App
}

// TestStopDrainsWriteAndEndsStreamAllEngines verifies C1: a slow write in flight
// during a stop commits and answers 204 on all three engines, while an open
// Streaming route ends at once.
func TestStopDrainsWriteAndEndsStreamAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		var s *data.Store[Product]
		writeEntered := make(chan struct{})

		app := warp.New(warp.ConfigFrom(vars))
		app.Use(data.Module(), moduleFunc{"slow_test", func(a *warp.App) {
			db := data.For(a)
			s = data.NewStore[Product](db, "products")
			warp.Post(a, "/slow", func(rCtx context.Context, _ warp.None) (warp.None, error) {
				return warp.None{}, db.Tx(rCtx, func(txCtx context.Context) error {
					p := Product{Name: "InFlight", Price: 25, Status: "live"}
					if err := s.Create(txCtx, &p); err != nil {
						return err
					}
					close(writeEntered)
					time.Sleep(300 * time.Millisecond)
					// Another context-aware query inside the same Tx before commit:
					var count int
					if err := db.QueryRow(txCtx, "SELECT count(*) FROM products").Scan(&count); err != nil {
						return err
					}
					return nil
				})
			}, warp.Status(http.StatusNoContent))
			a.Handle("GET /stream", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("s"))
				http.NewResponseController(w).Flush()
				<-r.Context().Done()
			}), warp.Streaming())
		}})

		ln := listenTCP(t)
		runCtx, stopRun := context.WithCancel(context.Background())
		runDone := make(chan error, 1)
		go func() { runDone <- app.Run(runCtx, ln, nil) }()

		baseURL := "http://" + ln.Addr().String()
		// Wait until server is ready.
		waitForServer(t, ln.Addr().String())

		// N1: Keep the stream response body open and read the first byte before
		// stopping, so the server stream stays active until stopStreams cancels it.
		streamOpened := make(chan struct{})
		streamDone := make(chan error, 1)
		go func() {
			resp, err := http.Get(baseURL + "/api/stream")
			if err != nil {
				streamDone <- err
				return
			}
			defer resp.Body.Close()
			var b [1]byte
			if _, err := io.ReadFull(resp.Body, b[:]); err != nil {
				streamDone <- err
				return
			}
			close(streamOpened)
			_, _ = io.Copy(io.Discard, resp.Body)
			streamDone <- nil
		}()
		<-streamOpened

		type writeResult struct {
			status int
			err    error
		}
		writeDone := make(chan writeResult, 1)
		go func() {
			req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/slow", nil)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				writeDone <- writeResult{err: err}
				return
			}
			resp.Body.Close()
			writeDone <- writeResult{status: resp.StatusCode}
		}()
		<-writeEntered

		// Begin stopping the app while both the stream and the slow write are in flight.
		began := time.Now()
		stopRun()

		wRes := <-writeDone
		if wRes.err != nil || wRes.status != http.StatusNoContent {
			t.Fatalf("in-flight write during stop = (%d, %v), want (204, nil)", wRes.status, wRes.err)
		}
		if err := <-runDone; err != nil {
			t.Fatalf("app.Run = %v, want nil", err)
		}
		if took := time.Since(began); took >= 2*time.Second {
			t.Fatalf("stop took %v, want under 2s", took)
		}
		<-streamDone

		// Re-open the database to verify the row was committed.
		_, sCheck := shopAt[Product](t, vars)
		n, err := sCheck.Count(ctx)
		if err != nil || n != 1 {
			t.Fatalf("stored row count after stop = (%d, %v), want (1, nil)", n, err)
		}
	})
}

func listenTCP(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

func waitForServer(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("tcp", addr, 50*time.Millisecond)
		if err == nil {
			c.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("server at %s did not start listening", addr)
}
