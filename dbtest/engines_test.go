package dbtest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net"
	neturl "net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var (
	pgMu        sync.Mutex
	pgBaseURL   string
	pgContainer string
	pgStartErr  error

	mysqlMu        sync.Mutex
	mysqlBaseURL   string
	mysqlContainer string
	mysqlStartErr  error

	dbSeq atomic.Uint64
)

func TestMain(m *testing.M) {
	code := m.Run()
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

func stopContainers() error {
	var errs []string
	pgMu.Lock()
	pgName := pgContainer
	pgContainer = ""
	pgMu.Unlock()
	if pgName != "" {
		exec.Command("podman", "rm", "-f", "-v", pgName).Run()
	}
	mysqlMu.Lock()
	myName := mysqlContainer
	mysqlContainer = ""
	mysqlMu.Unlock()
	if myName != "" {
		exec.Command("podman", "rm", "-f", "-v", myName).Run()
	}
	if _, err := exec.LookPath("podman"); err == nil && (pgName != "" || myName != "") {
		out, err := exec.Command("podman", "ps", "-a", "--filter", "name=^weft-test-", "--format", "{{.Names}}").Output()
		if err == nil {
			var left []string
			for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
				if line = strings.TrimSpace(line); strings.HasPrefix(line, "weft-test-") {
					left = append(left, line)
				}
			}
			if len(left) > 0 {
				errs = append(errs, fmt.Sprintf("dbtest: weft-test-* containers still listed after TestMain: %s", strings.Join(left, ", ")))
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return nil
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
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
		t.Skip(pgStartErr.Error())
	}
	if _, err := exec.LookPath("podman"); err != nil {
		pgStartErr = fmt.Errorf("PostgreSQL tests skipped: neither WEFT_TEST_PG_DSN nor podman is available.")
		t.Skip(pgStartErr.Error())
	}
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	name := "weft-test-pg-" + randomHex()
	cmd := exec.Command("podman", "run", "-d", "--rm",
		"--name", name,
		"--tmpfs", "/var/lib/postgresql",
		"-p", fmt.Sprintf("127.0.0.1:%d:5432", port),
		"-e", "POSTGRES_PASSWORD=weft",
		"-e", "POSTGRES_USER=weft",
		"-e", "POSTGRES_DB=weft",
		"docker.io/library/postgres:18-alpine",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		pgStartErr = fmt.Errorf("PostgreSQL tests skipped: podman could not start postgres:18-alpine (%v: %s).", err, strings.TrimSpace(string(out)))
		t.Skip(pgStartErr.Error())
	}
	pgContainer = name
	deadline := time.Now().Add(30 * time.Second)
	for {
		if err := exec.Command("podman", "exec", name, "pg_isready", "-U", "weft", "-d", "weft", "-h", "127.0.0.1").Run(); err == nil {
			break
		}
		if time.Now().After(deadline) {
			exec.Command("podman", "rm", "-f", "-v", name).Run()
			pgContainer = ""
			t.Fatal("dbtest: postgres container did not become ready within 30 s")
		}
		time.Sleep(150 * time.Millisecond)
	}
	pgBaseURL = fmt.Sprintf("postgres://weft:weft@127.0.0.1:%d/weft?sslmode=disable", port)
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
		t.Skip(mysqlStartErr.Error())
	}
	if _, err := exec.LookPath("podman"); err != nil {
		mysqlStartErr = fmt.Errorf("MySQL tests skipped: neither WEFT_TEST_MYSQL_DSN nor podman is available.")
		t.Skip(mysqlStartErr.Error())
	}
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	name := "weft-test-mysql-" + randomHex()
	cmd := exec.Command("podman", "run", "-d", "--rm",
		"--name", name,
		"--tmpfs", "/var/lib/mysql",
		"-p", fmt.Sprintf("127.0.0.1:%d:3306", port),
		"-e", "MYSQL_ROOT_PASSWORD=weft",
		"-e", "MYSQL_DATABASE=weft",
		"docker.io/library/mysql:8.4",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		mysqlStartErr = fmt.Errorf("MySQL tests skipped: podman could not start mysql:8.4 (%v: %s).", err, strings.TrimSpace(string(out)))
		t.Skip(mysqlStartErr.Error())
	}
	mysqlContainer = name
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
			exec.Command("podman", "rm", "-f", "-v", name).Run()
			mysqlContainer = ""
			t.Fatal("dbtest: mysql container did not become ready within 60 s")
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
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE `"+dbName+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_bin"); err != nil {
		t.Fatalf("CREATE DATABASE %s: %v", dbName, err)
	}
	// Replace database name in DSN.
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
