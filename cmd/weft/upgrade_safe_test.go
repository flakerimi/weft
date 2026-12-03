package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// outsideFolder is a folder beside the test's app with one file of someone
// else's in it, and what reads it back: its names, and that file's bytes.
func outsideFolder(t *testing.T) (dir string, state func() string) {
	t.Helper()
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("someone else's\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, func() string {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return strings.Join(names, ",") + ": " + readFile(t, filepath.Join(dir, "keep.txt"))
	}
}

func skipWithoutLinks(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("making a link takes a privilege on Windows")
	}
}

// weft upgrade writes inside the app it was run in, and nowhere else. A
// folder of the app that is a link to somewhere outside it is not followed:
// the account files an older app lacks are not written there, the upgrade
// stops with a sentence that names the file and the way out, and what is
// outside stays byte for byte as it was.
func TestUpgradeWritesNoAccountFileThroughALink(t *testing.T) {
	skipWithoutLinks(t)
	otherVersionApp(t, "0.2.0")
	setVersion(t, "0.2.0")
	outside, state := outsideFolder(t)
	before := state()
	// The app's own components folder goes, and a link out takes its place:
	// every account form is now missing, and would be written through it.
	components := filepath.Join("web", "components")
	if err := os.RemoveAll(components); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, components); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join("web", "pages", "password.vue")); err != nil {
		t.Fatal(err)
	}

	code, out, errs := runCmd("upgrade", "--no-install")
	want := "weft upgrade: web/components/AccountLinks.vue is not inside the app: a folder on the way to it, or the file itself, is a link that leaves the app's folder, and weft upgrade writes nothing outside it; make it a folder of the app and run weft upgrade again.\n"
	if code != 1 || errs != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want exit 1 and %q", code, out, errs, want)
	}
	if strings.Contains(out, "Added ") {
		t.Errorf("it says it added files: %q", out)
	}
	if after := state(); after != before {
		t.Errorf("the folder outside the app was %q and is now %q", before, after)
	}
}

// The module list is read and written inside the app too: an app/modules.go
// that is a link to a file elsewhere is neither read as the app's nor
// written over, when an app from before 0.2.0 needs mail.Module() listed.
func TestUpgradeRewritesNoModuleListThroughALink(t *testing.T) {
	skipWithoutLinks(t)
	for _, linked := range []string{"the file", "its folder"} {
		t.Run(linked, func(t *testing.T) {
			otherVersionApp(t, "0.1.0")
			setVersion(t, "0.2.0")
			outside := t.TempDir()
			// The list as an app made before 0.2.0 has it: the login, and no mail.
			list := readFile(t, filepath.Join("app", "modules.go"))
			list = strings.Replace(strings.Replace(list, "\t\"github.com/flakerimi/weft/warp/mail\"\n", "", 1), "\t\tmail.Module(),\n", "", 1)
			if strings.Contains(list, "mail.Module()") || strings.Contains(list, "warp/mail") || !strings.Contains(list, "auth.Module()") {
				t.Fatalf("the test's module list is not one with the login and no mail:\n%s", list)
			}
			elsewhere := filepath.Join(outside, "modules.go")
			if err := os.WriteFile(elsewhere, []byte(list), 0o644); err != nil {
				t.Fatal(err)
			}
			if linked == "the file" {
				if err := os.Remove(filepath.Join("app", "modules.go")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(elsewhere, filepath.Join("app", "modules.go")); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.RemoveAll("app"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, "app"); err != nil {
					t.Fatal(err)
				}
			}
			before := map[string]string{}
			for _, f := range []string{"go.mod", "package.json"} {
				before[f] = readFile(t, f)
			}

			code, out, errs := runCmd("upgrade", "--no-install")
			want := "weft upgrade: app/modules.go is not inside the app: a folder on the way to it, or the file itself, is a link that leaves the app's folder, and weft upgrade writes nothing outside it; make it a folder of the app and run weft upgrade again.\n"
			if code != 1 || out != "" || errs != want {
				t.Errorf("exit %d, stdout %q, stderr %q, want exit 1 and %q", code, out, errs, want)
			}
			if got := readFile(t, elsewhere); got != list {
				t.Errorf("the file outside the app was written over:\n%s", got)
			}
			// Refused before anything is written, as every refusal of upgrade is.
			for f, b := range before {
				if readFile(t, f) != b {
					t.Errorf("%s was changed by the refused upgrade", f)
				}
			}
		})
	}
}

// What os.Root says of a path a link takes outside it is what leavesApp
// knows it by; a Go that words it otherwise fails here, not in an app.
func TestLeavesApp(t *testing.T) {
	skipWithoutLinks(t)
	app, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(app, "out")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(app)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := root.Lstat(filepath.Join("out", "file")); !leavesApp(err) {
		t.Errorf("leavesApp(%v) = false for a path through a link that leaves the root", err)
	}
	if _, err := root.Lstat("nothing"); leavesApp(err) || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("leavesApp(%v) = true for a file that is only missing", err)
	}
	if leavesApp(nil) {
		t.Error("leavesApp(nil) = true")
	}
}

// The other two places an upgrade writes are inside the app too: .weft,
// where the packages and the new template's AGENTS.md go, and web/dist, for
// its marker. With either a link out of the app, the upgrade is refused
// before anything is written, and what is outside stays as it was.
func TestUpgradeWritesNothingIntoALinkedFolder(t *testing.T) {
	skipWithoutLinks(t)
	for _, c := range []struct{ name, link string }{
		{".weft", ".weft"},
		{"web/dist", filepath.Join("web", "dist")},
	} {
		t.Run(c.name, func(t *testing.T) {
			otherVersionApp(t, "0.1.0")
			setVersion(t, "0.2.0")
			outside, state := outsideFolder(t)
			was := state()
			if err := os.RemoveAll(c.link); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, c.link); err != nil {
				t.Fatal(err)
			}
			before := map[string]string{}
			for _, f := range []string{"go.mod", "package.json", filepath.Join("app", "modules.go")} {
				before[f] = readFile(t, f)
			}

			code, out, errs := runCmd("upgrade", "--no-install")
			want := "weft upgrade: " + c.name + " is not inside the app: a folder on the way to it, or the file itself, is a link that leaves the app's folder, and weft upgrade writes nothing outside it; make it a folder of the app and run weft upgrade again.\n"
			if code != 1 || out != "" || errs != want {
				t.Errorf("exit %d, stdout %q, stderr %q, want exit 1 and %q", code, out, errs, want)
			}
			if now := state(); now != was {
				t.Errorf("the folder outside the app was %q and is now %q", was, now)
			}
			for f, b := range before {
				if readFile(t, f) != b {
					t.Errorf("%s was changed by the refused upgrade", f)
				}
			}
		})
	}
}
