package main

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Each starter applies its layers over the shared base in templates/app/:
// a REMOVE list, then files written over. A path a REMOVE names is one the
// default, or a layer before it, writes: a file renamed there and left in a
// REMOVE would stay in every app of that template, unnoticed. Every layer a
// template names is a folder, and every folder is a layer some template names.
func TestTemplateLayers(t *testing.T) {
	root := filepath.Join("..", "..", "templates")
	written := func(dir, p string) bool {
		for _, name := range []string{p, p + ".tmpl"} {
			if _, err := os.Stat(filepath.Join(root, dir, filepath.FromSlash(name))); err == nil {
				return true
			}
		}
		// A dotfile is kept in the template without its dot.
		if base := filepath.Base(p); strings.HasPrefix(base, ".") {
			_, err := os.Stat(filepath.Join(root, dir, filepath.FromSlash(filepath.Dir(p)), base[1:]+".tmpl"))
			return err == nil
		}
		return false
	}
	used := map[string]bool{}
	for _, tmpl := range appTemplates {
		if len(tmpl.layers) == 0 {
			t.Errorf("the %s starter has no template layer", tmpl.name)
		}
		for i, layer := range tmpl.layers {
			used[layer] = true
			list, err := os.ReadFile(filepath.Join(root, layer, "REMOVE"))
			if err != nil {
				t.Errorf("the %s template's layer %s: %v", tmpl.name, layer, err)
				continue
			}
			for line := range strings.SplitSeq(string(list), "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				under := append([]string{"app"}, tmpl.layers[:i]...)
				found := false
				for _, dir := range under {
					found = found || written(dir, line)
				}
				if !found {
					t.Errorf("templates/%s/REMOVE names %s, which neither the default nor a layer before it writes (%v)", layer, line, under)
				}
				if written(layer, line) {
					t.Errorf("templates/%s removes %s and writes it too; take it out of REMOVE", layer, line)
				}
			}
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() && e.Name() != "app" && !used[e.Name()] {
			t.Errorf("templates/%s is a layer no template of weft create names", e.Name())
		}
	}
}

// The landing and SaaS templates draw the same hero, each from its own copy
// of three files (the SaaS app is laid over the default, not over the
// landing one). The copies are the same byte for byte, or one was changed
// alone.
func TestLandingAndSaasShareTheirHero(t *testing.T) {
	root := filepath.Join("..", "..", "templates")
	for _, f := range []string{"web/components/ParcelArt.vue", "web/components/ProductPreview.vue", "web/styles/site.css"} {
		landing, err := os.ReadFile(filepath.Join(root, "landing", filepath.FromSlash(f)))
		if err != nil {
			t.Error(err)
			continue
		}
		saas, err := os.ReadFile(filepath.Join(root, "saas", filepath.FromSlash(f)))
		if err != nil {
			t.Error(err)
			continue
		}
		if !bytes.Equal(landing, saas) {
			t.Errorf("templates/landing/%[1]s and templates/saas/%[1]s differ; they are one file kept twice, so copy the one you changed over the other", f)
		}
	}
}

// A layer that names a path outside the app is refused, and nothing outside
// the app is touched: the list is the layer's, and a mistake in it must not
// reach the folder the app is made in.
func TestLayerRemovesOnlyInsideTheApp(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(keep, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../keep.txt", "/etc/hosts", ".", "a/../../keep.txt"} {
		bundle := os.DirFS(writeTree(t, map[string]string{"templates/x/REMOVE": bad + "\n", "templates/x/a.txt": "a"}))
		err := writeLayer(bundle, "x", app, templateData{})
		if err == nil || !strings.Contains(err.Error(), "not a path inside the app") {
			t.Errorf("REMOVE %q: %v, want it refused", bad, err)
		}
	}
	if got, _ := os.ReadFile(keep); string(got) != "mine" {
		t.Errorf("a file outside the app is now %q", got)
	}
	// A path of the app that a link takes out of it is refused too, and what
	// it leads to stays: the removal is made inside the app's folder, opened
	// as a root, not by a path put together from its name. The link itself
	// is the app's, and may go.
	if runtime.GOOS != "windows" {
		outside := filepath.Join(dir, "outside")
		theirs := filepath.Join(outside, "theirs.txt")
		if err := os.MkdirAll(outside, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(theirs, []byte("theirs"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(app, "linked")); err != nil {
			t.Fatal(err)
		}
		bundle := os.DirFS(writeTree(t, map[string]string{"templates/x/REMOVE": "linked/theirs.txt\n", "templates/x/a.txt": "a"}))
		if err := writeLayer(bundle, "x", app, templateData{}); err == nil || !strings.Contains(err.Error(), `templates/x/REMOVE names "linked/theirs.txt", which is not a path inside the app`) {
			t.Errorf("REMOVE of a path through a link out of the app: %v, want it refused", err)
		}
		if got, _ := os.ReadFile(theirs); string(got) != "theirs" {
			t.Errorf("the file the link leads to is now %q", got)
		}
		bundle = os.DirFS(writeTree(t, map[string]string{"templates/x/REMOVE": "linked\n", "templates/x/a.txt": "a"}))
		if err := writeLayer(bundle, "x", app, templateData{}); err != nil {
			t.Errorf("REMOVE of the link itself: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(app, "linked")); !os.IsNotExist(err) {
			t.Errorf("the link is still in the app (%v)", err)
		}
		if got, _ := os.ReadFile(theirs); string(got) != "theirs" {
			t.Errorf("removing the link changed what it led to: %q", got)
		}
	}
	// A list that fits: the path goes, the layer's files are written, and REMOVE itself is not.
	if err := os.WriteFile(filepath.Join(app, "old.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	bundle := os.DirFS(writeTree(t, map[string]string{"templates/x/REMOVE": "# gone\nold.txt\n\n", "templates/x/a.txt.tmpl": "for [[.Name]]"}))
	if err := writeLayer(bundle, "x", app, templateData{Name: "demo"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(app, "a.txt")); string(got) != "for demo" || exists(t, filepath.Join(app, "old.txt")) || exists(t, filepath.Join(app, "REMOVE")) {
		t.Errorf("after the layer: a.txt %q, old.txt there %v, REMOVE there %v", got, exists(t, filepath.Join(app, "old.txt")), exists(t, filepath.Join(app, "REMOVE")))
	}
}

// writeTree writes files, by path, under a temporary folder and returns it.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, content := range files {
		target := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// serve starts the app's binary on a port of its own and waits for its front
// page; it returns the app's address and what it logs.
func serve(t *testing.T, app, name string) (string, *logBuffer) {
	t.Helper()
	port := freeTestPort(t)
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, filepath.Join(app, name+exeSuffix(runtime.GOOS)))
	cmd.Dir = app
	cmd.Env = append(os.Environ(), "PORT="+strconv.Itoa(port))
	logs := &logBuffer{}
	cmd.Stdout, cmd.Stderr = logs, logs
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	t.Cleanup(func() { cancel(); <-exited })
	url := "http://127.0.0.1:" + strconv.Itoa(port)
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		select {
		case <-exited:
			t.Fatalf("%s stopped: %s", name, logs.String())
		default:
		}
		if res, err := http.Get(url + "/"); err == nil {
			res.Body.Close()
			return url, logs
		}
	}
	t.Fatalf("%s did not answer within 15 s: %s", name, logs.String())
	return "", nil
}

// Every template makes an app that is ready to work on: weft check finds
// nothing in it, its Go tests pass, weft build builds it, and built it
// serves the pages the template is for. The ones without the login have no
// trace of it, nor of the database; the ones with it sign the owner in with
// the password made for the app.
func TestCreateTemplates(t *testing.T) {
	if testing.Short() {
		t.Skip("creates, installs and builds an app of every template")
	}
	inTempDir(t, "work")
	work, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		// pages are addresses and words each must have, as the server draws it.
		pages map[string][]string
		// has and lacks are files of the app.
		has, lacks []string
		goTest     string
		login      bool
		then       func(t *testing.T, url, cookie string)
	}{
		{
			name: "app",
			pages: map[string][]string{
				"/":          {"Welcome", "What to change first"},
				"/workspace": {`<weft-island data-id="AccountOverview"`},
				"/account":   {"Back to dashboard"},
			},
			has:    []string{"web/pages/workspace.vue", "web/components/AccountOverview.vue"},
			goTest: "app/hello",
			login:  true,
		},
		{
			name:   "blank",
			pages:  map[string][]string{"/": {">Welcome</h1>", "What to change first", `<weft-island data-id="Hello"`, "app/hello/routes.go", `<link rel="icon" href="/favicon.svg" type="image/svg+xml">`}},
			has:    []string{"app/hello/routes.go", "web/components/Hello.vue", "web/public/favicon.svg"},
			lacks:  []string{"web/pages/login.vue", "web/components/LoginForm.vue", "web/components/OwnerNotice.vue", "web/session-check.ts", "web/answers.ts", "go.sum", "data", "REMOVE"},
			goTest: "app/hello",
		},
		{
			name:   "landing",
			pages:  map[string][]string{"/contact": {"Contact the team", `<weft-island data-id="EnquiryForm"`}, "/": {"Every order knows where it is.", "A parcel on its way", "How it works", "From shops that use it", "One price for the shop", "Before you start", "Start with your next order.", "A picture of the product", `<weft-island data-id="SiteHeader" data-when="media" data-media="(max-width: 639.98px)">`, `<weft-island data-id="Faq" data-when="visible">`}},
			has:    []string{"web/components/SiteHeader.vue", "web/components/SiteFooter.vue", "web/components/ProductPreview.vue", "web/components/ParcelArt.vue", "web/styles/site.css", "web/public/favicon.svg"},
			lacks:  []string{"web/components/Hello.vue", "web/pages/login.vue", "go.sum", "REMOVE", "web/components/SiteHeader.vue.tmpl"},
			goTest: "app/contact",
		},
		{
			name: "docs",
			pages: map[string][]string{
				"/":                         {"Read the docs", "In these docs", `href="/docs/guides/organise"`, "Folders, the sidebar and the order of pages."},
				"/docs":                     {"Start here", "Add a page", `href="/docs/guides/write-a-page"`, `<aside id="docs-nav" class="docs-nav" popover`, `popovertarget="docs-nav"`, `popovertargetaction="hide"`},
				"/docs/guides/write-a-page": {"Frontmatter", "On this page", `rel="next"`},
				"/docs/guides/organise":     {"The sidebar", `rel="prev"`},
			},
			has:    []string{"web/content/docs/index.md", "web/content.config.ts", "web/pages/docs/[...slug].vue", "web/styles/docs.css"},
			lacks:  []string{"web/components/Hello.vue", "web/pages/login.vue", "go.sum", "REMOVE"},
			goTest: "app/hello",
		},
		{
			name: "dashboard",
			pages: map[string][]string{
				"/":            {"Dashboard", "Orders", "The last 14 days", "Search", `<weft-island data-id="DashboardScreen" data-when="load">`},
				"/orders":      {"Orders", `<weft-island data-id="OrdersScreen" data-when="load">`},
				"/orders/7":    {"Order", `<weft-island data-id="OrderScreen" data-when="load">`},
				"/customers":   {"Customers", `<weft-island data-id="CustomersScreen" data-when="load">`},
				"/customers/3": {"Customer", `<weft-island data-id="CustomerScreen" data-when="load">`},
				"/login":       {"Sign in"},
				"/account":     {"Your account", `<weft-island data-id="AccountScreen" data-when="load">`},
				"/users":       {"Users", `<weft-island data-id="UsersScreen" data-when="load">`},
			},
			has:    []string{"app/orders/model.go", "app/orders/stats.go", "app/orders/orders_test.go", "app/customers/model.go", "app/customers/customers_test.go", "web/components/CustomersTable.vue", "web/components/CustomersScreen.vue", "web/components/CustomerScreen.vue", "web/pages/customers/index.vue", "web/pages/customers/[id].vue", "web/components/OrdersOverview.vue", "web/components/AppFrame.vue", "web/components/Launcher.vue", "web/styles/app.css", "web/components/DashboardScreen.vue", "web/components/OrdersScreen.vue", "web/components/OrderScreen.vue", "web/components/AccountScreen.vue", "web/components/UsersScreen.vue", "go.sum"},
			lacks:  []string{"app/hello", "web/components/Hello.vue", "web/components/AccountLinks.vue", "web/components/OwnerNotice.vue", "REMOVE"},
			goTest: "app/orders",
			login:  true,
			then: func(t *testing.T, url, cookie string) {
				if code, body := get(t, url+"/api/orders/stats"); code != 401 {
					t.Errorf("GET /api/orders/stats without a session = %d %s", code, body)
				}
				code, body := getWith(t, url+"/api/orders/stats", cookie)
				if code != 200 || !strings.HasPrefix(body, `{"orders":0,"revenue":0,"open":0,"by_status":[{"status":"pending","orders":0,"revenue":0},`) || strings.Count(body, `"day":"`) != 14 {
					t.Errorf("GET /api/orders/stats as the owner = %d %s", code, body)
				}
				// An order belongs to a customer: one for a customer there is not
				// is refused, one for a customer there is carries the customer's
				// name, and that customer cannot then be deleted.
				order := map[string]any{"customer_id": 1, "total": 12, "status": "paid", "placed": "2026-01-02T00:00:00Z"}
				if code, body, _ := postJSON(t, url+"/api/orders", order, cookie); code != 422 {
					t.Errorf("POST /api/orders for a customer there is not = %d %s, want 422", code, body)
				}
				if code, body, _ := postJSON(t, url+"/api/customers", map[string]any{"name": "Ada"}, cookie); code != 201 || !strings.Contains(body, `"id":1`) {
					t.Fatalf("POST /api/customers = %d %s", code, body)
				}
				if code, body, _ := postJSON(t, url+"/api/orders", order, cookie); code != 201 || !strings.Contains(body, `"customer_id":1`) || !strings.Contains(body, `"customer":{"id":1,"name":"Ada"}`) {
					t.Errorf("POST /api/orders for the customer = %d %s, want it to carry the customer's name", code, body)
				}
				req, err := http.NewRequest(http.MethodDelete, url+"/api/customers/1", nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Cookie", cookie)
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				said, _ := io.ReadAll(res.Body)
				res.Body.Close()
				if res.StatusCode != 409 || !strings.Contains(string(said), "This customer still has 1 order") {
					t.Errorf("DELETE /api/customers/1, who has an order = %d %s, want 409 and why", res.StatusCode, said)
				}
				t.Run("customer picker and search", func(t *testing.T) {
					browser := browserPath()
					if browser == "" {
						t.Skip("no Chrome or Chromium for the dashboard browser test")
					}
					script := filepath.Join(repoCmdWeft, "testdata", "dashboard-browser.mjs")
					cmd := exec.Command("node", script, browser, url, t.TempDir())
					cmd.Stdin = strings.NewReader(cookie)
					driveBrowser(t, cmd, "the dashboard customer picker and search")
				})
			},
		},
		{
			name: "saas",
			pages: map[string][]string{
				"/":              {"Every order knows where it is.", "A parcel on its way", "One price for the shop", "Billing", `href="/contact?plan=Shop"`, "A picture of the product", `<weft-island data-id="SiteHeader" data-when="load">`, `<weft-island data-id="Pricing" data-when="visible">`, `<weft-island data-id="Faq" data-when="visible">`},
				"/app":           {"Orders dashboard", `<weft-island data-id="Workspace" data-when="load">`},
				"/contact":       {"Contact the team", `<weft-island data-id="EnquiryForm"`},
				"/app/customers": {"Customers", `<weft-island data-id="Workspace"`},
				"/register":      {"Sign up"},
				"/login":         {"Sign in"},
				"/setup":         {`<weft-island data-id="SetupForm" data-when="load"><script type="application/json">{"home":"/app"}</script>`},
				"/password":      {`<weft-island data-id="PasswordForm" data-when="load"><script type="application/json">{"home":"/app"}</script>`},
			},
			has:    []string{"web/pages/app/index.vue", "web/components/Workspace.vue", "web/components/SessionLinks.vue", "web/components/ProductPreview.vue", "web/components/ParcelArt.vue", "web/styles/site.css", "app/hello/routes.go", "app/access_test.go", "app/workspace/routes.go", "app/workspace_test.go", "go.sum"},
			lacks:  []string{"web/components/AccountLinks.vue", "web/components/OwnerNotice.vue", "REMOVE"},
			goTest: "app/hello",
			login:  true,
			then: func(t *testing.T, url, cookie string) {
				if code, body := get(t, url+"/api/auth/settings"); code != 200 || !strings.Contains(body, `"registration":"open"`) {
					t.Errorf("GET /api/auth/settings = %d %s, want sign-ups open", code, body)
				}
				// The viewer can use its own workspace. Other resources still require their own grants.
				if mods := readFile(t, filepath.Join("app", "modules.go")); !strings.Contains(mods, `auth.Module(auth.Only(auth.RoleViewer, "workspace:use"), auth.Grant(auth.RoleMember, "*:read"))`) {
					t.Errorf("app/modules.go must limit the viewer to its workspace:\n%s", mods)
				}
			},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Chdir(work)
			code, out, errs := create(t, "site", "--"+c.name, "--owner", "ana@example.org")
			if code != 0 {
				t.Fatalf("weft create site --%s: exit %d: %s%s", c.name, code, out, errs)
			}
			app := filepath.Join(work, "site")
			// The next template is made in the same place.
			t.Cleanup(func() { os.RemoveAll(app) })
			if !c.login && (strings.Contains(out, "owner") || strings.Contains(out, "Sign in")) {
				t.Errorf("a template with no login spoke of the owner: %q", out)
			}
			if c.login != strings.Contains(out, "  Sign in at /login as ana@example.org with the password made for this app") {
				t.Errorf("stdout %q", out)
			}
			for _, f := range c.has {
				if !exists(t, filepath.Join(app, filepath.FromSlash(f))) {
					t.Errorf("the app has no %s", f)
				}
			}
			for _, f := range c.lacks {
				if exists(t, filepath.Join(app, filepath.FromSlash(f))) {
					t.Errorf("the app has %s", f)
				}
			}
			env := envLines(readFile(t, filepath.Join(app, ".env")))
			if _, has := env["AUTH_SECRET"]; has != c.login {
				t.Errorf(".env has AUTH_SECRET: %v, want %v\n%v", has, c.login, env)
			}
			mod := readFile(t, filepath.Join(app, "go.mod"))
			if strings.Contains(mod, "sqlite") != c.login {
				t.Errorf("go.mod:\n%s", mod)
			}
			for _, doc := range []string{"AGENTS.md", "README.md"} {
				if text := readFile(t, filepath.Join(app, doc)); strings.Contains(text, "[[") || !strings.Contains(text, "site") || (!c.login && (strings.Contains(text, "AUTH_OWNER_EMAIL` in `.env` to") || strings.Contains(text, "`login.vue` signs in"))) {
					t.Errorf("%s:\n%s", doc, text)
				}
			}
			if text := readFile(t, filepath.Join(app, "AGENTS.md")); !strings.Contains(text, "weft create --"+c.name+"`") {
				t.Errorf("AGENTS.md does not say the app was made with --%s:\n%s", c.name, text)
			}
			// The SaaS app lets anyone sign up: its notes say that a sign-up reads every record guarded by role alone.
			if text := readFile(t, filepath.Join(app, "AGENTS.md")); strings.Contains(text, "Who can read what") != (c.name == "saas") {
				t.Errorf("%s: AGENTS.md warns who can read what: %v, want it only for saas", c.name, strings.Contains(text, "Who can read what"))
			}

			t.Chdir(app)
			if code, out, errs := runCmd("check"); code != 0 || out != "weft check: no findings.\n" {
				t.Errorf("weft check: exit %d: %s%s", code, out, errs)
			}
			if out, err := exec.Command("go", "test", "-count=1", "-tags", "dev", "./...").CombinedOutput(); err != nil || !strings.Contains(string(out), "ok  \tsite/"+c.goTest) {
				t.Errorf("go test -tags dev ./...: %v\n%s", err, out)
			}
			if code, out, errs := build(t); code != 0 {
				t.Fatalf("weft build: exit %d: %s%s", code, out, errs)
			}
			checkBuiltPages(t, app)
			url, logs := serve(t, app, "site")
			for path, words := range c.pages {
				code, body := get(t, url+path)
				if code != 200 {
					t.Errorf("GET %s = %d", path, code)
					continue
				}
				for _, w := range words {
					if !strings.Contains(body, w) {
						t.Errorf("GET %s has no %q", path, w)
					}
				}
			}
			if code, _ := get(t, url+"/nowhere"); code != 404 {
				t.Errorf("GET /nowhere = %d, want 404", code)
			}
			cookie := ""
			if c.login {
				// The owner is made from the password in .env, and signs in with it.
				if !strings.Contains(logs.String(), "Made the owner ana@example.org") {
					t.Errorf("the app did not make the owner: %s", logs.String())
				}
				var body string
				code, body, cookie = postJSON(t, url+"/api/auth/login", map[string]string{"email": "ana@example.org", "password": env["AUTH_OWNER_PASSWORD"]}, "")
				if code != 200 || cookie == "" || !strings.Contains(body, `"role":"owner"`) {
					t.Fatalf("signing in with the password in .env = %d %s", code, body)
				}
			} else if code, _ := get(t, url+"/api/auth/settings"); code != 404 {
				t.Errorf("GET /api/auth/settings in an app with no login = %d, want 404", code)
			}
			t.Run("first action", func(t *testing.T) {
				browser := browserPath()
				if browser == "" {
					t.Skip("no Chrome or Chromium for the template browser test")
				}
				script := filepath.Join(repoCmdWeft, "testdata", "starter-browser.mjs")
				cmd := exec.Command("node", script, browser, url, t.TempDir(), c.name)
				cmd.Stdin = strings.NewReader(env["AUTH_OWNER_PASSWORD"])
				driveBrowser(t, cmd, "the first action of the "+c.name+" template")
			})
			if c.then != nil {
				c.then(t, url, cookie)
			}
		})
	}
}

// browserOnly finds, in a page as the server draws it, the controls that do
// nothing until the browser runs them: the menu button of a Header or an
// AppShell, which opens a sheet, the AppShell's sidebar toggle, a question
// of an Accordion, a ToggleGroup's switch, a Form. It reads class
// attributes, so the page's inlined CSS, which names the same classes, does
// not count.
var browserOnly = regexp.MustCompile(`class="(?:[^"]* )?(weft-header__menu|weft-app-shell__menu|weft-app-shell__collapse|weft-accordion__trigger|weft-toggle-group|weft-form)(?: [^"]*)?"`)

// deadControls are the controls of browserOnly that html draws outside every
// island, by class, each once: no script reaches them there, so a visitor
// who presses one sees nothing happen. That is how 1.1.1's templates shipped
// a docs site with no way to its other pages under 860 px, a dashboard whose
// sidebar toggle and menu did nothing, and questions that never opened.
func deadControls(html string) []string {
	// A page's islands do not nest: one inside another is drawn in place.
	var islands [][2]int
	for at := 0; at < len(html); {
		open := strings.Index(html[at:], "<weft-island")
		if open < 0 {
			break
		}
		open += at
		end := strings.Index(html[open:], "</weft-island>")
		if end < 0 {
			end = len(html) - open
		}
		islands = append(islands, [2]int{open, open + end})
		at = open + end
	}
	var dead []string
	for _, m := range browserOnly.FindAllStringSubmatchIndex(html, -1) {
		inside := false
		for _, island := range islands {
			inside = inside || (m[0] >= island[0] && m[0] < island[1])
		}
		if name := html[m[2]:m[3]]; !inside && !slices.Contains(dead, name) {
			dead = append(dead, name)
		}
	}
	return dead
}

func TestDeadControls(t *testing.T) {
	for _, c := range []struct {
		name, html string
		want       []string
	}{
		{"a menu button outside an island", `<header class="weft-header"><span class="weft-header__menu"><button>Menu</button></span></header>`, []string{"weft-header__menu"}},
		{"the same inside one", `<weft-island data-id="SiteHeader" data-when="load"><header class="weft-header"><span class="weft-header__menu"><button>Menu</button></span></header></weft-island>`, nil},
		{"after an island has closed", `<weft-island data-id="A" data-when="load"><p>a</p></weft-island><button class="weft-button weft-app-shell__collapse" type="button">`, []string{"weft-app-shell__collapse"}},
		{"between two islands, each once", `<weft-island data-id="A" data-when="load"></weft-island><form class="weft-form"></form><form class="weft-form"></form><div class="weft-toggle-group weft-pricing__cycles"></div><weft-island data-id="B" data-when="load"><form class="weft-form"></form></weft-island>`, []string{"weft-form", "weft-toggle-group"}},
		{"the page's CSS names the classes too", `<style>.weft-header__menu{display:none}.weft-form{display:grid}</style><p class="weft-form-field">`, nil},
	} {
		if got := deadControls(c.html); !slices.Equal(got, c.want) {
			t.Errorf("%s: deadControls = %q, want %q", c.name, got, c.want)
		}
	}
}

// checkBuiltPages reads every page weft build wrote for the app and fails
// for one that draws a control which needs the browser outside an island,
// or that has no main landmark, or more than one.
func checkBuiltPages(t *testing.T, app string) {
	t.Helper()
	pages := filepath.Join(app, "web", "dist", "pages")
	checked := 0
	err := filepath.WalkDir(pages, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "index.html" {
			return err
		}
		checked++
		html := readFile(t, path)
		rel, _ := filepath.Rel(pages, path)
		if dead := deadControls(html); len(dead) > 0 {
			t.Errorf("%s draws %s outside every island, where pressing it does nothing; draw what holds it as an <Island>", filepath.ToSlash(rel), strings.Join(dead, ", "))
		}
		if mains := len(regexp.MustCompile(`<main[\s>]`).FindAllString(html, -1)); mains != 1 {
			t.Errorf("%s has %d main landmarks, want one", filepath.ToSlash(rel), mains)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatalf("no built page was found under %s", pages)
	}
}

// getWith is get with the session cookie.
func getWith(t *testing.T, url, cookie string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

// What a template's .env sets, its .env.sample sets too: .env is not
// committed, so a clone of the app starts from the sample, and must not come
// up as another app (the SaaS template's sign-up would be closed).
func TestTemplatesSampleSettings(t *testing.T) {
	inTempDir(t, "work")
	for _, tmpl := range appTemplates {
		dir := "my-" + tmpl.name
		if code, _, errs := create(t, dir, "--no-install", "--template", tmpl.name, "--owner", "link"); code != 0 {
			t.Fatalf("%s: exit %d: %s", tmpl.name, code, errs)
		}
		env, sample := envLines(readFile(t, filepath.Join(dir, ".env"))), envLines(readFile(t, filepath.Join(dir, ".env.sample")))
		for key, value := range env {
			switch key {
			case "AUTH_SECRET", "AUTH_OWNER_EMAIL", "AUTH_OWNER_PASSWORD":
				continue // each app's own
			}
			if got, ok := sample[key]; !ok || got != value {
				t.Errorf("%s: .env sets %s=%s and .env.sample has %q (there: %v)", tmpl.name, key, value, got, ok)
			}
		}
	}
}
