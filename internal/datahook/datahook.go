// Package datahook holds the hooks warp/data calls at points a test needs to
// reach: after a MySQL migration step, inside db.Diff's read transaction, and
// on every query a store runs. warp/data reads them; the tests in dbtest set
// them. It is internal, so only github.com/flakerimi/weft and the modules
// under that path (dbtest is one) can import it, and an app never can.
package datahook

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"reflect"
	"sync"
	"time"
)

// FileFieldDescriber inspects a struct field on app and reports its format
// ("image" or "file"), accept, max size in bytes, and upload path when it is a
// file field.
type FileFieldDescriber func(app any, owner reflect.Type, f reflect.StructField) (format, accept string, maxBytes int64, upload string, ok bool)

var (
	userIDLookup         func(ctx context.Context) (int64, bool)
	requestUserIDLookup  func(r *http.Request) (int64, bool)
	pendingSweeper       func(ctx context.Context, db, fs any, maxAge time.Duration) error
	fileDescriber        FileFieldDescriber
	fileMatcher          func(t reflect.Type) bool
	routeUploadsLookup   func(app any, method, path string) map[string]string
	moduleRequireHook    func(app any, module, sentence string)
	moduleHasHook        func(app any, name string) bool
	uploadTimeoutForTest = map[any]time.Duration{}
)

// SetUserIDLookup registers the function warp/data calls to read the signed-in
// user's ID from a request context.
func SetUserIDLookup(fn func(ctx context.Context) (int64, bool)) {
	mu.Lock()
	defer mu.Unlock()
	userIDLookup = fn
}

// UserID returns the signed-in user's ID from ctx when SetUserIDLookup was registered.
func UserID(ctx context.Context) (int64, bool) {
	mu.Lock()
	fn := userIDLookup
	mu.Unlock()
	if fn == nil {
		return 0, false
	}
	return fn(ctx)
}

// SetRequestUserIDLookup registers the function warp/data calls to read the
// signed-in user's ID directly from an *http.Request (even on an unguarded route).
func SetRequestUserIDLookup(fn func(r *http.Request) (int64, bool)) {
	mu.Lock()
	defer mu.Unlock()
	requestUserIDLookup = fn
}

// UserIDFromRequest returns the signed-in user's ID from r when SetRequestUserIDLookup
// was registered.
func UserIDFromRequest(r *http.Request) (int64, bool) {
	mu.Lock()
	fn := requestUserIDLookup
	mu.Unlock()
	if fn == nil || r == nil {
		return 0, false
	}
	return fn(r)
}

// SetFileDescriber registers the callback warp.Describe uses to populate
// Format, Accept, Max and Upload on *data.File fields, and the matcher
// warp's JSON binder uses to map malformed *data.File values to 422.
func SetFileDescriber(fn FileFieldDescriber, isFileType func(t reflect.Type) bool) {
	mu.Lock()
	defer mu.Unlock()
	fileDescriber = fn
	fileMatcher = isFileType
}

// SetRouteUploadsLookup registers the callback warp.Describe uses to populate
// per-resource upload paths on RouteInfo.Uploads.
func SetRouteUploadsLookup(fn func(app any, method, path string) map[string]string) {
	mu.Lock()
	defer mu.Unlock()
	routeUploadsLookup = fn
}

// RouteUploads returns the per-field upload paths for the given route on app,
// if registered by data.Resource.
func RouteUploads(app any, method, path string) map[string]string {
	mu.Lock()
	fn := routeUploadsLookup
	mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(app, method, path)
}

// DescribeFileField calls the registered FileFieldDescriber, if any.
func DescribeFileField(app any, owner reflect.Type, f reflect.StructField) (format, accept string, maxBytes int64, upload string, ok bool) {
	mu.Lock()
	fn := fileDescriber
	mu.Unlock()
	if fn == nil {
		return "", "", 0, "", false
	}
	return fn(app, owner, f)
}

// IsFileType reports whether t is data.File or *data.File.
func IsFileType(t reflect.Type) bool {
	mu.Lock()
	fn := fileMatcher
	mu.Unlock()
	if fn == nil || t == nil {
		return false
	}
	return fn(t)
}

// SetAppModuleHooks registers the functions warp provides to require a module
// with a custom sentence and to check whether a module is listed on an *warp.App.
func SetAppModuleHooks(requireFn func(app any, module, sentence string), hasFn func(app any, name string) bool) {
	mu.Lock()
	defer mu.Unlock()
	moduleRequireHook = requireFn
	moduleHasHook = hasFn
}

// RequireModule records that app must list module, or else report sentence as
// a registration mistake.
func RequireModule(app any, module, sentence string) {
	mu.Lock()
	fn := moduleRequireHook
	mu.Unlock()
	if fn != nil {
		fn(app, module, sentence)
	}
}

// HasModule reports whether app lists a module named name.
func HasModule(app any, name string) bool {
	mu.Lock()
	fn := moduleHasHook
	mu.Unlock()
	if fn == nil {
		return false
	}
	return fn(app, name)
}

// SetUploadTimeout overrides the per-upload deadline on app (a *warp.App) for
// tests; values <= 0 clear it.
func SetUploadTimeout(app any, d time.Duration) {
	mu.Lock()
	defer mu.Unlock()
	if d <= 0 {
		delete(uploadTimeoutForTest, app)
		return
	}
	uploadTimeoutForTest[app] = d
}

// UploadTimeout returns the test upload deadline set for app, or 0.
func UploadTimeout(app any) time.Duration {
	mu.Lock()
	defer mu.Unlock()
	return uploadTimeoutForTest[app]
}

// SetPendingSweeper registers the function warp/storage calls to sweep expired
// pending files in _warp_files.
func SetPendingSweeper(fn func(ctx context.Context, db, fs any, maxAge time.Duration) error) {
	mu.Lock()
	defer mu.Unlock()
	pendingSweeper = fn
}

// SweepPendingFiles runs the registered pending-file sweeper.
func SweepPendingFiles(ctx context.Context, db, fs any, maxAge time.Duration) error {
	mu.Lock()
	fn := pendingSweeper
	mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(ctx, db, fs, maxAge)
}

// FileStore is the disk storage backend provided by storage.Module() through
// warp.Provide.
type FileStore interface {
	Save(ctx context.Context, r io.Reader) (key, sha256 string, size int64, err error)
	Open(key string) (io.ReadSeekCloser, error)
	Remove(key string) error
}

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
