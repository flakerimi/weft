package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"text/template"

	"github.com/flakerimi/weft"
)

func upgradeCmd(args []string, stdout, stderr io.Writer) int {
	const usage = "usage is weft upgrade [--no-install]."
	fl := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	noInstall := fl.Bool("no-install", false, "do not run pnpm install or go mod download")
	if code, done := flagsFailed(fl.Parse(args), "upgrade", usage, stdout, stderr); done {
		return code
	}
	if fl.NArg() > 0 {
		fmt.Fprintf(stderr, "weft upgrade: %q is not a flag; %s\n", fl.Arg(0), usage)
		return 2
	}
	appDir, err := findApp(".")
	if err != nil {
		fmt.Fprintln(stderr, "weft upgrade: "+errNoApp)
		return 1
	}
	cfg, err := readApp(appDir)
	if err != nil {
		return fail(stderr, "upgrade", err)
	}
	name := cfg.Name
	if name == "" {
		name = filepath.Base(appDir)
	}
	// The module list and the account files are read and written through the
	// app's folder, opened as a root: a path that a link takes outside it is
	// refused by the system, whatever the link was when it was looked at.
	root, err := os.OpenRoot(appDir)
	if err != nil {
		return fail(stderr, "upgrade", err)
	}
	defer root.Close()
	if cfg.Version == weft.Version {
		fmt.Fprintf(stdout, "%s is already on Weft %s\n", name, weft.Version)
		// An app moved part-way, or by an older weft, has no /password, the
		// page every mailed link opens: it catches up on the account files,
		// written over nothing. With /password there, a page the author
		// removed stays removed.
		_, noPassword := root.Stat(passwordPage)
		if src, err := root.ReadFile(modulesFile); err == nil && errors.Is(noPassword, fs.ErrNotExist) && listsModule(src, authPackage) {
			bundle, err := openBundle()
			if err != nil {
				return fail(stderr, "upgrade", err)
			}
			added, err := addAccountFiles(bundle, root)
			for _, f := range added {
				fmt.Fprintln(stdout, "Added "+f)
			}
			if err != nil {
				return fail(stderr, "upgrade", err)
			}
		}
		// An app moved before it set the Vue line hears it again: the
		// packages in .weft are this release's, whatever the app pins.
		if bundle, err := openBundle(); err == nil {
			sayVuePin(stdout, appDir, bundle)
		}
		sayWeftServe(appDir, stderr)
		return 0
	}
	if newerVersion(cfg.Version, weft.Version) {
		fmt.Fprintf(stderr, "weft upgrade: this app is on Weft %s, newer than this weft %s; run weft update to get %s or later.\n", cfg.Version, weft.Version, cfg.Version)
		return 1
	}
	if err := prerequisites(); err != nil {
		return fail(stderr, "upgrade", err)
	}
	bundle, err := openBundle()
	if err != nil {
		return fail(stderr, "upgrade", err)
	}
	// An app made before 0.2.0 lists the login without mail. What refuses
	// does so here, before anything is written, so a refused upgrade leaves
	// the app as it was.
	modules, err := root.ReadFile(modulesFile)
	if leavesApp(err) {
		return fail(stderr, "upgrade", notInApp("app/modules.go", err))
	}
	// So are the two folders an upgrade writes into: .weft, for the packages
	// and the new template's AGENTS.md, and web/dist, for its marker. One
	// that is a link out of the app stops the upgrade here, before it has
	// written anything.
	for _, dir := range []string{".weft", "web/dist"} {
		if _, err := root.Stat(filepath.FromSlash(dir)); leavesApp(err) {
			return fail(stderr, "upgrade", notInApp(dir, err))
		}
	}
	moduleList, addedMail := modules, false
	if err == nil {
		if moduleList, addedMail, err = addMailModule(modules); err != nil {
			fmt.Fprintln(stderr, "weft upgrade: "+err.Error())
			return 1
		}
	}
	// go.mod first: it is the author's file, the likeliest to be refused.
	if !localModule(weft.Version) {
		if err := moveGoMod(appDir, weft.Version, stderr); err != nil {
			return fail(stderr, "upgrade", err)
		}
	}
	if err := writeAppVersion(appDir, weft.Version); err != nil {
		return fail(stderr, "upgrade", err)
	}
	if err := unpack(bundle, appDir, weft.Version); err != nil {
		return fail(stderr, "upgrade", err)
	}
	// An app made by 0.0.17 or before has no web/dist marker.
	if err := keepDistIn(root); err != nil {
		return fail(stderr, "upgrade", err)
	}
	// AGENTS.md is the app's own, written over by nothing: the new
	// template's goes into .weft, for the author to compare.
	ownAgents, err := writeTemplateAgents(bundle, root, name, templateOf(appDir, cfg))
	if err != nil {
		return fail(stderr, "upgrade", err)
	}
	// mail.Module(), checked above, and the pages for the links it mails.
	if addedMail {
		if err := root.WriteFile(modulesFile, moduleList, 0o644); err != nil {
			return fail(stderr, "upgrade", notInApp("app/modules.go", err))
		}
		fmt.Fprintln(stdout, "weft upgrade: listed mail.Module() before auth.Module() in app/modules.go, which the login needs from Weft 0.2.0.")
	}
	login, middleware := listsModule(moduleList, authPackage), listsModule(moduleList, middlewarePackage)
	// The account pages came with 0.2.0: an app from before has no /password,
	// and gets them all. With /password there, a file the author removed, or
	// the app's template left out, stays out.
	if _, noPassword := root.Stat(passwordPage); login && errors.Is(noPassword, fs.ErrNotExist) {
		added, err := addAccountFiles(bundle, root)
		for _, f := range added {
			fmt.Fprintln(stdout, "Added "+f)
		}
		if err != nil {
			return fail(stderr, "upgrade", err)
		}
	}
	if !*noInstall {
		if err := pnpmInstall(appDir, stdout, stderr); err != nil {
			return fail(stderr, "upgrade", err)
		}
		if err := fetchModule(appDir, stdout, stderr); err != nil {
			return fail(stderr, "upgrade", err)
		}
		if err := writeTypes(appDir, stdout, stderr); err != nil {
			return fail(stderr, "upgrade", err)
		}
	}
	fmt.Fprintf(stdout, "Moved %s from Weft %s to %s\n", name, cfg.Version, weft.Version)
	if ownAgents {
		fmt.Fprintf(stdout, "AGENTS.md is the app's own, so it was kept; compare it with Weft %s's, in .weft/AGENTS.md.\n", weft.Version)
	}
	if login && !middleware {
		fmt.Fprintln(stdout, `Next: list middleware.Module() in app/modules.go, first, so the lines the other modules log are in its format, with the import "github.com/flakerimi/weft/warp/middleware"; it adds security headers, a request log and a rate limit on /api.`)
	}
	// Said to an app that keeps records: one with no database (a blank, landing or docs app) has no use for them.
	if listsModule(moduleList, dataPackage) && (!listsModule(moduleList, eventsPackage) || !listsModule(moduleList, storagePackage) || !listsModule(moduleList, livePackage)) {
		fmt.Fprintln(stdout, "For files and live data (Weft 0.4.0), list events.Module(), storage.Module() and live.Module() in app/modules.go if you want them; see .weft/AGENTS.md.")
	}
	// Weft's lint rules came with 0.5.0. An app from before has no line for
	// them, and upgrade changes no line it was not asked to: it says the one.
	if pkg, err := os.ReadFile(filepath.Join(appDir, "package.json")); err == nil && !strings.Contains(string(pkg), `"@weft/eslint-plugin"`) {
		fmt.Fprintln(stdout, `This app has no @weft/eslint-plugin, which weft check uses; add "@weft/eslint-plugin": "workspace:*" to devDependencies in package.json and run pnpm install.`)
	}
	sayVuePin(stdout, appDir, bundle)
	if _, err := os.Stat(filepath.Join(appDir, "web", "session.ts")); err == nil {
		fmt.Fprintln(stdout, "web/session.ts is kept: pages may now import useSession, requireSession and nextPath from @weft/ui, and once none imports ../session.ts, the file can go.")
	}
	sayWeftServe(appDir, stderr)
	return 0
}

// accountFiles are the pages and forms of the login's links and accounts,
// which weft create writes from 0.2.0 and an app made before has not.
var accountFiles = []string{
	"web/components/AccountLinks.vue", "web/components/AccountPanel.vue", "web/components/ForgotForm.vue",
	"web/components/PasswordForm.vue", "web/components/RegisterForm.vue", "web/components/UsersPanel.vue",
	"web/pages/account.vue", "web/pages/forgot.vue", "web/pages/password.vue", "web/pages/register.vue", "web/pages/users.vue",
	"web/session-check.ts",
}

// The two files of the app that upgrade looks for by name, as the app's
// root is asked for them.
var (
	modulesFile  = filepath.Join("app", "modules.go")
	passwordPage = filepath.Join("web", "pages", "password.vue")
)

// addAccountFiles writes each of accountFiles from the bundle's template that
// the app, opened as root, does not have, and returns those it wrote. A file
// the app has is the author's and is never written over, a link that leads
// nowhere included: each is made new (O_EXCL), so one that appears between
// the look and the write stops the upgrade too. Nor are other template files
// written, so a page or module the author removed does not come back. A
// folder on the way that is a link out of the app is refused, not followed.
func addAccountFiles(bundle fs.FS, root *os.Root) ([]string, error) {
	var added []string
	for _, f := range accountFiles {
		name := filepath.FromSlash(f)
		if _, err := root.Lstat(name); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return added, notInApp(f, err)
		}
		content, err := fs.ReadFile(bundle, "template/"+f)
		if err != nil {
			return added, fmt.Errorf("the bundle's template has no %s (%v); reinstall weft", f, err)
		}
		if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return added, notInApp(f, err)
		}
		file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return added, notInApp(f, err)
		}
		_, err = file.Write(content)
		if closed := file.Close(); err == nil {
			err = closed
		}
		if err != nil {
			return added, err
		}
		added = append(added, f)
	}
	return added, nil
}

// leavesApp says whether err is os.Root's refusal of a path that a link on
// the way to it, or the file itself, takes outside the root. The os package
// gives the refusal no name to compare with, so it is known by its words,
// which TestLeavesApp holds to.
func leavesApp(err error) bool {
	var refused *fs.PathError
	return errors.As(err, &refused) && refused.Err != nil && refused.Err.Error() == "path escapes from parent"
}

// notInApp is the sentence for file, a path in the app with slashes, when
// err is that refusal; any other error is returned as it is.
func notInApp(file string, err error) error {
	if !leavesApp(err) {
		return err
	}
	return fmt.Errorf("%s is not inside the app: a folder on the way to it, or the file itself, is a link that leaves the app's folder, and weft upgrade writes nothing outside it; make it a folder of the app and run weft upgrade again", file)
}

// sayWeftServe says how to move an app whose Go, in its folder's .go files,
// still uses weft.Serve, which moved to warp: an app made by Weft 0.0.6 or
// before does not compile once upgraded. main.go is looked at first.
func sayWeftServe(appDir string, stderr io.Writer) {
	entries, _ := os.ReadDir(appDir)
	names := []string{"main.go"}
	for _, e := range entries {
		if n := e.Name(); strings.HasSuffix(n, ".go") && n != "main.go" && !e.IsDir() {
			names = append(names, n)
		}
	}
	for _, n := range names {
		if usesWeftServe(filepath.Join(appDir, n)) {
			fmt.Fprintf(stderr, "weft upgrade: %s still calls weft.Serve, which moved; see https://weft.base.al/docs/reference/cli#moving-an-app-to-warp for the two lines to change.\n", n)
			return
		}
	}
}

// usesWeftServe reports whether the Go file at path uses Serve from the root
// package, github.com/flakerimi/weft, under whatever name it is imported:
// the code is parsed, so a comment naming weft.Serve is not a use. A file
// that does not parse is left to the Go compiler.
func usesWeftServe(path string) bool {
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		return false
	}
	name := ""
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == "github.com/flakerimi/weft" {
			name = "weft"
			if imp.Name != nil {
				name = imp.Name.Name
			}
		}
	}
	if name == "" || name == "_" {
		return false
	}
	found := false
	var look func(n ast.Node) bool
	look = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if x, ok := n.X.(*ast.Ident); ok && x.Name == name && n.Sel.Name == "Serve" {
				found = true
			}
			// What follows the dot is another package's or a value's own name.
			ast.Inspect(n.X, look)
			return false
		case *ast.Ident:
			// Imported with a dot, Serve is named alone.
			if name == "." && n.Name == "Serve" {
				found = true
			}
		}
		return !found
	}
	ast.Inspect(f, look)
	return found
}

// newerVersion says whether version a is newer than b, by semantic
// versioning's precedence, for versions shaped as scripts/version.sh accepts
// (1.2.3, 1.2.3-alpha.1). A development build's version (one ending -dev) is
// older than any other. A version of another shape is never newer, nor older.
func newerVersion(a, b string) bool {
	if !versionShape.MatchString(a) || !versionShape.MatchString(b) {
		return false
	}
	if devBuild(a) != devBuild(b) {
		return devBuild(b)
	}
	return compareVersions(a, b) > 0
}

func devBuild(v string) bool { return strings.HasSuffix(v, "-dev") }

// compareVersions returns -1, 0 or 1 as a is older than, as old as, or newer
// than b, and 0 when either is not a version.
func compareVersions(a, b string) int {
	ma, mb := versionShape.FindStringSubmatch(a), versionShape.FindStringSubmatch(b)
	if ma == nil || mb == nil {
		return 0
	}
	for i := 1; i <= 3; i++ {
		if c := compareNumbers(ma[i], mb[i]); c != 0 {
			return c
		}
	}
	pa, pb := ma[4], mb[4]
	switch {
	case pa == pb:
		return 0
	case pa == "":
		return 1 // a release is newer than its pre-releases
	case pb == "":
		return -1
	}
	fa, fb := strings.Split(pa, "."), strings.Split(pb, ".")
	for i := 0; i < len(fa) && i < len(fb); i++ {
		na, nb := numeric.MatchString(fa[i]), numeric.MatchString(fb[i])
		var c int
		switch {
		case na && nb:
			c = compareNumbers(fa[i], fb[i])
		case na:
			c = -1 // a number is older than a word
		case nb:
			c = 1
		default:
			c = strings.Compare(fa[i], fb[i])
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(fa), len(fb))
}

var (
	versionShape = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(?:-([a-z0-9.]+))?$`)
	numeric      = regexp.MustCompile(`^\d+$`)
)

// compareNumbers compares two strings of digits by their value, however long.
func compareNumbers(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if c := cmp.Compare(len(a), len(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// madeWith is the sentence a template's AGENTS.md has, which names it.
var madeWith = regexp.MustCompile("It was made with `weft create --([a-z]+)`")

// templateOf is the template the app was made from: the one package.json
// names; for an app Weft 1.1.0 made, which kept no name, the one the app's
// AGENTS.md says, if it still does; otherwise the default, app.
func templateOf(appDir string, cfg appConfig) string {
	name := cfg.Template
	if name == "" {
		if agents, err := os.ReadFile(filepath.Join(appDir, "AGENTS.md")); err == nil {
			if m := madeWith.FindSubmatch(agents); m != nil {
				name = string(m[1])
			}
		}
	}
	for _, t := range appTemplates {
		if t.name == name {
			return name
		}
	}
	return "app"
}

// writeTemplateAgents writes the template's AGENTS.md, rendered for the app
// named name at this weft's version, into the app's .weft/AGENTS.md, and says
// whether the app has an AGENTS.md of its own. A bundle with no AGENTS.md in
// its template writes nothing. The app is its folder opened as a root, so
// the file is written inside it or not at all.
func writeTemplateAgents(bundle fs.FS, root *os.Root, name, tmpl string) (own bool, err error) {
	// The template's own: the last of its layers that has one, or the default's.
	file := "template/AGENTS.md.tmpl"
	for _, t := range appTemplates {
		if t.name != tmpl {
			continue
		}
		for _, layer := range t.layers {
			if _, err := fs.Stat(bundle, "templates/"+layer+"/AGENTS.md.tmpl"); err == nil {
				file = "templates/" + layer + "/AGENTS.md.tmpl"
			}
		}
	}
	src, err := fs.ReadFile(bundle, file)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, unreadableBundle(err)
	}
	t, err := template.New("AGENTS.md.tmpl").Delims("[[", "]]").Option("missingkey=error").Parse(string(src))
	if err != nil {
		return false, err
	}
	var b strings.Builder
	if err := t.Execute(&b, templateData{Name: name, Version: weft.Version, LocalGo: localModule(weft.Version), Template: tmpl}); err != nil {
		return false, err
	}
	if err := root.WriteFile(filepath.Join(".weft", "AGENTS.md"), []byte(b.String()), 0o644); err != nil {
		return false, notInApp(".weft/AGENTS.md", err)
	}
	_, err = root.Stat("AGENTS.md")
	return err == nil, nil
}

// keepDistIn is keepDist for an upgrade, through the app's folder opened as
// a root: an app that embeds web/dist (it has dist.go) and has none, or an
// empty one, gets the marker of a page build with no files, written inside
// the app or not at all.
func keepDistIn(root *os.Root) error {
	if info, err := root.Stat("dist.go"); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	dist := filepath.Join("web", "dist")
	if _, err := root.Lstat(dist); err == nil {
		dir, err := root.Open(dist)
		if err != nil {
			return nil
		}
		entries, err := dir.ReadDir(1)
		dir.Close()
		if len(entries) > 0 || (err != nil && !errors.Is(err, io.EOF)) {
			return nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	marker := filepath.Join(dist, ".weft-build")
	err := root.MkdirAll(dist, 0o755)
	if err == nil {
		err = root.WriteFile(marker, []byte(unbuiltMarker), 0o644)
	}
	if leavesApp(err) {
		return notInApp("web/dist/.weft-build", err)
	}
	if err != nil {
		return fmt.Errorf("cannot write %s (%v); make the app's folder writable and run the command again", filepath.Join(root.Name(), marker), err)
	}
	return nil
}

// sayVuePin says the line to set when the app's exact pin of Vue is not the
// one the bundle's template pins, which the packages in .weft are built on;
// package.json stays the author's. Until the pin is set, the pages build with
// the app's Vue and Weft's packages with theirs.
func sayVuePin(stdout io.Writer, appDir string, bundle fs.FS) {
	if have, want := vuePin(filepath.Join(appDir, "package.json"), nil), vuePin("template/package.json.tmpl", bundle); have != "" && want != "" && have != want {
		fmt.Fprintf(stdout, "This app pins Vue %s and Weft %s is built on %s; set \"vue\": \"%s\" in package.json and run pnpm install.\n", have, weft.Version, want, want)
	}
}

// vueLine is the exact pin of Vue in a package.json, or in the template's.
var vueLine = regexp.MustCompile(`"vue":\s*"([^"]+)"`)

// vuePin is the Vue a package.json pins: read from the bundle when one is
// given, else from disk; "" when the file or the line is not there.
func vuePin(name string, bundle fs.FS) string {
	var src []byte
	var err error
	if bundle != nil {
		src, err = fs.ReadFile(bundle, name)
	} else {
		src, err = os.ReadFile(name)
	}
	if err != nil {
		return ""
	}
	if m := vueLine.FindSubmatch(src); m != nil {
		return string(m[1])
	}
	return ""
}
