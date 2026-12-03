package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// trust has the updater's client take httptest's certificate for the test.
func trust(t *testing.T, srv *httptest.Server) {
	t.Helper()
	prev := httpClient.Transport
	httpClient.Transport = srv.Client().Transport
	t.Cleanup(func() { httpClient.Transport = prev })
}

// redirectTo answers every request with a redirect to the same path at base.
func redirectTo(base string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, base+r.URL.Path, http.StatusFound)
	})
}

// An update that begins on HTTPS stays on it: a redirect to plain HTTP is
// not followed, for the version, the archive or the checksums, since all
// three would then come over a line anyone on the way can write to. The
// plain server is never asked, and the installed weft stays as it was.
func TestUpdateRefusesARedirectFromHTTPSToHTTP(t *testing.T) {
	for _, args := range [][]string{{"update"}, {"update", "--version", "0.0.2"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			target := updateEnv(t, "0.0.1")
			dir := t.TempDir()
			name := releaseTree(t, dir, "0.0.2", false)
			var asked atomic.Int32
			files := http.FileServer(http.Dir(dir))
			plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asked.Add(1)
				files.ServeHTTP(w, r)
			}))
			defer plain.Close()
			secure := httptest.NewTLSServer(redirectTo(plain.URL))
			defer secure.Close()
			trust(t, secure)
			t.Setenv("WEFT_BASE", secure.URL)

			file := "/releases/latest"
			if len(args) > 1 {
				file = "/releases/0.0.2/" + name
			}
			code, out, errs := runCmd(args...)
			want := "weft update: " + secure.URL + file + " redirects to " + plain.URL + file + ", which is not HTTPS, so nothing was downloaded.\n"
			if code != 1 || out != "" || errs != want {
				t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, out, errs, want)
			}
			if n := asked.Load(); n != 0 {
				t.Errorf("the plain HTTP server was asked %d times; a redirect off HTTPS is not to be followed", n)
			}
			if contents(t, target) != oldBinary {
				t.Error("the installed weft changed")
			}
		})
	}
}

// A redirect that stays on HTTPS is followed, as the site's is to a GitHub
// Release for an older version; and one between plain HTTP servers is, as a
// local mirror's, which a person names with WEFT_BASE.
func TestUpdateFollowsARedirectThatKeepsItsScheme(t *testing.T) {
	for _, c := range []struct {
		name  string
		start func(http.Handler) *httptest.Server
	}{
		{"HTTPS to HTTPS", httptest.NewTLSServer},
		{"a local mirror, HTTP to HTTP", httptest.NewServer},
	} {
		t.Run(c.name, func(t *testing.T) {
			target := updateEnv(t, "0.0.1")
			dir := t.TempDir()
			releaseTree(t, dir, "0.0.2", false)
			mirror := c.start(http.FileServer(http.Dir(dir)))
			defer mirror.Close()
			front := c.start(redirectTo(mirror.URL))
			defer front.Close()
			trust(t, front)
			t.Setenv("WEFT_BASE", front.URL)

			code, out, errs := runCmd("update")
			if code != 0 || out != "Updated weft 0.0.1 → 0.0.2.\n" {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
			}
			if !strings.Contains(contents(t, target), "fake weft") {
				t.Error("the new weft was not installed")
			}
		})
	}
}

// lower sets one of the updater's bounds for the test.
func lower(t *testing.T, bound *int64, to int64) {
	t.Helper()
	prev := *bound
	*bound = to
	t.Cleanup(func() { *bound = prev })
}

// Everything an update reads has a bound: the version, the checksums, the
// archive and the weft unpacked from it. Past one, it stops with a sentence
// that names what was too large, and the installed weft stays as it was,
// with nothing left beside it.
func TestUpdateBoundsWhatItReads(t *testing.T) {
	archive := archiveName(runtime.GOOS, runtime.GOARCH)
	tooLargeFor := func(file, size string) func(base string) string {
		return func(base string) string {
			return "weft update: " + base + file + " is larger than " + size + ", which it never is in a release of weft, so nothing was installed; check WEFT_BASE if you set it.\n"
		}
	}
	for _, c := range []struct {
		name  string
		bound *int64
		to    int64
		want  func(base string) string
	}{
		{"the latest version", &maxPointer, 2, tooLargeFor("/releases/latest", "2 bytes")},
		{"the archive", &maxArchive, 16, tooLargeFor("/releases/0.0.2/"+archive, "16 bytes")},
		{"the checksums", &maxSums, 16, tooLargeFor("/releases/0.0.2/SHA256SUMS", "16 bytes")},
		{"the weft inside the archive", &maxBinary, 8, func(string) string {
			return "weft update: could not unpack " + archive + ": the weft inside is larger than 8 bytes.\n"
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			target := updateEnv(t, "0.0.1", "0.0.2")
			lower(t, c.bound, c.to)
			code, out, errs := runCmd("update")
			if want := c.want(os.Getenv("WEFT_BASE")); code != 1 || out != "" || errs != want {
				t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, out, errs, want)
			}
			if contents(t, target) != oldBinary {
				t.Error("the installed weft changed")
			}
			if left, _ := filepath.Glob(filepath.Join(filepath.Dir(target), ".weft*")); len(left) != 0 {
				t.Errorf("temporary files left: %v", left)
			}
		})
	}
}

// A server that says how long its answer is and is past the bound is not
// read at all; one that does not say is read no further than the bound.
func TestFetchStopsAtItsBound(t *testing.T) {
	var sent atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// No Content-Length: chunks until the client goes.
		chunk := []byte(strings.Repeat("x", 1024))
		for i := 0; i < 4096; i++ {
			n, err := w.Write(chunk)
			sent.Add(int64(n))
			if err != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
	}))
	defer srv.Close()
	_, err := fetch(srv.URL+"/endless", 2048)
	if big := (*tooLarge)(nil); err == nil || !asTooLarge(err, &big) || big.limit != 2048 {
		t.Fatalf("fetch of an endless answer = %v, want a tooLarge of 2048", err)
	}
	if n := sent.Load(); n > 1<<20 {
		t.Errorf("the server sent %d bytes before the client stopped reading; the bound is 2048", n)
	}
}

func TestSizeText(t *testing.T) {
	for n, want := range map[int64]string{1: "1 bytes", 1023: "1023 bytes", 1 << 10: "1 KB", 64 << 10: "64 KB", 128 << 20: "128 MB", 256 << 20: "256 MB"} {
		if got := sizeText(n); got != want {
			t.Errorf("sizeText(%d) = %q, want %q", n, got, want)
		}
	}
}

// weft update answers --help as every command does, with its usage on
// standard output and exit 0, and refuses what is not a flag with exit 2.
func TestUpdateHelpAndWrongUsage(t *testing.T) {
	updateEnv(t, "0.0.1", "0.0.1")
	const usage = "usage is weft update [--check] [--version <version>]."
	for _, flag := range []string{"--help", "-h"} {
		if code, out, errs := runCmd("update", flag); code != 0 || out != "Usage is weft update [--check] [--version <version>].\n" || errs != "" {
			t.Errorf("weft update %s: exit %d, stdout %q, stderr %q", flag, code, out, errs)
		}
	}
	if code, out, errs := runCmd("update", "now"); code != 2 || out != "" || errs != "weft update: \"now\" is not a flag; "+usage+"\n" {
		t.Errorf("weft update now: exit %d, stdout %q, stderr %q", code, out, errs)
	}
	if code, out, errs := runCmd("update", "--nope"); code != 2 || out != "" || errs != "weft update: flag provided but not defined: -nope; "+usage+"\n" {
		t.Errorf("weft update --nope: exit %d, stdout %q, stderr %q", code, out, errs)
	}
}
