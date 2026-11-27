package dbtest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	neturl "net/url"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/warptest"
)

var (
	pgMu        sync.Mutex
	pgBaseURL   string
	pgContainer string
	pgStartErr  error
	pgSkip      bool

	mysqlMu        sync.Mutex
	mysqlBaseURL   string
	mysqlContainer string
	mysqlStartErr  error
	mysqlSkip      bool

	dbSeq          atomic.Uint64
	testRunID      string
	initialVolumes []string
)

func TestMain(m *testing.M) {
	testRunID = fmt.Sprintf("%d-%s", os.Getpid(), randomHex())
	if _, err := exec.LookPath("podman"); err == nil {
		initialVolumes, _ = listPodmanVolumes()
	}
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		if _, ok := <-sigCh; ok {
			_ = stopContainers()
			os.Exit(130)
		}
	}()
	var code int
	func() {
		defer func() {
			if r := recover(); r != nil {
				_ = stopContainers()
				panic(r)
			}
		}()
		code = m.Run()
	}()
	signal.Stop(sigCh)
	close(sigCh)
	if err := stopContainers(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

func randomHex() string {
	var b [4]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func listPodmanVolumes() ([]string, error) {
	out, err := exec.Command("podman", "volume", "ls", "--format", "{{.Name}}").Output()
	if err != nil {
		return nil, err
	}
	var names []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			names = append(names, line)
		}
	}
	slices.Sort(names)
	return names, nil
}

func stopContainers() error {
	var errs []string
	pgMu.Lock()
	pgName := pgContainer
	pgContainer = ""
	pgMu.Unlock()
	if pgName != "" {
		if out, err := exec.Command("podman", "rm", "-f", "-v", pgName).CombinedOutput(); err != nil {
			msg := strings.TrimSpace(string(out))
			if !strings.Contains(msg, "no such container") {
				errs = append(errs, fmt.Sprintf("dbtest: podman rm %s failed: %v (%s)", pgName, err, msg))
			}
		}
	}
	mysqlMu.Lock()
	myName := mysqlContainer
	mysqlContainer = ""
	mysqlMu.Unlock()
	if myName != "" {
		if out, err := exec.Command("podman", "rm", "-f", "-v", myName).CombinedOutput(); err != nil {
			msg := strings.TrimSpace(string(out))
			if !strings.Contains(msg, "no such container") {
				errs = append(errs, fmt.Sprintf("dbtest: podman rm %s failed: %v (%s)", myName, err, msg))
			}
		}
	}
	if _, err := exec.LookPath("podman"); err == nil && (pgName != "" || myName != "") {
		out, err := exec.Command("podman", "ps", "-a", "--filter", "label=weft-test-run="+testRunID, "--format", "{{.Names}}").CombinedOutput()
		if err != nil {
			errs = append(errs, fmt.Sprintf("dbtest: podman ps failed: %v (%s)", err, strings.TrimSpace(string(out))))
		} else {
			var left []string
			for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
				if line = strings.TrimSpace(line); line != "" {
					left = append(left, line)
				}
			}
			if len(left) > 0 {
				errs = append(errs, fmt.Sprintf("dbtest: weft-test-* containers from run %s still listed after TestMain: %s", testRunID, strings.Join(left, ", ")))
			}
		}
		if initialVolumes != nil {
			afterVols, err := listPodmanVolumes()
			if err != nil {
				errs = append(errs, fmt.Sprintf("dbtest: podman volume ls failed: %v", err))
			} else {
				var leaked []string
				for _, v := range afterVols {
					if !slices.Contains(initialVolumes, v) {
						leaked = append(leaked, v)
					}
				}
				if len(leaked) > 0 {
					errs = append(errs, fmt.Sprintf("dbtest: new podman volumes left after TestMain: %s", strings.Join(leaked, ", ")))
				}
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return nil
}

func containerHostPort(name string, containerPort int) (int, error) {
	out, err := exec.Command("podman", "port", name, strconv.Itoa(containerPort)).CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("podman port %s %d: %v (%s)", name, containerPort, err, strings.TrimSpace(string(out)))
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if i := strings.LastIndexByte(line, ':'); i >= 0 {
		port, err := strconv.Atoi(strings.TrimSpace(line[i+1:]))
		if err == nil && port > 0 {
			return port, nil
		}
	}
	return 0, fmt.Errorf("podman port %s %d returned %q", name, containerPort, strings.TrimSpace(string(out)))
}

func containerTailLogs(name string) string {
	out, _ := exec.Command("podman", "logs", "--tail", "40", name).CombinedOutput()
	s := strings.TrimSpace(string(out))
	if s == "" {
		return "no container logs"
	}
	return s
}

func reportEngineStartErr(t *testing.T, err error, canSkip bool) {
	t.Helper()
	if canSkip && !strings.EqualFold(os.Getenv("WEFT_TEST_ENGINES"), "required") {
		t.Skip(err.Error())
	}
	t.Fatal(err.Error())
}

func ensurePostgres(t *testing.T) string {
	t.Helper()
	if dsn := os.Getenv("WEFT_TEST_PG_DSN"); dsn != "" {
		return dsn
	}
	pgMu.Lock()
	defer pgMu.Unlock()
	if pgBaseURL != "" {
		return pgBaseURL
	}
	if pgStartErr != nil {
		reportEngineStartErr(t, pgStartErr, pgSkip)
	}
	if _, err := exec.LookPath("podman"); err != nil {
		pgStartErr = fmt.Errorf("PostgreSQL tests skipped: neither WEFT_TEST_PG_DSN nor podman is available.")
		pgSkip = true
		reportEngineStartErr(t, pgStartErr, pgSkip)
	}
	name := "weft-test-pg-" + randomHex()
	cmd := exec.Command("podman", "run", "-d", "--rm",
		"--pull=never",
		"--timeout", "1800",
		"--label", "weft-test-run="+testRunID,
		"--name", name,
		"--tmpfs", "/var/lib/postgresql",
		"-p", "127.0.0.1::5432",
		"-e", "POSTGRES_PASSWORD=weft",
		"-e", "POSTGRES_USER=weft",
		"-e", "POSTGRES_DB=weft",
		"docker.io/library/postgres:18-alpine",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		pgStartErr = fmt.Errorf("dbtest: podman could not start docker.io/library/postgres:18-alpine (%v: %s); start podman or pull docker.io/library/postgres:18-alpine.", err, strings.TrimSpace(string(out)))
		reportEngineStartErr(t, pgStartErr, false)
	}
	pgContainer = name
	port, err := containerHostPort(name, 5432)
	if err != nil {
		logs := containerTailLogs(name)
		exec.Command("podman", "rm", "-f", "-v", name).Run()
		pgContainer = ""
		pgStartErr = fmt.Errorf("dbtest: postgres container port lookup failed (%v; logs: %s).", err, logs)
		reportEngineStartErr(t, pgStartErr, false)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		if err := exec.Command("podman", "exec", name, "pg_isready", "-U", "weft", "-d", "weft", "-h", "127.0.0.1").Run(); err == nil {
			baseDSN := fmt.Sprintf("postgres://weft:weft@127.0.0.1:%d/weft?sslmode=disable", port)
			if db, err := sql.Open("pgx", baseDSN); err == nil {
				err = db.Ping()
				db.Close()
				if err == nil {
					pgBaseURL = baseDSN
					break
				}
			}
		}
		if time.Now().After(deadline) {
			logs := containerTailLogs(name)
			exec.Command("podman", "rm", "-f", "-v", name).Run()
			pgContainer = ""
			pgStartErr = fmt.Errorf("dbtest: postgres container did not become ready within 30 s (logs: %s).", logs)
			reportEngineStartErr(t, pgStartErr, false)
		}
		time.Sleep(150 * time.Millisecond)
	}
	return pgBaseURL
}

func pgEnv(t *testing.T) map[string]string {
	t.Helper()
	base := ensurePostgres(t)
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	dbName := fmt.Sprintf("weft_%d_%s", dbSeq.Add(1), randomHex())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE "`+dbName+`"`); err != nil {
		t.Fatalf("CREATE DATABASE %s: %v", dbName, err)
	}
	u, err := neturl.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + dbName
	dsn := u.String()
	t.Cleanup(func() {
		adm, err := sql.Open("pgx", base)
		if err != nil {
			return
		}
		defer adm.Close()
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		adm.ExecContext(c, `DROP DATABASE IF EXISTS "`+dbName+`" WITH (FORCE)`)
	})
	return map[string]string{"DB_DRIVER": "postgres", "DB_URL": dsn}
}

func ensureMySQL(t *testing.T) string {
	t.Helper()
	if dsn := os.Getenv("WEFT_TEST_MYSQL_DSN"); dsn != "" {
		return dsn
	}
	mysqlMu.Lock()
	defer mysqlMu.Unlock()
	if mysqlBaseURL != "" {
		return mysqlBaseURL
	}
	if mysqlStartErr != nil {
		reportEngineStartErr(t, mysqlStartErr, mysqlSkip)
	}
	if _, err := exec.LookPath("podman"); err != nil {
		mysqlStartErr = fmt.Errorf("MySQL tests skipped: neither WEFT_TEST_MYSQL_DSN nor podman is available.")
		mysqlSkip = true
		reportEngineStartErr(t, mysqlStartErr, mysqlSkip)
	}
	name := "weft-test-mysql-" + randomHex()
	cmd := exec.Command("podman", "run", "-d", "--rm",
		"--pull=never",
		"--timeout", "1800",
		"--label", "weft-test-run="+testRunID,
		"--name", name,
		"--tmpfs", "/var/lib/mysql",
		"-p", "127.0.0.1::3306",
		"-e", "MYSQL_ROOT_PASSWORD=weft",
		"-e", "MYSQL_DATABASE=weft",
		"docker.io/library/mysql:8.4",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		mysqlStartErr = fmt.Errorf("dbtest: podman could not start docker.io/library/mysql:8.4 (%v: %s); start podman or pull docker.io/library/mysql:8.4.", err, strings.TrimSpace(string(out)))
		reportEngineStartErr(t, mysqlStartErr, false)
	}
	mysqlContainer = name
	port, err := containerHostPort(name, 3306)
	if err != nil {
		logs := containerTailLogs(name)
		exec.Command("podman", "rm", "-f", "-v", name).Run()
		mysqlContainer = ""
		mysqlStartErr = fmt.Errorf("dbtest: mysql container port lookup failed (%v; logs: %s).", err, logs)
		reportEngineStartErr(t, mysqlStartErr, false)
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		if err := exec.Command("podman", "exec", name, "mysqladmin", "ping", "-h", "127.0.0.1", "-uroot", "-pweft", "--silent").Run(); err == nil {
			baseDSN := fmt.Sprintf("root:weft@tcp(127.0.0.1:%d)/weft?parseTime=true&loc=UTC", port)
			if db, err := sql.Open("mysql", baseDSN); err == nil {
				err = db.Ping()
				db.Close()
				if err == nil {
					mysqlBaseURL = baseDSN
					break
				}
			}
		}
		if time.Now().After(deadline) {
			logs := containerTailLogs(name)
			exec.Command("podman", "rm", "-f", "-v", name).Run()
			mysqlContainer = ""
			mysqlStartErr = fmt.Errorf("dbtest: mysql container did not become ready within 60 s (logs: %s).", logs)
			reportEngineStartErr(t, mysqlStartErr, false)
		}
		time.Sleep(250 * time.Millisecond)
	}
	return mysqlBaseURL
}

func mysqlEnv(t *testing.T) map[string]string {
	t.Helper()
	base := ensureMySQL(t)
	admin, err := sql.Open("mysql", base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	dbName := fmt.Sprintf("weft_%d_%s", dbSeq.Add(1), randomHex())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Create the database with no COLLATE clause so it takes the server's
	// default (utf8mb4_0900_ai_ci on MySQL 8.4), proving every table sets its
	// own COLLATE=utf8mb4_0900_bin.
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE `"+dbName+"`"); err != nil {
		t.Fatalf("CREATE DATABASE %s: %v", dbName, err)
	}
	dsn := replaceMySQLDB(base, dbName)
	t.Cleanup(func() {
		adm, err := sql.Open("mysql", base)
		if err != nil {
			return
		}
		defer adm.Close()
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		adm.ExecContext(c, "DROP DATABASE IF EXISTS `"+dbName+"`")
	})
	return map[string]string{"DB_DRIVER": "mysql", "DB_URL": dsn}
}

func replaceMySQLDB(dsn, dbName string) string {
	if strings.HasPrefix(dsn, "mysql://") {
		if u, err := neturl.Parse(dsn); err == nil {
			u.Path = "/" + dbName
			return u.String()
		}
	}
	before, query, hasQ := strings.Cut(dsn, "?")
	if i := strings.LastIndexByte(before, '/'); i >= 0 {
		before = before[:i+1] + dbName
	}
	if hasQ {
		return before + "?" + query
	}
	return before
}

// engines runs fn as a subtest on SQLite, PostgreSQL 18 and MySQL 8.4.
func engines(t *testing.T, fn func(t *testing.T, vars map[string]string)) {
	t.Helper()
	for _, eng := range []struct {
		name string
		vars func(t *testing.T) map[string]string
	}{
		{"sqlite", func(t *testing.T) map[string]string { return env(dbFile(t)) }},
		{"postgres", pgEnv},
		{"mysql", mysqlEnv},
	} {
		t.Run(eng.name, func(t *testing.T) {
			t.Helper()
			fn(t, eng.vars(t))
		})
	}
}

// shopAt starts an app over vars with a store of T on the table products, and
// returns the client and the store.
func shopAt[T any](t *testing.T, vars map[string]string) (*warptest.Client, *data.Store[T]) {
	t.Helper()
	var s *data.Store[T]
	c := warptest.New(t, vars, data.Module(), stores{"products", func(db *data.DB) { s = data.NewStore[T](db, "products") }})
	return c, s
}

// withResourceAt starts an app over vars with data and the products resource
// module.
func withResourceAt[T any](t *testing.T, vars map[string]string, opts ...data.ResourceOption) (*warptest.Client, *data.Store[T]) {
	t.Helper()
	var s *data.Store[T]
	c := warptest.New(t, vars, data.Module(), resourceModule[T]{&s, opts})
	return c, s
}
