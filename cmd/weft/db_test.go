package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDBCommand(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a created app")
	}
	app := scaffoldedApp(t)
	if code, out, errs := scaffold(t, "product", "name:string:required:unique", "price:float:min=0", "--api"); code != 0 {
		t.Fatalf("scaffold product: exit %d: %s%s", code, out, errs)
	}

	// 1. Before the app has started, the SQLite database file does not exist yet:
	// weft db exits 1, lists the missing tables (users and products), and does NOT create data/app.db!
	dbPath := filepath.Join(app, "data", "app.db")
	code, out, errs := runCmd("db")
	if code != 1 {
		t.Fatalf("weft db before start: exit %d, out=%q, errs=%q", code, out, errs)
	}
	for _, want := range []string{"TABLE", "users", "products", "missing", "table"} {
		if !strings.Contains(out, want) {
			t.Fatalf("weft db output missing %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("weft db created %s on a non-existent database", dbPath)
	}

	// 2. Run the app's story or start the app once so the database is migrated, then verify weft db exits 0.
	// Note: TestStory uses a temp DB, so let's start the app against data/app.db via startApp!
	if code, out, errs := build(t); code != 0 {
		t.Fatalf("weft build: exit %d: %s%s", code, out, errs)
	}
	_, _ = startApp(t, filepath.Join(app, "myapp"), app)

	code, out, errs = runCmd("db")
	if code != 0 || out != "The database matches the app's records.\n" {
		t.Fatalf("weft db on synced DB: exit %d, out=%q, errs=%q", code, out, errs)
	}

	// 3. Add a new resource (order) without restarting the app: weft db exits 1 and shows orders table missing.
	if code, out, errs := scaffold(t, "order", "code:string:required", "--api"); code != 0 {
		t.Fatalf("scaffold order: exit %d: %s%s", code, out, errs)
	}
	code, out, errs = runCmd("db")
	if code != 1 || !strings.Contains(out, "orders") || !strings.Contains(out, "missing") {
		t.Fatalf("weft db after adding order: exit %d, out=%q, errs=%q", code, out, errs)
	}
}
