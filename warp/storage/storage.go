// Package storage keeps files uploaded for data.File fields on disk under
// STORAGE_DIR, named by a 32-character random hex key, and sweeps pending
// uploads older than 24 hours.
package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flakerimi/weft/internal/datahook"
	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
)

const (
	defaultStorageDir   = "data/files"
	defaultStorageMaxMB = 10
	pendingMaxAge       = 24 * time.Hour
	defaultSweepEvery   = time.Hour
)

var validKey = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Option configures the storage module for tests.
type Option func(*module)

// SweepEvery sets how often the background sweeper runs (default 1 hour).
func SweepEvery(d time.Duration) Option {
	return func(m *module) {
		if d > 0 {
			m.sweepEvery = d
		}
	}
}

// Module returns the storage module, named "storage", which needs data.Module()
// before it.
//
// Settings in .env:
//   - STORAGE: "local" (the default when unset); any other value is a start error.
//   - STORAGE_DIR: directory created at start with mode 0700 (default "data/files").
//   - STORAGE_MAX_MB: default max upload size in MiB when a field has no max= (default 10).
func Module(opts ...Option) warp.Module {
	m := &module{
		maxBytes:   defaultStorageMaxMB << 20,
		sweepEvery: defaultSweepEvery,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	return m
}

// FileStore is the disk storage backend provided by storage.Module() through
// warp.Provide.
type FileStore = datahook.FileStore

// Sweep runs one pending-file sweep immediately on app's storage module.
func Sweep(ctx context.Context, app *warp.App) error {
	fs, ok := warp.Lookup[datahook.FileStore](app)
	if !ok || fs == nil {
		return errors.New("storage: Sweep was given an app without storage.Module(); list storage.Module() in app/modules.go.")
	}
	if m, ok := fs.(*module); ok {
		return datahook.SweepPendingFiles(ctx, m.db, m, pendingMaxAge)
	}
	return datahook.SweepPendingFiles(ctx, data.For(app), fs, pendingMaxAge)
}

type module struct {
	app        *warp.App
	db         *data.DB
	sweepEvery time.Duration

	mu         sync.RWMutex
	dir        string
	maxBytes   int64
	stopCancel context.CancelFunc
	stopDone   chan struct{}
}

func (m *module) Name() string { return "storage" }

func (m *module) Register(app *warp.App) error {
	m.app = app
	m.db = data.For(app)
	warp.Provide[datahook.FileStore](app, m)
	return nil
}

func (m *module) Start(ctx context.Context) error {
	cfg := m.app.Config()
	driver := strings.TrimSpace(cfg.Get("STORAGE"))
	switch driver {
	case "", "local":
	default:
		return fmt.Errorf("STORAGE is %q; set it to local in .env.", driver)
	}

	dir := strings.TrimSpace(cfg.Get("STORAGE_DIR"))
	if dir == "" {
		dir = defaultStorageDir
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("STORAGE_DIR %q cannot be created (%v); check its path and permissions in .env.", dir, err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("STORAGE_DIR %q permissions cannot be set (%v); check its path and permissions in .env.", dir, err)
	}

	maxBytes := int64(defaultStorageMaxMB) << 20
	if raw := strings.TrimSpace(cfg.Get("STORAGE_MAX_MB")); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 1 || n > (1<<62)>>20 {
			return fmt.Errorf("STORAGE_MAX_MB is %q; set it to a whole number of megabytes, 1 or more, in .env.", raw)
		}
		maxBytes = n << 20
	}

	sweepCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.mu.Lock()
	m.dir = dir
	m.maxBytes = maxBytes
	m.stopCancel = cancel
	m.stopDone = done
	m.mu.Unlock()

	if err := datahook.SweepPendingFiles(ctx, m.db, m, pendingMaxAge); err != nil {
		cancel()
		close(done)
		return err
	}

	go func() {
		defer close(done)
		ticker := time.NewTicker(m.sweepEvery)
		defer ticker.Stop()
		for {
			select {
			case <-sweepCtx.Done():
				return
			case <-ticker.C:
				_ = datahook.SweepPendingFiles(sweepCtx, m.db, m, pendingMaxAge)
			}
		}
	}()
	return nil
}

func (m *module) Stop(ctx context.Context) error {
	m.mu.Lock()
	cancel := m.stopCancel
	done := m.stopDone
	m.stopCancel = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (m *module) MaxBytes() int64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.maxBytes
}

func (m *module) rootDir() (string, error) {
	m.mu.RLock()
	dir := m.dir
	m.mu.RUnlock()
	if dir == "" {
		return "", errors.New("storage: the storage module was used before the app started; use it from a handler, or after Start.")
	}
	return dir, nil
}

// Save writes r to <dir>/<key[0:2]>/<key>.tmp, computing its SHA-256 and byte
// size, and renames it to <dir>/<key[0:2]>/<key>. If r fails or ctx ends, the
// temporary file is removed. All operations are confined to STORAGE_DIR through
// os.OpenRoot.
func (m *module) Save(ctx context.Context, r io.Reader) (key, sumHex string, size int64, err error) {
	dir, err := m.rootDir()
	if err != nil {
		return "", "", 0, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", "", 0, fmt.Errorf("storage: cannot open STORAGE_DIR %s (%w); check that STORAGE_DIR is writable and has free space.", dir, err)
	}
	defer root.Close()
	var rawKey [16]byte
	if _, err := rand.Read(rawKey[:]); err != nil {
		return "", "", 0, fmt.Errorf("storage: cannot generate random key (%w); check the system random source.", err)
	}
	key = hex.EncodeToString(rawKey[:])
	sub := key[:2]
	subDir := filepath.Join(dir, sub)
	if err := root.Mkdir(sub, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", "", 0, fmt.Errorf("storage: cannot create directory %s (%w); check that STORAGE_DIR is writable and has free space.", subDir, err)
	}
	tmpRel := sub + "/" + key + ".tmp"
	finalRel := sub + "/" + key
	tmpPath := filepath.Join(subDir, key+".tmp")
	finalPath := filepath.Join(subDir, key)
	f, err := root.OpenFile(tmpRel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", "", 0, fmt.Errorf("storage: cannot create temporary file %s (%w); check that STORAGE_DIR is writable and has free space.", tmpPath, err)
	}
	cleanupTmp := func() {
		_ = f.Close()
		_ = root.Remove(tmpRel)
	}
	h := sha256.New()
	buf := make([]byte, 32*1024)
	for {
		if err := ctx.Err(); err != nil {
			cleanupTmp()
			return "", "", 0, err
		}
		n, readErr := r.Read(buf)
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				cleanupTmp()
				return "", "", 0, fmt.Errorf("storage: cannot write file %s (%w); check that STORAGE_DIR is writable and has free space.", tmpPath, wErr)
			}
			_, _ = h.Write(buf[:n])
			size += int64(n)
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			cleanupTmp()
			return "", "", 0, readErr
		}
	}
	if err := f.Close(); err != nil {
		_ = root.Remove(tmpRel)
		return "", "", 0, fmt.Errorf("storage: cannot close file %s (%w); check that STORAGE_DIR is writable and has free space.", tmpPath, err)
	}
	if err := root.Rename(tmpRel, finalRel); err != nil {
		_ = root.Remove(tmpRel)
		return "", "", 0, fmt.Errorf("storage: cannot move file %s into place (%w); check that STORAGE_DIR is writable and has free space.", finalPath, err)
	}
	sumHex = hex.EncodeToString(h.Sum(nil))
	return key, sumHex, size, nil
}

// ListOldKeys returns the keys of stored files in STORAGE_DIR whose modification
// time is before cutoff, and removes any <2 hex>/<32 hex>.tmp files whose
// modification time is before cutoff. It looks only inside real (non-symlink)
// two-hex directories confined to STORAGE_DIR through os.OpenRoot, and never
// touches files or folders that do not match warp's own <2 hex>/<32 hex> or
// <2 hex>/<32 hex>.tmp shape.
func (m *module) ListOldKeys(cutoff time.Time) ([]string, error) {
	dir, err := m.rootDir()
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var keys []string
	for b := range 256 {
		sub := fmt.Sprintf("%02x", b)
		subInfo, err := root.Lstat(sub)
		if err != nil || subInfo.Mode()&os.ModeSymlink != 0 || !subInfo.IsDir() {
			continue
		}
		subFile, err := root.Open(sub)
		if err != nil {
			continue
		}
		entries, readErr := subFile.ReadDir(-1)
		_ = subFile.Close()
		if readErr != nil {
			continue
		}
		for _, d := range entries {
			if !d.Type().IsRegular() {
				continue
			}
			base := d.Name()
			isTmp := strings.HasSuffix(base, ".tmp")
			key := strings.TrimSuffix(base, ".tmp")
			if !validKey.MatchString(key) || key[:2] != sub {
				continue
			}
			info, err := d.Info()
			if err != nil || !info.ModTime().Before(cutoff) {
				continue
			}
			if isTmp {
				_ = root.Remove(sub + "/" + base)
				continue
			}
			keys = append(keys, key)
		}
	}
	return keys, nil
}

// Open opens the file stored at <dir>/<key[0:2]>/<key> for reading and seeking.
func (m *module) Open(key string) (io.ReadSeekCloser, error) {
	if !validKey.MatchString(key) {
		return nil, fs.ErrNotExist
	}
	dir, err := m.rootDir()
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(key[:2] + "/" + key)
}

// Remove deletes the file stored at <dir>/<key[0:2]>/<key>. A missing file is
// not an error.
func (m *module) Remove(key string) error {
	if !validKey.MatchString(key) {
		return nil
	}
	dir, err := m.rootDir()
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	defer root.Close()
	err = root.Remove(key[:2] + "/" + key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
