package main

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// caFile writes srv's certificate where curl reads it (CURL_CA_BUNDLE), so
// the installer can be run against a test server that speaks HTTPS.
func caFile(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ca.pem")
	block := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(path, block, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// The installer, begun on HTTPS, stays on it: a redirect to plain HTTP is
// not followed, for the version, the archive or the checksums. The plain
// server is never asked, and nothing is installed. (That the test server's
// certificate is taken at all is what the next test shows.)
func TestInstallRefusesARedirectFromHTTPSToHTTP(t *testing.T) {
	skipWindows(t)
	for _, c := range []struct {
		name  string
		extra []string
		want  func(base, archive string) string
	}{
		{"the latest version", nil, func(base, _ string) string {
			return "weft install: could not reach " + base + " to find the latest version; check your connection, or set WEFT_VERSION\n"
		}},
		{"a version named", []string{"WEFT_VERSION=0.0.1"}, func(base, archive string) string {
			return "weft install: could not download " + base + "/releases/0.0.1/" + archive + "; check your connection and that release 0.0.1 exists\n"
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, bin := t.TempDir(), t.TempDir()
			archive := releaseTree(t, dir, "0.0.1", false)
			var asked atomic.Int32
			files := http.FileServer(http.Dir(dir))
			plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asked.Add(1)
				files.ServeHTTP(w, r)
			}))
			defer plain.Close()
			secure := httptest.NewTLSServer(redirectTo(plain.URL))
			defer secure.Close()

			code, out, errs := runInstaller(t, secure.URL, bin, append(c.extra, "CURL_CA_BUNDLE="+caFile(t, secure))...)
			if want := c.want(secure.URL, archive); code != 1 || out != "" || errs != want {
				t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, out, errs, want)
			}
			if n := asked.Load(); n != 0 {
				t.Errorf("the plain HTTP server was asked %d times; a redirect off HTTPS is not to be followed", n)
			}
			if _, err := os.Stat(filepath.Join(bin, "weft")); !os.IsNotExist(err) {
				t.Error("a weft was installed")
			}
		})
	}
}

// A redirect that stays on HTTPS is followed, as the site's is to a GitHub
// Release for an older version; and so is one between plain HTTP servers,
// which only a WEFT_BASE someone set to a local mirror begins on.
func TestInstallFollowsARedirectThatKeepsItsScheme(t *testing.T) {
	skipWindows(t)
	for _, c := range []struct {
		name  string
		start func(http.Handler) *httptest.Server
		tls   bool
	}{
		{"HTTPS to HTTPS", httptest.NewTLSServer, true},
		{"a local mirror, HTTP to HTTP", httptest.NewServer, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, bin := t.TempDir(), t.TempDir()
			releaseTree(t, dir, "0.0.1", false)
			mirror := c.start(http.FileServer(http.Dir(dir)))
			defer mirror.Close()
			front := c.start(redirectTo(mirror.URL))
			defer front.Close()
			var extra []string
			if c.tls {
				// httptest's servers share one certificate.
				extra = []string{"CURL_CA_BUNDLE=" + caFile(t, front)}
			}
			code, out, errs := runInstaller(t, front.URL, bin, extra...)
			if code != 0 || !strings.Contains(out, "Installed weft 0.0.1 to "+filepath.Join(bin, "weft")+"\n") {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
			}
		})
	}
}
