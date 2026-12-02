package storage_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/storage"
)

type fakeDataModule struct{}

func (fakeDataModule) Name() string { return "data" }
func (fakeDataModule) Register(app *warp.App) error {
	warp.Provide(app, (*data.DB)(nil))
	return nil
}

func TestStorageModuleSettingsAndDisk(t *testing.T) {
	// 0. Needs data.Module() before it.
	noDataApp := warp.New(warp.ConfigFrom(nil))
	noDataApp.Use(storage.Module())
	if err := noDataApp.Err(); err == nil || !strings.Contains(err.Error(), `module "storage" needs the "data" module`) {
		t.Fatalf("Err without data.Module() = %v, want needs data sentence", err)
	}

	// 1. STORAGE must be local (or unset, defaulting to local).
	badApp := warp.New(warp.ConfigFrom(map[string]string{
		"STORAGE":     "s3",
		"STORAGE_DIR": t.TempDir(),
	}))
	badApp.Use(fakeDataModule{}, storage.Module())
	if err := badApp.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "STORAGE") {
		t.Fatalf("Start with STORAGE=s3 = %v, want sentence naming STORAGE", err)
	}

	// 2. Bad STORAGE_MAX_MB is refused at start.
	badMaxApp := warp.New(warp.ConfigFrom(map[string]string{
		"STORAGE_DIR":    t.TempDir(),
		"STORAGE_MAX_MB": "zero",
	}))
	badMaxApp.Use(fakeDataModule{}, storage.Module())
	if err := badMaxApp.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "STORAGE_MAX_MB") {
		t.Fatalf("Start with STORAGE_MAX_MB=zero = %v, want sentence naming STORAGE_MAX_MB", err)
	}

	// 3. Valid start creates STORAGE_DIR with mode 0700 and provides data.FileStore.
	dir := filepath.Join(t.TempDir(), "uploads")
	app := warp.New(warp.ConfigFrom(map[string]string{
		"STORAGE":        "local",
		"STORAGE_DIR":    dir,
		"STORAGE_MAX_MB": "5",
	}))
	app.Use(fakeDataModule{}, storage.Module())
	if err := app.Start(context.Background()); err != nil {
		t.Fatalf("Start = %v", err)
	}
	defer app.Stop(context.Background())

	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("Stat(%s) = %v, %v", dir, info, err)
	}
	// Windows has no such mode: a folder there reads 0777 whatever was asked.
	if mode := info.Mode().Perm(); mode != 0o700 && runtime.GOOS != "windows" {
		t.Fatalf("STORAGE_DIR mode = %04o, want 0700", mode)
	}

	fs, ok := warp.Lookup[storage.FileStore](app)
	if !ok || fs == nil {
		t.Fatal("warp.Lookup[storage.FileStore](app) = nil, false")
	}

	payload := []byte("hello weft storage")
	key, sum, size, err := fs.Save(context.Background(), bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("Save = %v", err)
	}
	if len(key) != 32 || size != int64(len(payload)) || len(sum) != 64 {
		t.Fatalf("Save = (key=%q, sum=%q, size=%d)", key, sum, size)
	}
	// Stored at <dir>/<key[0:2]>/<key>.
	diskPath := filepath.Join(dir, key[:2], key)
	if _, err := os.Stat(diskPath); err != nil {
		t.Fatalf("expected file at %s: %v", diskPath, err)
	}

	rc, err := fs.Open(key)
	if err != nil {
		t.Fatalf("Open(%q) = %v", key, err)
	}
	got, err := io.ReadAll(rc)
	rc.Close()
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("ReadAll = %q, %v; want %q", got, err, payload)
	}

	if err := fs.Remove(key); err != nil {
		t.Fatalf("Remove(%q) = %v", key, err)
	}
	if _, err := os.Stat(diskPath); !os.IsNotExist(err) {
		t.Fatalf("after Remove, Stat(%s) = %v, want IsNotExist", diskPath, err)
	}
}
