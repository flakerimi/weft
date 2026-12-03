package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/flakerimi/weft"
)

const defaultBase = "https://weft.base.al"

// executablePath finds the binary to replace; tests point it elsewhere.
var executablePath = os.Executable

var httpClient = &http.Client{Timeout: 2 * time.Minute, CheckRedirect: staysOnHTTPS}

// What an update reads is bounded, each by itself, so a server that answers
// without end, or an archive that unpacks to far more than it is, stops the
// update and fills neither memory nor disk. A release's archive is about
// 5 MB and the weft inside about 13 MB; tests lower the bounds.
var (
	maxPointer int64 = 1 << 10   // releases/latest: one version
	maxSums    int64 = 64 << 10  // SHA256SUMS: a line for each archive
	maxArchive int64 = 128 << 20 // the archive, as downloaded
	maxBinary  int64 = 256 << 20 // the weft unpacked from it
)

// insecureRedirect is a redirect from HTTPS to anything else. It is not
// followed: the version, the archive and its checksums would all come over a
// line that anyone on the way can write to.
type insecureRedirect struct{ from, to string }

func (e *insecureRedirect) Error() string {
	return fmt.Sprintf("%s redirects to %s, which is not HTTPS, so nothing was downloaded.", e.from, e.to)
}

// staysOnHTTPS is the client's redirect policy: at most ten, as net/http's
// own, and none from HTTPS to another scheme. A redirect that stays on HTTPS
// is followed (the site sends an older version's files to its GitHub
// Release), and so is one from plain HTTP, which only a WEFT_BASE someone set
// to a local mirror begins on.
func staysOnHTTPS(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return &insecureRedirect{from: via[0].URL.String(), to: req.URL.Scheme + "://" + req.URL.Host + req.URL.Path}
	}
	return nil
}

// tooLarge is an answer longer than its bound.
type tooLarge struct {
	url   string
	limit int64
}

func (e *tooLarge) Error() string {
	return fmt.Sprintf("%s is larger than %s, which it never is in a release of weft, so nothing was installed; check WEFT_BASE if you set it.", e.url, sizeText(e.limit))
}

// asTooLarge is errors.As for a tooLarge.
func asTooLarge(err error, target **tooLarge) bool { return errors.As(err, target) }

// sizeText is n bytes as a bound is said: in MB or KB when it is that much.
func sizeText(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%d MB", n>>20)
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

// refused is the sentence of a download that was stopped for what it is, a
// redirect off HTTPS or an answer past its bound, which says more than that
// the file could not be had.
func refused(err error) (updateError, bool) {
	var off *insecureRedirect
	var big *tooLarge
	switch {
	case errors.As(err, &off):
		return updateError(off.Error()), true
	case errors.As(err, &big):
		return updateError(big.Error()), true
	}
	return "", false
}

type updateError string

func (e updateError) Error() string { return string(e) }

func updateCmd(args []string, stdout, stderr io.Writer) int {
	const usage = "usage is weft update [--check] [--version <version>]."
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	check := fs.Bool("check", false, "only report whether a newer version exists")
	pinned := fs.String("version", "", "install this version instead of the latest")
	if code, done := flagsFailed(fs.Parse(args), "update", usage, stdout, stderr); done {
		return code
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "weft update: %q is not a flag; %s\n", fs.Arg(0), usage)
		return 2
	}
	if err := update(stdout, *check, *pinned); err != nil {
		fmt.Fprintf(stderr, "weft update: %s\n", err)
		return 1
	}
	return 0
}

// installCommand returns the one-line command that installs weft on goos from base.
func installCommand(base, goos string) string {
	if goos == "windows" {
		return "irm " + base + "/install.ps1 | iex"
	}
	return "curl -fsSL " + base + "/install | sh"
}

func update(stdout io.Writer, check bool, pinned string) error {
	current := weft.Version
	if strings.HasSuffix(current, "-dev") {
		return updateError("this is a development build; install a release with: " + installCommand(defaultBase, runtime.GOOS))
	}
	base := strings.TrimRight(os.Getenv("WEFT_BASE"), "/")
	if base == "" {
		base = defaultBase
	}

	target := pinned
	if target == "" {
		latest, err := fetch(base+"/releases/latest", maxPointer)
		if err != nil {
			if said, ok := refused(err); ok {
				return said
			}
			return updateError(fmt.Sprintf("could not reach %s to find the latest version.", base))
		}
		target = strings.TrimSpace(string(latest))
		if target == "" {
			return updateError(fmt.Sprintf("could not reach %s to find the latest version.", base))
		}
	}

	if target == current {
		fmt.Fprintf(stdout, "weft %s is up to date.\n", current)
		return nil
	}
	if check {
		fmt.Fprintf(stdout, "weft %s is available (you have %s). Run \"weft update\" to install it.\n", target, current)
		return nil
	}

	platform := runtime.GOOS + "/" + runtime.GOARCH
	name := archiveName(runtime.GOOS, runtime.GOARCH)
	url := fmt.Sprintf("%s/releases/%s", base, target)
	archive, err := fetch(url+"/"+name, maxArchive)
	if err != nil {
		if said, ok := refused(err); ok {
			return said
		}
		return updateError(fmt.Sprintf("there is no weft %s for %s at %s.", target, platform, base))
	}
	sums, err := fetch(url+"/SHA256SUMS", maxSums)
	if err != nil {
		if said, ok := refused(err); ok {
			return said
		}
		return updateError(fmt.Sprintf("could not download %s/SHA256SUMS.", url))
	}
	if !checksumMatches(sums, name, archive) {
		return updateError(fmt.Sprintf("checksum mismatch for %s.", name))
	}
	binary, err := extract(name, archive)
	if err != nil {
		return updateError(fmt.Sprintf("could not unpack %s: %v.", name, err))
	}
	if err := replaceExecutable(binary); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Updated weft %s → %s.\n", current, target)
	return nil
}

// fetch reads what url answers, up to limit bytes: an answer that says it is
// longer is not read, and one that turns out longer is read no further.
func fetch(url string, limit int64) ([]byte, error) {
	res, err := httpClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, res.Status)
	}
	if res.ContentLength > limit {
		return nil, &tooLarge{url, limit}
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, &tooLarge{url, limit}
	}
	return body, nil
}

// readBinary reads the weft an archive holds, up to maxBinary.
func readBinary(r io.Reader) ([]byte, error) {
	binary, err := io.ReadAll(io.LimitReader(r, maxBinary+1))
	if err != nil {
		return nil, err
	}
	if int64(len(binary)) > maxBinary {
		return nil, errBinaryTooLarge()
	}
	return binary, nil
}

func errBinaryTooLarge() error {
	return fmt.Errorf("the weft inside is larger than %s", sizeText(maxBinary))
}

func checksumMatches(sums []byte, name string, data []byte) bool {
	got := sha256.Sum256(data)
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			return strings.EqualFold(fields[0], hex.EncodeToString(got[:]))
		}
	}
	return false
}

// archiveName is the name of the release archive for goos and goarch, as
// scripts/release.sh writes it: weft_<os>_<arch>.tar.gz, or .zip for Windows.
func archiveName(goos, goarch string) string {
	if goos == "windows" {
		return fmt.Sprintf("weft_%s_%s.zip", goos, goarch)
	}
	return fmt.Sprintf("weft_%s_%s.tar.gz", goos, goarch)
}

// extract returns the binary in the archive called name: weft.exe from a
// .zip, weft from a .tar.gz.
func extract(name string, archive []byte) ([]byte, error) {
	if !strings.HasSuffix(name, ".zip") {
		return extractBinary(archive)
	}
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if path.Base(f.Name) == "weft.exe" && f.Mode().IsRegular() {
			if f.UncompressedSize64 > uint64(maxBinary) {
				return nil, errBinaryTooLarge()
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return readBinary(rc)
		}
	}
	return nil, errors.New("no weft.exe inside")
}

// tarSlack is what a tar holding one weft has besides it: headers and padding.
const tarSlack = 1 << 20

func extractBinary(archive []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	// What is unpacked on the way to the weft counts too: an entry before it
	// that unpacks without end is read no further than the bound.
	tr := tar.NewReader(io.LimitReader(gz, maxBinary+tarSlack))
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, errors.New("no weft binary inside")
		}
		if err != nil {
			return nil, err
		}
		if filepath.Base(h.Name) == "weft" && h.Typeflag == tar.TypeReg {
			if h.Size > maxBinary {
				return nil, errBinaryTooLarge()
			}
			return readBinary(tr)
		}
	}
}

// replaceExecutable writes the new binary beside the running one and renames it
// into place, so the old binary stays whole until the new one is complete.
func replaceExecutable(binary []byte) error {
	exe, err := executablePath()
	if err != nil {
		return updateError(fmt.Sprintf("could not find the running weft: %v.", err))
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	dir := filepath.Dir(exe)
	tmp, err := os.CreateTemp(dir, ".weft.new-")
	if err != nil {
		return updateError(fmt.Sprintf("could not write to %s; run the installer instead: %s", dir, installCommand(defaultBase, runtime.GOOS)))
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			os.Remove(tmpName) // our own unfinished temp file
		}
	}()
	if _, err := tmp.Write(binary); err != nil {
		tmp.Close()
		return updateError(fmt.Sprintf("could not write to %s: %v.", dir, err))
	}
	if err := tmp.Close(); err != nil {
		return updateError(fmt.Sprintf("could not write to %s: %v.", dir, err))
	}
	if err := os.Chmod(tmpName, 0o755); err != nil {
		return updateError(fmt.Sprintf("could not make the new weft executable: %v.", err))
	}
	if err := swapIn(tmpName, exe, runtime.GOOS == "windows"); err != nil {
		if errors.As(err, new(updateError)) {
			return err
		}
		return updateError(fmt.Sprintf("could not replace %s: %v.", exe, err))
	}
	ok = true
	return nil
}

// rename is os.Rename; a test puts another in its place.
var rename = os.Rename

// swapIn renames tmp to exe. With aside, as on Windows, where a running
// binary may be renamed but not written over, exe is first renamed to
// exe.old, replacing the one an earlier update left, and is put back if tmp
// cannot take its place; if it cannot be put back either, the error says
// where it is. The next run removes exe.old (removeSetAside).
func swapIn(tmp, exe string, aside bool) error {
	if !aside {
		return rename(tmp, exe)
	}
	old := exe + ".old"
	if err := rename(exe, old); err != nil {
		return err
	}
	if err := rename(tmp, exe); err != nil {
		if rename(old, exe) != nil {
			cause := err
			if le := (*os.LinkError)(nil); errors.As(err, &le) {
				cause = le.Err
			}
			return updateError(fmt.Sprintf("could not replace %s (%v), nor put it back, so your weft is now %s; rename it to %s and run weft update again.", exe, cause, old, filepath.Base(exe)))
		}
		return err
	}
	return nil
}

// removeSetAside removes exe.old, the binary an update on Windows set aside
// while it ran, and nothing else; it is no longer running once exe runs.
func removeSetAside(exe string) {
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	os.Remove(exe + ".old")
}
