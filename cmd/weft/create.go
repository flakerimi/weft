package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/mail"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"

	"github.com/flakerimi/weft"
)

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// templateData is what a .tmpl file of the app template can use. LocalGo
// says whether go.mod replaces Weft's module with ./.weft/go (a development
// build) or requires it at the release, from GitHub. AuthSecret is the
// app's own AUTH_SECRET, made fresh for each app, which only .env holds.
type templateData struct {
	Name, Module, Version, Theme string
	LocalGo                      bool
	AuthSecret                   string
	// OwnerEmail is AUTH_OWNER_EMAIL; OwnerPassword, when not empty, is
	// AUTH_OWNER_PASSWORD, made for this app.
	OwnerEmail, OwnerPassword string
	// Template is the template's name, as --template takes it.
	Template string
}

// reserved are names an app may not take: its binary, named like the app,
// would be written into a folder of the app or of its build.
var reserved = map[string]bool{"web": true, "api": true, "app": true, "node_modules": true, "dist": true}

// appTemplate is a starting point weft create writes: the default app, or
// the default with the folders of layers written over it, in order (each a
// folder of the bundle's templates/, with a REMOVE file of what it takes out).
type appTemplate struct {
	name, summary string
	layers        []string
	// login says whether the app has the login, and so an owner to set up.
	login bool
}

// appTemplates are the templates, in the order the help lists them.
var appTemplates = []appTemplate{
	{"app", "the default: a Go API, SQLite, an account dashboard after login, and a hello route", []string{"account-dashboard"}, true},
	{"blank", "pages and a Go API, with no database and no login", []string{"blank"}, false},
	{"landing", "a marketing site with plan enquiries, with no database and no login", []string{"blank", "landing", "enquiries"}, false},
	{"docs", "a documentation site written in Markdown, with no database and no login", []string{"blank", "docs"}, false},
	{"dashboard", "the default with customers and their orders, a live table and charts", []string{"dashboard"}, true},
	{"saas", "a landing page, open sign-up, and a private customer and order dashboard", []string{"saas", "enquiries"}, true},
}

const createUsage = "usage is weft create <name> [--template app|blank|landing|docs|dashboard|saas] [--theme neutral|lisa|weft|synthwave|editor|sandstorm] [--module <path>] [--owner <email>|link] [--no-install]."

// createHelp is what weft create says of itself, to --help and to no name.
func createHelp(w io.Writer) {
	b := func(s string) string { return paint(w, bold, s) }
	fmt.Fprintf(w, "%s\n\n", b("weft create <name> [flags]"))
	fmt.Fprintln(w, "Makes a Weft app in a new folder named <name>: Go serves the API and the\npages, in one binary. The name is a lowercase letter, then lowercase letters,\ndigits and hyphens; it is the binary's name too.")
	fmt.Fprintf(w, "\n%s (--template <name>, or the flag of its name)\n", b("Templates"))
	for _, t := range appTemplates {
		fmt.Fprintf(w, "  %s %s\n", paint(w, cyan, fmt.Sprintf("--%-10s", t.name)), t.summary)
	}
	fmt.Fprintf(w, "\n%s\n", b("Flags"))
	for _, f := range [][2]string{
		{"--template <name>", "the template: app (the default), blank, landing, docs, dashboard or saas"},
		{"--theme <name>", "neutral (the default), lisa, weft, synthwave, editor or sandstorm"},
		{"--module <path>", "the Go module path in go.mod; the default is the name"},
		{"--owner <email>|link", "the owner, in a template with the login: that address, with a password"},
		{"", "made for this app and said at the end; or link, a link weft dev logs"},
		{"", "that sets the owner up. Without it, asked on a terminal."},
		{"--no-install", "skip pnpm install, go mod download and weft gen, which weft dev or"},
		{"", "weft build runs later"},
	} {
		fmt.Fprintf(w, "  %s %s\n", paint(w, cyan, fmt.Sprintf("%-21s", f[0])), f[1])
	}
	fmt.Fprintf(w, "\n%s\n  weft create myapp\n  weft create shop --dashboard --theme weft\n  weft create site --landing --no-install\n", b("Examples"))
}

func createCmd(args []string, stdout, stderr io.Writer) int {
	const usage = createUsage
	fl := flag.NewFlagSet("create", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	module := fl.String("module", "", "the Go module path")
	theme := fl.String("theme", "neutral", "neutral, lisa, weft, synthwave, editor or sandstorm")
	noInstall := fl.Bool("no-install", false, "do not run pnpm install or go mod download")
	ownerFlag := fl.String("owner", "", "the owner's email address, or link")
	templateFlag := fl.String("template", "", "app, blank, landing, docs, dashboard or saas")
	short := map[string]*bool{}
	for _, t := range appTemplates {
		short[t.name] = fl.Bool(t.name, false, "the "+t.name+" template")
	}
	for _, a := range args {
		if a == "-h" || a == "--help" || a == "-help" {
			createHelp(stdout)
			return 0
		}
		if a == "--" {
			break
		}
	}
	var names []string
	for {
		if code, done := flagsFailed(fl.Parse(args), "create", usage, stdout, stderr); done {
			return code
		}
		if fl.NArg() == 0 {
			break
		}
		names = append(names, fl.Arg(0))
		args = fl.Args()[1:]
	}
	if len(names) == 0 {
		// Asked with nothing: the command says what it does and takes.
		fmt.Fprintln(stderr, "weft create: give the app a name, as in weft create myapp.")
		fmt.Fprintln(stderr)
		createHelp(stderr)
		return 2
	}
	if len(names) != 1 {
		fmt.Fprintln(stderr, "weft create: give exactly one name; "+usage)
		return 2
	}
	// The template: --template <name>, or the flag of its name; one at most.
	chosen := []string{}
	if *templateFlag != "" {
		chosen = append(chosen, *templateFlag)
	}
	for _, t := range appTemplates {
		if *short[t.name] && (*templateFlag != t.name) {
			chosen = append(chosen, t.name)
		}
	}
	if len(chosen) > 1 {
		fmt.Fprintf(stderr, "weft create: %s are %d templates; give one.\n", strings.Join(chosen, " and "), len(chosen))
		return 2
	}
	tmpl := appTemplates[0]
	if len(chosen) == 1 {
		found := false
		for _, t := range appTemplates {
			if t.name == chosen[0] {
				tmpl, found = t, true
			}
		}
		if !found {
			fmt.Fprintf(stderr, "weft create: %q is not a template; use app, blank, landing, docs, dashboard or saas.\n", chosen[0])
			return 2
		}
	}
	name := names[0]
	if !nameRe.MatchString(name) {
		fmt.Fprintf(stderr, "weft create: %q is not a name; use a lowercase letter then lowercase letters, digits and hyphens, at most 64 in all.\n", name)
		return 2
	}
	if reserved[name] {
		fmt.Fprintf(stderr, "weft create: %s is the name of a folder Weft uses in an app, where its binary would be written; choose another name.\n", name)
		return 2
	}
	if *module == "" {
		*module = name
	}
	if strings.ContainsAny(*module, " \t\r\n\"`\\") {
		fmt.Fprintf(stderr, "weft create: %q is not a module path; use a path without spaces or quotes.\n", *module)
		return 2
	}
	switch *theme {
	case "neutral", "lisa", "weft", "synthwave", "editor", "sandstorm":
	default:
		fmt.Fprintf(stderr, "weft create: %q is not a theme; use neutral, lisa, weft, synthwave, editor or sandstorm.\n", *theme)
		return 2
	}

	if *ownerFlag != "" && *ownerFlag != "link" && !isAddress(*ownerFlag) {
		fmt.Fprintf(stderr, "weft create: --owner is %q; give the owner's email address, who gets a password made for this app, or link, for the setup link weft dev logs.\n", *ownerFlag)
		return 2
	}

	if err := prerequisites(); err != nil {
		fmt.Fprintf(stderr, "weft create: %v.\n", strings.TrimSuffix(err.Error(), "."))
		return 1
	}
	if entries, err := os.ReadDir(name); err == nil && len(entries) > 0 {
		fmt.Fprintf(stderr, "weft create: %s already exists and is not empty; choose another name or move it away.\n", name)
		return 1
	} else if info, statErr := os.Stat(name); err != nil && statErr == nil {
		if info.IsDir() {
			fmt.Fprintf(stderr, "weft create: %s already exists and cannot be read; choose another name or move it away.\n", name)
			return 1
		}
		fmt.Fprintf(stderr, "weft create: %s already exists and is not a folder; choose another name or move it away.\n", name)
		return 1
	}
	bundle, err := openBundle()
	if err != nil {
		fmt.Fprintf(stderr, "weft create: %v.\n", strings.TrimSuffix(err.Error(), "."))
		return 1
	}
	if localModule(weft.Version) && !hasLocalModule(bundle) {
		fmt.Fprintf(stderr, "weft create: the bundle in %s was staged for a release, so it has no Go package (weft/go) for the replace a development weft writes; stage it with scripts/bundle.sh without WEFT_VERSION.\n", os.Getenv("WEFT_BUNDLE"))
		return 1
	}
	secret, err := newSecret()
	if err != nil {
		fmt.Fprintf(stderr, "weft create: cannot make a random AUTH_SECRET (%v); run the command again.\n", err)
		return 1
	}
	// How the owner signs in, where the template has the login: said by
	// --owner, or asked on a terminal.
	who := owner{}
	switch {
	case !tmpl.login:
	case *ownerFlag == "link":
	case *ownerFlag != "":
		who = owner{email: *ownerFlag, password: newPassword(), shown: onTerminal(stdout)}
	default:
		if in := ownerInput(); in != nil {
			who = askOwner(name, in, stdout)
		}
	}
	data := templateData{Template: tmpl.name, Name: name, Module: *module, Version: weft.Version, Theme: *theme, LocalGo: localModule(weft.Version), AuthSecret: secret, OwnerEmail: who.address(), OwnerPassword: who.password}
	err = writeTemplate(bundle, "template", name, data)
	for _, layer := range tmpl.layers {
		if err == nil {
			err = writeLayer(bundle, layer, name, data)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "weft create: cannot write %s (%v); fix that and run the command again.\n", name, err)
		return 1
	}
	// An empty page build's marker, so dist.go's embed matches and go test
	// ./... works before the first weft build, which replaces it; a binary
	// built with it refuses to start, saying the pages are not built.
	if err := writeUnbuilt(name); err != nil {
		fmt.Fprintf(stderr, "weft create: cannot write %s (%v); fix that and run the command again.\n", filepath.Join(name, "web", "dist", ".weft-build"), err)
		return 1
	}
	if err := unpack(bundle, name, weft.Version); err != nil {
		fmt.Fprintf(stderr, "weft create: %v.\n", strings.TrimSuffix(err.Error(), "."))
		return 1
	}
	if !*noInstall {
		cmd := exec.Command("pnpm", "install")
		cmd.Dir = name
		if err := step(stdout, stderr, "Installing the packages (pnpm install)", false, func(stdout, stderr io.Writer) error {
			cmd.Stdout, cmd.Stderr = stdout, stderr
			return cmd.Run()
		}); err != nil {
			fmt.Fprintf(stderr, "weft create: pnpm install did not finish; run pnpm install in %s to finish.\n", name)
			return 1
		}
		// A development weft's app replaces the module with a folder: nothing is fetched, and nothing is said.
		fetch := func(stdout, stderr io.Writer) error { return fetchModule(name, stdout, stderr) }
		var err error
		if localModule(weft.Version) {
			err = fetch(stdout, stderr)
		} else {
			err = step(stdout, stderr, "Fetching Warp, the Go module, from GitHub", true, fetch)
		}
		if err != nil {
			// weft create again would be refused, the folder being there:
			// weft dev or weft build in it fetches the module again.
			var fe *fetchError
			if errors.As(err, &fe) {
				fmt.Fprintf(stderr, "weft create: Go could not fetch %s %s for %s (see its output above; the module proxy must be reachable); once it can, run cd %s && weft dev (or weft build), which fetches it again.\n", weftModule, fe.version, name, name)
			} else {
				fmt.Fprintf(stderr, "weft create: %v.\n", strings.TrimSuffix(err.Error(), "."))
			}
			return 1
		}
		// Every module go.mod requires, the SQLite driver too, so a proxy
		// out of reach is said here, not by the build weft gen runs.
		dl := exec.Command("go", "mod", "download")
		dl.Dir, dl.Env = name, hostBuildEnv(os.Environ())
		if err := step(stdout, stderr, "Downloading the Go modules (go mod download)", true, func(stdout, stderr io.Writer) error {
			dl.Stdout, dl.Stderr = stdout, stderr
			return dl.Run()
		}); err != nil {
			fmt.Fprint(stdout, tmpl.ownerLines(name, who))
			fmt.Fprintf(stderr, "weft create: Go could not download the modules %s/go.mod requires, such as the SQLite driver (see its output above), so %s is made but does not build yet; check the network or GOPROXY, then run cd %s && weft gen.\n", name, name, name)
			return 1
		}
		if err := writeTypes(name, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "weft create: %v.\n", strings.TrimSuffix(err.Error(), "."))
			return 1
		}
		// The client the login and setup pages call, so they type-check
		// before the first weft dev or weft build.
		// Its paths are absolute, as the Go build runs in the app's folder.
		abs, err := filepath.Abs(name)
		if err == nil {
			err = step(stdout, stderr, "Building the Go to write the typed client (weft gen)", true, func(_, stderr io.Writer) error {
				_, err := genTypes(context.Background(), "create", abs, stderr)
				return err
			})
		}
		if err != nil {
			fmt.Fprint(stdout, tmpl.ownerLines(name, who))
			fmt.Fprintf(stderr, "weft create: weft gen did not write %s in %s (see the output above); once that is fixed, run cd %s && weft gen.\n", filepath.ToSlash(apiTypes), name, name)
			return 1
		}
	}
	fmt.Fprintf(stdout, "%s %s.\n%s  Next: %s\n", paint(stdout, green, "Created"), paint(stdout, bold, name), tmpl.ownerLines(name, who), paint(stdout, cyan, "cd "+name+" && weft dev"))
	return 0
}

// ownerLines says how the owner signs in, in a template that has the login.
func (t appTemplate) ownerLines(app string, o owner) string {
	if !t.login {
		return ""
	}
	return ownerLines(app, o)
}

// writeLayer writes a template's layer over the app in dir: the paths its
// REMOVE file lists are taken out (a path a line, of a file or a folder of
// the app, # for a comment), then its files are written as writeTemplate
// writes them, over what is there.
func writeLayer(bundle fs.FS, layer, dir string, data templateData) error {
	folder := "templates/" + layer
	list, err := fs.ReadFile(bundle, folder+"/REMOVE")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// What a list names is taken out inside the app's folder, opened as a
	// root: a name that leaves it is the layer's mistake, and is refused by
	// the system too, whatever the name turns out to mean on this one.
	var root *os.Root
	for line := range strings.SplitSeq(string(list), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Localize takes a path of slashes to this system's, and refuses one
		// that is not a plain path below here: .., a root, and on Windows a
		// drive, a backslash or a device's name, which fs.ValidPath lets by.
		local, err := filepath.Localize(line)
		if err != nil || line == "." {
			return fmt.Errorf("%s/REMOVE names %q, which is not a path inside the app", folder, line)
		}
		if root == nil {
			if root, err = os.OpenRoot(dir); err != nil {
				return err
			}
			defer root.Close()
		}
		if err := root.RemoveAll(local); err != nil {
			if leavesApp(err) {
				return fmt.Errorf("%s/REMOVE names %q, which is not a path inside the app: a link on the way to it leaves the app's folder", folder, line)
			}
			return err
		}
	}
	return writeTemplate(bundle, folder, dir, data)
}

// writeTemplate writes the bundle's folder into dir. A file ending .tmpl is
// rendered with the delimiters [[ and ]] (Vue uses {{ }}) and loses the
// suffix; gitignore.tmpl, env.tmpl and env.sample.tmpl become .gitignore,
// .env and .env.sample.
func writeTemplate(bundle fs.FS, folder, dir string, data templateData) error {
	src, err := fs.Sub(bundle, folder)
	if err != nil {
		return err
	}
	if _, err := fs.Stat(src, "."); err != nil {
		return fmt.Errorf("the bundle has no %s folder: %w", folder, err)
	}
	return fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(p))
		// A folder is made when a file is written into it, so a folder with
		// no file is not written: an embedded bundle has none either.
		if d.IsDir() {
			return nil
		}
		// A layer's list of what it takes out is not a file of the app.
		if p == "REMOVE" {
			return nil
		}
		content, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		if strings.HasSuffix(p, ".tmpl") {
			t, err := template.New(p).Delims("[[", "]]").Option("missingkey=error").Parse(string(content))
			if err != nil {
				return err
			}
			var b strings.Builder
			if err := t.Execute(&b, data); err != nil {
				return err
			}
			content = []byte(b.String())
			p = strings.TrimSuffix(p, ".tmpl")
			// The template's dotfiles are kept without the dot, as a tool
			// that reads a folder may treat .gitignore and .env as its own.
			switch base := path.Base(p); base {
			case "gitignore", "env", "env.sample":
				p = path.Join(path.Dir(p), "."+base)
			}
			target = filepath.Join(dir, filepath.FromSlash(p))
		}
		mode := os.FileMode(0o644)
		if info, err := d.Info(); err == nil && info.Mode()&0o111 != 0 {
			mode = 0o755
		}
		if p == ".env" {
			mode = 0o600 // it holds the app's AUTH_SECRET
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, content, mode)
	})
}

// unbuiltMarker is the .weft-build of a page build with no files, which
// weft-build-pages takes as its own and replaces, and warp.Serve refuses.
const unbuiltMarker = `{"weft":1,"files":[]}` + "\n"

// writeUnbuilt writes unbuiltMarker into dir/web/dist.
func writeUnbuilt(dir string) error {
	d := filepath.Join(dir, "web", "dist")
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(d, ".weft-build"), []byte(unbuiltMarker), 0o644)
}

// owner is how an app's owner, its first account, signs in: with a password
// made for this app, which .env gives the app at its first start, or, with
// none, by the setup link the app logs. The password is said only to a
// person at a terminal (shown); a script's output, which may be kept, is
// told where it is.
type owner struct {
	email, password string
	shown           bool
}

// placeholder is AUTH_OWNER_EMAIL until the owner's own address is written.
const placeholder = "owner@example.com"

// address is AUTH_OWNER_EMAIL: the owner's own, or the placeholder.
func (o owner) address() string {
	if o.email == "" {
		return placeholder
	}
	return o.email
}

// ownerLines says, after an app is made, how its owner signs in.
func ownerLines(app string, o owner) string {
	env := filepath.Join(app, ".env")
	if o.password == "" {
		return "  The owner: weft dev logs \"Set up the owner at …\" with a link at its first start; open it to choose the password. The owner's address is " + o.address() + " (AUTH_OWNER_EMAIL in " + env + ").\n"
	}
	if !o.shown {
		return "  Sign in at /login as " + o.email + " with the password made for this app, which is AUTH_OWNER_PASSWORD in " + env + "; change it at /account.\n"
	}
	return "  Sign in at /login as " + o.email + " with the password " + o.password + " (made for this app and kept as AUTH_OWNER_PASSWORD in " + env + "; change it at /account).\n"
}

// onTerminal reports whether w is a terminal, where a person reads what is
// written and nothing keeps it.
func onTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && isTerminal(f)
}

// newPassword is a password for one app's owner: 80 bits from crypto/rand,
// as four groups of four letters and digits that are easy to read and type.
// No app is given one another app has, so none is known ahead of time.
func newPassword() string {
	t := strings.ToLower(rand.Text()) // 26 characters of base32, never fewer
	return t[0:4] + "-" + t[4:8] + "-" + t[8:12] + "-" + t[12:16]
}

// isAddress reports whether s is an email address and nothing more, and one
// .env gives back as it is written: with no quote, space or tab in it, and
// not beginning with an apostrophe, which .env would take for a quoted value.
func isAddress(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && !strings.ContainsAny(s, "\" \t") && !strings.HasPrefix(s, "'")
}

// gitEmail is the address git has for the person at the keyboard, or "";
// a test puts its own in its place.
var gitEmail = func() string {
	out, err := exec.Command("git", "config", "--get", "user.email").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// createInput is what weft create's question is answered from in a test; nil
// means the terminal, when the command runs on one.
var createInput io.Reader

// ownerInput is where the owner question is answered from, or nil when there
// is no one to ask: a script, a pipe, a test that gave no answers.
func ownerInput() io.Reader {
	if createInput != nil {
		return createInput
	}
	if isTerminal(os.Stdin) && isTerminal(os.Stdout) {
		return os.Stdin
	}
	return nil
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// askOwner asks whose the app's owner account is, and answers it with a
// password made for the app: the address git has for the person (or the
// placeholder, without one), another they write, or neither, which is the
// setup link. The end of the input is the link too. No password is typed
// here, where it would be shown.
func askOwner(app string, in io.Reader, out io.Writer) owner {
	r := bufio.NewReader(in)
	// A line, trimmed, and whether there was one to read.
	line := func() (string, bool) {
		s, err := r.ReadString('\n')
		return strings.TrimSpace(s), err == nil || s != ""
	}
	first, shown := gitEmail(), ""
	if isAddress(first) {
		shown = first
	} else {
		first, shown = placeholder, placeholder+", a placeholder to change in "+filepath.Join(app, ".env")
	}
	fmt.Fprintf(out, "The owner of %s is its first account, and signs in with a password made for this app. Whose is it?\n  1. %s (Enter)\n  2. another address\n  3. decide later: weft dev logs a link that sets the owner up\n", app, shown)
	for {
		fmt.Fprint(out, "Choose 1, 2 or 3: ")
		choice, ok := line()
		switch {
		case !ok || choice == "3":
			return owner{}
		case choice == "" || choice == "1":
			return owner{email: first, password: newPassword(), shown: true}
		case choice == "2":
			for {
				fmt.Fprint(out, "The owner's email address: ")
				s, ok := line()
				if !ok {
					return owner{}
				}
				if isAddress(s) {
					return owner{email: s, password: newPassword(), shown: true}
				}
				fmt.Fprint(out, "That is not an email address; write one such as you@example.com.\n")
			}
		}
	}
}

// newSecret is a fresh AUTH_SECRET: 48 bytes from crypto/rand in base64url
// without padding, 64 characters, which is what the session cookie is signed
// with.
func newSecret() (string, error) {
	b := make([]byte, 48)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
