// Package datahook holds the hooks warp/data calls at points a test needs to
// reach: after a MySQL migration step, inside db.Diff's read transaction, and
// on every query a store runs. warp/data reads them; the tests in dbtest set
// them. It is internal, so only github.com/flakerimi/weft and the modules
// under that path (dbtest is one) can import it, and an app never can.
package datahook

import (
	"context"
	"database/sql"
	"sync"
)

// Querier is what the diff hook is given: the statements of db.Diff's read
// transaction.
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

var (
	mu            sync.Mutex
	migrationStep func(migName string, stepNum int) error
	diff          func(ctx context.Context, q Querier) error
	queries       = map[any]func(string){}
)

// SetMigrationStep sets the function called on MySQL after step stepNum
// (from 1) of migration migName commits its DDL and before _warp_migrations
// records it; nil clears it.
func SetMigrationStep(fn func(migName string, stepNum int) error) {
	mu.Lock()
	defer mu.Unlock()
	migrationStep = fn
}

// MigrationStep is the function SetMigrationStep set, or nil.
func MigrationStep() func(migName string, stepNum int) error {
	mu.Lock()
	defer mu.Unlock()
	return migrationStep
}

// SetDiff sets the function called inside db.Diff's read transaction; nil
// clears it.
func SetDiff(fn func(ctx context.Context, q Querier) error) {
	mu.Lock()
	defer mu.Unlock()
	diff = fn
}

// Diff is the function SetDiff set, or nil.
func Diff() func(ctx context.Context, q Querier) error {
	mu.Lock()
	defer mu.Unlock()
	return diff
}

// SetQuery sets the function called with the SQL of every query the stores
// of db (a *data.DB) run; nil clears it.
func SetQuery(db any, fn func(query string)) {
	mu.Lock()
	defer mu.Unlock()
	if fn == nil {
		delete(queries, db)
		return
	}
	queries[db] = fn
}

// Query is the function SetQuery set for db, or nil.
func Query(db any) func(query string) {
	mu.Lock()
	defer mu.Unlock()
	return queries[db]
}
