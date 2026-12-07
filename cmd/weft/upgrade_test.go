package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// app024Modules is app/modules.go as Weft 0.0.24's template wrote it for an
// app named myapp (testdata/app-0.0.24/app/modules.go).
const app024Modules = `// Package app lists the modules of the app.
package app

import (
	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/auth"
	"github.com/flakerimi/weft/warp/data"

	"myapp/app/hello"
)

// Modules is the one list of the app's modules, in the order they start: the
// database first, since the login keeps its users in it. weft scaffold adds
// each resource it makes at the end.
func Modules() []warp.Module {
	return []warp.Module{
		data.Module(),
		auth.Module(),
		hello.Module(),
	}
}
`

// From 0.2.0 the login needs the mail module: weft upgrade lists
// mail.Module() just before auth.Module(), with its import, formatted, and
// leaves the rest of the file as it was; a list that has it, or no auth, is
// left alone; and a file it cannot edit is an error that says the line to add.
func TestAddMailModule(t *testing.T) {
	added := strings.Replace(strings.Replace(app024Modules,
		"\t\"github.com/flakerimi/weft/warp/data\"\n", "\t\"github.com/flakerimi/weft/warp/data\"\n\t\"github.com/flakerimi/weft/warp/mail\"\n", 1),
		"\t\tauth.Module(),\n", "\t\tmail.Module(),\n\t\tauth.Module(),\n", 1)
	for _, c := range []struct {
		name, src, want string
		changed         bool
	}{
		{"0.0.24's list", app024Modules, added, true},
		{"mail listed already", added, added, false},
		{"no auth", strings.Replace(strings.Replace(app024Modules, "\t\"github.com/flakerimi/weft/warp/auth\"\n", "", 1), "\t\tauth.Module(),\n", "", 1), "", false},
		{"one line, auth with options", "package app\n\nimport (\n\t\"github.com/flakerimi/weft/warp\"\n\t\"github.com/flakerimi/weft/warp/auth\"\n\t\"github.com/flakerimi/weft/warp/data\"\n)\n\nfunc Modules() []warp.Module {\n\treturn []warp.Module{data.Module(), auth.Module(auth.Grant(auth.RoleViewer, \"reports:export\"))}\n}\n",
			"package app\n\nimport (\n\t\"github.com/flakerimi/weft/warp\"\n\t\"github.com/flakerimi/weft/warp/auth\"\n\t\"github.com/flakerimi/weft/warp/data\"\n\t\"github.com/flakerimi/weft/warp/mail\"\n)\n\nfunc Modules() []warp.Module {\n\treturn []warp.Module{data.Module(), mail.Module(), auth.Module(auth.Grant(auth.RoleViewer, \"reports:export\"))}\n}\n", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, changed, err := addMailModule([]byte(c.src))
			if err != nil {
				t.Fatal(err)
			}
			want := c.want
			if want == "" {
				want = c.src
			}
			if changed != c.changed || string(got) != want {
				t.Errorf("changed %v, got\n%s\nwant\n%s", changed, got, want)
			}
		})
	}

	const cannot = "app/modules.go lists auth.Module() without mail.Module(), which the login needs from Weft 0.2.0, and weft upgrade could not add it; add the line mail.Module(), before auth.Module() in Modules(), and the import \"github.com/flakerimi/weft/warp/mail\", then run weft upgrade again."
	for _, src := range []string{
		// Built by hand, not as one list.
		"package app\n\nimport (\n\t\"github.com/flakerimi/weft/warp\"\n\t\"github.com/flakerimi/weft/warp/auth\"\n)\n\nfunc Modules() []warp.Module {\n\tvar m []warp.Module\n\tm = append(m, auth.Module())\n\treturn m\n}\n",
		// Another package already named mail.
		"package app\n\nimport (\n\t\"net/mail\"\n\n\t\"github.com/flakerimi/weft/warp\"\n\t\"github.com/flakerimi/weft/warp/auth\"\n)\n\nvar _ = mail.ParseAddress\n\nfunc Modules() []warp.Module {\n\treturn []warp.Module{auth.Module()}\n}\n",
		// Not Go.
		"package app\n\nimport \"github.com/flakerimi/weft/warp/auth\"\n\nfunc Modules() []warp.Module {\n",
	} {
		if _, _, err := addMailModule([]byte(src)); err == nil || err.Error() != cannot {
			t.Errorf("addMailModule(%q) = %v, want %q", src, err, cannot)
		}
	}
}

// accountFiles are what weft upgrade writes into an app with the login that
// lacks them.
var accountFilesWant = []string{
	"web/components/AccountLinks.vue", "web/components/AccountPanel.vue", "web/components/ForgotForm.vue",
	"web/components/PasswordForm.vue", "web/components/RegisterForm.vue", "web/components/UsersPanel.vue",
	"web/pages/account.vue", "web/pages/forgot.vue", "web/pages/password.vue", "web/pages/register.vue", "web/pages/users.vue",
	"web/session-check.ts",
}

// as024 turns the app weft create made in app into one as 0.0.24 made it: its
// files from testdata/app-0.0.24, without the ones 0.2.0 added, recorded at
// 0.0.24. It removes only files of the test's own copy.
func as024(t *testing.T, app string) {
	t.Helper()
	old := filepath.Join(repoCmdWeft, "testdata", "app-0.0.24")
	err := filepath.WalkDir(old, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(old, p)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(app, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range accountFilesWant {
		if err := os.Remove(filepath.Join(app, filepath.FromSlash(f))); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeAppVersion(app, "0.0.24"); err != nil {
		t.Fatal(err)
	}
}

// I1 and I2 of the final review of 0.2.0: an app made by 0.0.24, upgraded,
// builds and works. weft upgrade lists mail.Module() before auth.Module(),
// writes the account pages and forms the app lacks, touching none it has,
// and says what is left to the author: listing middleware.Module() first,
// and the old web/session.ts, which it keeps. Then weft gen and weft build
// pass, the owner signs in, and an invitation's link opens /password.
// installed024 is a copy of the installed app as 0.0.24 made it, the test
// run in it, whose go.mod replaces Warp's module with this repository, as an
// author's own replace, which upgrade keeps, so the app builds against the
// code under test. It returns the app's folder and the repository's.
func installed024(t *testing.T) (string, string) {
	t.Helper()
	inTempDir(t, "work")
	app := copyApp(t, ".")
	t.Chdir(app)
	as024(t, app)
	root, _ := filepath.Abs(filepath.Join(repoCmdWeft, "..", ".."))
	mod := readFile(t, "go.mod")
	mod = mod[:strings.Index(mod, "replace ")] + "replace github.com/flakerimi/weft => " + filepath.ToSlash(root) + "\n"
	if err := os.WriteFile("go.mod", []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	return app, root
}

func TestUpgradeFrom0024(t *testing.T) {
	app, root := installed024(t)
	before := map[string]string{}
	for _, f := range []string{"web/answers.ts", "web/session.ts", "web/components/LoginForm.vue", "web/pages/index.vue", "web/tsconfig.json"} {
		before[f] = readFile(t, f)
	}
	setVersion(t, "0.2.0")
	code, out, errs := runCmd("upgrade", "--no-install")
	if code != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
	}
	var want strings.Builder
	want.WriteString("weft upgrade: listed mail.Module() before auth.Module() in app/modules.go, which the login needs from Weft 0.2.0.\n")
	for _, f := range accountFilesWant {
		want.WriteString("Added " + f + "\n")
	}
	want.WriteString("Moved myapp from Weft 0.0.24 to 0.2.0\n" + agentsKept("0.2.0"))
	want.WriteString("Next: list middleware.Module() in app/modules.go, first, so the lines the other modules log are in its format, with the import \"github.com/flakerimi/weft/warp/middleware\"; it adds security headers, a request log and a rate limit on /api.\n")
	want.WriteString("For files and live data (Weft 0.4.0), list events.Module(), storage.Module() and live.Module() in app/modules.go if you want them; see .weft/AGENTS.md.\n")
	want.WriteString("web/session.ts is kept: pages may now import useSession, requireSession and nextPath from @weft/ui, and once none imports ../session.ts, the file can go.\n")
	// The one line on stderr is about the test's own replace.
	replaced := "weft upgrade: go.mod replaces github.com/flakerimi/weft with " + filepath.ToSlash(root) + ", so the app builds against that, not Weft 0.2.0 from GitHub; remove that replace line from go.mod to build against the release.\n"
	if out != want.String() || errs != replaced {
		t.Errorf("stdout\n%s\nwant\n%s\nstderr %q, want %q", out, want.String(), errs, replaced)
	}
	if got := readFile(t, "app/modules.go"); !strings.Contains(got, "\t\tmail.Module(),\n\t\tauth.Module(),\n") || !strings.Contains(got, "\t\"github.com/flakerimi/weft/warp/mail\"\n") {
		t.Errorf("app/modules.go:\n%s", got)
	}
	for f, b := range before {
		if readFile(t, f) != b {
			t.Errorf("%s was changed; upgrade writes only what an app lacks", f)
		}
	}

	if code, out, errs := runCmd("gen"); code != 0 {
		t.Fatalf("weft gen: exit %d: %s%s", code, out, errs)
	}
	if code, out, errs := build(t); code != 0 {
		t.Fatalf("weft build: exit %d: %s%s", code, out, errs)
	}
	url, token, logs := startApp(t, filepath.Join(app, "myapp"+exeSuffix(runtime.GOOS)), app)
	code, body, cookie := postJSON(t, url+"/api/auth/setup", map[string]string{"token": token, "password": "the owner's password"}, "")
	if code != 201 {
		t.Fatalf("setup = %d %s", code, body)
	}
	if code, body, _ := postJSON(t, url+"/api/auth/login", map[string]string{"email": "owner@example.com", "password": "the owner's password"}, ""); code != 200 {
		t.Fatalf("the owner's login = %d %s", code, body)
	}
	if code, body, _ := postJSON(t, url+"/api/auth/invitations", map[string]string{"email": "new@example.com", "role": "member"}, cookie); code != 201 {
		t.Fatalf("invite = %d %s", code, body)
	}
	link := mailedTo(t, logs, "new@example.com", "You are invited")
	if code, body := get(t, url+"/password"); code != 200 || !strings.Contains(body, `<weft-island data-id="PasswordForm"`) {
		t.Errorf("GET /password, where the invitation's link goes, = %d: %s", code, body)
	}
	code, body, _ = postJSON(t, url+"/api/auth/token", map[string]string{"token": link}, "")
	var info struct{ Purpose, Role string }
	if code != 200 || json.Unmarshal([]byte(body), &info) != nil || info.Purpose != "invite" || info.Role != "member" {
		t.Errorf("the invitation's token = %d %s", code, body)
	}
	for _, path := range []string{"/forgot", "/register", "/account", "/users"} {
		if code, _ := get(t, url+path); code != http.StatusOK {
			t.Errorf("GET %s = %d after the upgrade", path, code)
		}
	}
}

// A modules.go weft upgrade cannot edit stops it before it writes anything
// (final review R2-I1): go.mod, the recorded version and .weft/ are as they
// were, and the sentence says to run weft upgrade again. Run again once the
// line is added by hand, it moves the app and adds the account pages, and
// the app builds.
func TestUpgradeCannotAddMail(t *testing.T) {
	_, root := installed024(t)
	hand := "package app\n\nimport (\n\t\"github.com/flakerimi/weft/warp\"\n\t\"github.com/flakerimi/weft/warp/auth\"\n\t\"github.com/flakerimi/weft/warp/data\"\n\n\t\"myapp/app/hello\"\n)\n\nfunc Modules() []warp.Module {\n\tm := []warp.Module{data.Module(), auth.Module()}\n\treturn append(m, hello.Module())\n}\n"
	if err := os.WriteFile(filepath.Join("app", "modules.go"), []byte(hand), 0o644); err != nil {
		t.Fatal(err)
	}
	before := map[string]string{}
	for _, f := range []string{"go.mod", "go.sum", "package.json", ".weft/VERSION", "app/modules.go"} {
		before[f] = readFile(t, f)
	}
	setVersion(t, "0.2.0")
	code, out, errs := runCmd("upgrade", "--no-install")
	want := "weft upgrade: app/modules.go lists auth.Module() without mail.Module(), which the login needs from Weft 0.2.0, and weft upgrade could not add it; add the line mail.Module(), before auth.Module() in Modules(), and the import \"github.com/flakerimi/weft/warp/mail\", then run weft upgrade again.\n"
	if code != 1 || errs != want || out != "" {
		t.Errorf("exit %d, stdout %q, stderr %q, want exit 1 and %q", code, out, errs, want)
	}
	for f, b := range before {
		if readFile(t, f) != b {
			t.Errorf("%s was changed by the refused upgrade", f)
		}
	}
	if exists(t, "web/pages/password.vue") {
		t.Error("the refused upgrade wrote pages")
	}

	// As the sentence says: the line by hand, then weft upgrade again.
	fixed := strings.Replace(strings.Replace(hand, "\t\"github.com/flakerimi/weft/warp/data\"\n", "\t\"github.com/flakerimi/weft/warp/data\"\n\t\"github.com/flakerimi/weft/warp/mail\"\n", 1), "data.Module(), auth.Module()", "data.Module(), mail.Module(), auth.Module()", 1)
	if err := os.WriteFile(filepath.Join("app", "modules.go"), []byte(fixed), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errs = runCmd("upgrade", "--no-install")
	if code != 0 || !strings.Contains(out, "Added web/pages/password.vue\n") || !strings.Contains(out, "Moved myapp from Weft 0.0.24 to 0.2.0\n") {
		t.Fatalf("again: exit %d, stdout %q, stderr %q", code, out, errs)
	}
	if !strings.HasPrefix(errs, "weft upgrade: go.mod replaces github.com/flakerimi/weft with "+filepath.ToSlash(root)) {
		t.Errorf("again: stderr %q", errs)
	}
	if code, out, errs := runCmd("gen"); code != 0 {
		t.Fatalf("weft gen: exit %d: %s%s", code, out, errs)
	}
	if code, out, errs := build(t); code != 0 {
		t.Fatalf("weft build: exit %d: %s%s", code, out, errs)
	}
}

// An app already on this Weft catches up only when /password, the page every
// mailed link opens, is missing, as after an upgrade made part-way or by an
// older candidate: then the account files it lacks come back, writing over
// nothing. Otherwise a page the author removed on purpose stays removed
// (final review R2-I1 and R3-M1).
func TestUpgradeAlreadyOnAddsMissingPages(t *testing.T) {
	otherVersionApp(t, "0.2.0")
	setVersion(t, "0.2.0")
	register := filepath.Join("web", "pages", "register.vue")
	if err := os.Remove(register); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runCmd("upgrade", "--no-install")
	if code != 0 || out != "myapp is already on Weft 0.2.0\n" || errs != "" || exists(t, register) {
		t.Fatalf("register.vue removed: exit %d, stdout %q, stderr %q; it must stay removed", code, out, errs)
	}

	if err := os.Remove(filepath.Join("web", "pages", "password.vue")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("web", "pages", "users.vue"), []byte("<template><p>mine</p></template>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errs = runCmd("upgrade", "--no-install")
	if code != 0 || out != "myapp is already on Weft 0.2.0\nAdded web/pages/password.vue\nAdded web/pages/register.vue\n" || errs != "" {
		t.Fatalf("password.vue removed: exit %d, stdout %q, stderr %q", code, out, errs)
	}
	want, err := os.ReadFile(filepath.Join(repoCmdWeft, "..", "..", "templates", "app", "web", "pages", "password.vue"))
	if err != nil || readFile(t, filepath.Join("web", "pages", "password.vue")) != string(want) {
		t.Errorf("web/pages/password.vue is not the template's (%v)", err)
	}
	if got := readFile(t, filepath.Join("web", "pages", "users.vue")); got != "<template><p>mine</p></template>\n" {
		t.Errorf("web/pages/users.vue was written over: %q", got)
	}
}

// A 0.0.26 app has middleware, data, mail and auth, and no events, storage or
// live: weft upgrade tells the author to list them if they want files and live
// data, and never edits app/modules.go for them.
func TestUpgradeFrom0026SaysOptionalModules(t *testing.T) {
	otherVersionApp(t, "0.0.26")
	modules026 := `package app

import (
	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/auth"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/mail"
	"github.com/flakerimi/weft/warp/middleware"

	"myapp/app/hello"
)

func Modules() []warp.Module {
	return []warp.Module{
		middleware.Module(),
		data.Module(),
		mail.Module(),
		auth.Module(),
		hello.Module(),
	}
}
`
	if err := os.WriteFile(filepath.Join("app", "modules.go"), []byte(modules026), 0o644); err != nil {
		t.Fatal(err)
	}
	// As an app from before 0.5.0: no lint rules in package.json.
	old := readFile(t, "package.json")
	for _, line := range []string{"    \"lint\": \"eslint web\",\n", "    \"@weft/eslint-plugin\": \"workspace:*\",\n", "    \"eslint\": \"^10.16.0\",\n"} {
		if !strings.Contains(old, line) {
			t.Fatalf("the template's package.json has no line %q", line)
		}
		old = strings.Replace(old, line, "", 1)
	}
	if err := os.WriteFile("package.json", []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	setVersion(t, "0.4.0")
	code, out, errs := runCmd("upgrade", "--no-install")
	if code != 0 || errs != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
	}
	wantNote := "For files and live data (Weft 0.4.0), list events.Module(), storage.Module() and live.Module() in app/modules.go if you want them; see .weft/AGENTS.md.\n"
	if !strings.Contains(out, "Moved myapp from Weft 0.0.26 to 0.4.0\n") || !strings.Contains(out, wantNote) {
		t.Errorf("stdout %q lacks the 0.4.0 note %q", out, wantNote)
	}
	if got := readFile(t, filepath.Join("app", "modules.go")); got != modules026 {
		t.Errorf("app/modules.go was edited by upgrade:\n%s", got)
	}
	// The same for the lint rules of 0.5.0: an app from before has no line
	// for them in package.json, which upgrade says and does not write.
	lintNote := `This app has no @weft/eslint-plugin, which weft check uses; add "@weft/eslint-plugin": "workspace:*" to devDependencies in package.json and run pnpm install.` + "\n"
	if !strings.Contains(out, lintNote) {
		t.Errorf("stdout %q lacks the note on the lint rules %q", out, lintNote)
	}
	if pkg := readFile(t, "package.json"); strings.Contains(pkg, "eslint") {
		t.Errorf("package.json was given the lint rules by upgrade:\n%s", pkg)
	}
}

// An app made from a template is moved as that template's app: weft upgrade
// brings back no file the template left out (the dashboard's and the SaaS's
// front pages have no AccountLinks, and their /password is there), writes the
// template's own AGENTS.md into .weft to compare with, and does not tell an
// app with no database to list the modules that need one. The template's
// name is kept in package.json; an app 1.1.0 made, which kept none, is known
// by the sentence its AGENTS.md has.
func TestUpgradeKeepsATemplatesShape(t *testing.T) {
	for _, c := range []struct {
		template string
		agents   []string
		not      []string
	}{
		{"dashboard", []string{"weft create --dashboard`", "`orders`"}, []string{"`hello`"}},
		{"saas", []string{"weft create --saas`", "`hello`"}, nil},
		{"blank", []string{"weft create --blank`", "with no database and no login"}, []string{"`login.vue` signs in", "`data/` | The SQLite database"}},
		{"docs", []string{"weft create --docs`", "web/content/docs/"}, []string{"`login.vue` signs in"}},
	} {
		for _, recorded := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s recorded %v", c.template, recorded), func(t *testing.T) {
				inTempDir(t, "work")
				if code, _, errs := create(t, "myapp", "--no-install", "--"+c.template, "--owner", "link"); code != 0 {
					t.Fatalf("exit %d: %s", code, errs)
				}
				pkg := readFile(t, "myapp/package.json")
				if !strings.Contains(pkg, `"template":"`+c.template+`"`) {
					t.Fatalf("package.json does not keep the template's name:\n%s", pkg)
				}
				if !recorded {
					// As 1.1.0 made it: the name only in AGENTS.md's sentence.
					if err := os.WriteFile("myapp/package.json", []byte(strings.Replace(pkg, `,"template":"`+c.template+`"`, "", 1)), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				if err := writeAppVersion("myapp", "1.1.0"); err != nil {
					t.Fatal(err)
				}
				t.Chdir("myapp")
				setVersion(t, "1.1.1")
				code, out, errs := runCmd("upgrade", "--no-install")
				if code != 0 || errs != "" {
					t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
				}
				if want := "Moved myapp from Weft 1.1.0 to 1.1.1\n" + agentsKept("1.1.1"); out != want {
					t.Errorf("stdout %q, want %q: nothing is added, and nothing more is said", out, want)
				}
				if exists(t, filepath.Join("web", "components", "AccountLinks.vue")) {
					t.Error("AccountLinks.vue, which the template leaves out, was written")
				}
				theirs := readFile(t, filepath.Join(".weft", "AGENTS.md"))
				for _, want := range c.agents {
					if !strings.Contains(theirs, want) {
						t.Errorf(".weft/AGENTS.md has no %q:\n%.600s", want, theirs)
					}
				}
				for _, not := range c.not {
					if strings.Contains(theirs, not) {
						t.Errorf(".weft/AGENTS.md has %q, which is another template's", not)
					}
				}
				if strings.Contains(theirs, "[[") || !strings.Contains(theirs, "Weft 1.1.1 is unpacked") {
					t.Errorf(".weft/AGENTS.md is not rendered for 1.1.1:\n%.300s", theirs)
				}
			})
		}
	}
}

// An app pins Vue exactly in its own package.json, which upgrade does not
// write: when the bundle's template pins another Vue (1.1.4 moved from
// 3.6.0-rc.17 to rc.18), the packages upgrade unpacks are built on the
// template's, so upgrade says the line to set and leaves the file as it was.
// An app already on the template's Vue is told nothing, and an app on the
// release already is told again, until it sets the pin.
func TestUpgradeSaysTheVuePin(t *testing.T) {
	otherVersionApp(t, "1.1.3")
	pkg := readFile(t, "package.json")
	want := regexp.MustCompile(`"vue": "([^"]+)"`).FindStringSubmatch(pkg)
	if want == nil {
		t.Fatalf("the template's package.json pins no vue:\n%s", pkg)
	}
	old := strings.Replace(pkg, want[0], `"vue": "3.6.0-rc.1"`, 1)
	if err := os.WriteFile("package.json", []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	setVersion(t, "1.1.4")
	code, out, errs := runCmd("upgrade", "--no-install")
	if code != 0 || errs != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
	}
	note := `This app pins Vue 3.6.0-rc.1 and Weft 1.1.4 is built on ` + want[1] + `; set "vue": "` + want[1] + `" in package.json and run pnpm install.` + "\n"
	if !strings.Contains(out, note) {
		t.Errorf("stdout %q lacks the note on Vue %q", out, note)
	}
	if got := readFile(t, "package.json"); !strings.Contains(got, `"vue": "3.6.0-rc.1"`) {
		t.Errorf("package.json was given another vue by upgrade:\n%s", got)
	}
	// Run again, the app already on 1.1.4 and its pin not yet set: the line
	// is said again, after the one that says it is already there.
	code, out, errs = runCmd("upgrade", "--no-install")
	if code != 0 || errs != "" || out != "myapp is already on Weft 1.1.4\n"+note {
		t.Errorf("upgrade again: exit %d, stdout %q, stderr %q; want the line on Vue again", code, out, errs)
	}

	otherVersionApp(t, "1.1.3")
	setVersion(t, "1.1.4")
	code, out, errs = runCmd("upgrade", "--no-install")
	if code != 0 || errs != "" || strings.Contains(out, "Vue") {
		t.Fatalf("an app on the template's Vue: exit %d, stdout %q, stderr %q; it is told nothing of Vue", code, out, errs)
	}
}
