package main

import (
	"os"
	"os/exec"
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

	// 1. Before the app has started, the SQLite database file (data/myapp.db) does not exist yet:
	// weft db exits 1, lists the missing tables (users and products), and does NOT create data/myapp.db (even if data/ exists)!
	dbPath := filepath.Join(app, "data", "myapp.db")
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
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatal(err)
	}
	code, _, errs = runCmd("db")
	if code != 1 {
		t.Fatalf("weft db with empty data/ dir: exit %d, errs=%q", code, errs)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("weft db created %s when data/ directory existed", dbPath)
	}

	// 1b. Create an existing SQLite database in DELETE journal mode at data/myapp.db,
	// run weft db, and verify its header bytes 18..19 remain 01 01 (never transitioned to WAL).
	initTestFile := filepath.Join(app, "delete_mode_init_test.go")
	initSrc := `package main
import (
	"database/sql"
	"testing"
)
func TestInitDeleteModeDB(t *testing.T) {
	c, err := sql.Open("sqlite", "file:data/myapp.db")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Exec("PRAGMA journal_mode=DELETE; CREATE TABLE marker (v INTEGER); INSERT INTO marker VALUES (23);"); err != nil {
		t.Fatal(err)
	}
}
`
	if err := os.WriteFile(initTestFile, []byte(initSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	initCmd := exec.Command("go", "test", "-run", "^TestInitDeleteModeDB$", ".")
	initCmd.Dir = app
	if outBytes, err := initCmd.CombinedOutput(); err != nil {
		t.Fatalf("init DELETE-mode SQLite file: %v\n%s", err, outBytes)
	}
	if err := os.Remove(initTestFile); err != nil {
		t.Fatal(err)
	}
	hdrBefore, err := os.ReadFile(dbPath)
	if err != nil || len(hdrBefore) < 20 || hdrBefore[18] != 1 || hdrBefore[19] != 1 {
		t.Fatalf("expected DELETE mode header 01 01 before weft db, got err=%v", err)
	}
	code, out, errs = runCmd("db")
	if code != 1 || !strings.Contains(out, "products") {
		t.Fatalf("weft db on DELETE-mode DB: exit %d, out=%q, errs=%q", code, out, errs)
	}
	hdrAfter, err := os.ReadFile(dbPath)
	if err != nil || len(hdrAfter) < 20 || hdrAfter[18] != 1 || hdrAfter[19] != 1 {
		t.Fatalf("weft db mutated DELETE mode header bytes 18..19 from 01 01 to %02x %02x", hdrAfter[18], hdrAfter[19])
	}
	if err := os.Remove(dbPath); err != nil {
		t.Fatal(err)
	}

	// 2. Run the app's story or start the app once so the database is migrated, then verify weft db exits 0.
	// Note: TestStory uses a temp DB, so let's start the app against data/app.db via startApp!
	if code, out, errs := build(t); code != 0 {
		t.Fatalf("weft build: exit %d: %s%s", code, out, errs)
	}
	_, _, _ = startApp(t, filepath.Join(app, "myapp"), app)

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
