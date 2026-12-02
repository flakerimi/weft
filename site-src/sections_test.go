package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// The site names its two halves, and each has a landing: /weft, the
// frontend, and /warp, the backend. Each is the home page's hero with its
// own picture where the home page has the weave, in the same place and under
// the same fade, so only the picture's files differ in the CSS; each says
// which half it is and leads to the other; and the header, on every page of
// the site, lists Weft, Warp, Docs and For agents, marking the one the page
// is in.
func TestSectionLandings(t *testing.T) {
	d, files := servedImages(t)
	var m builtFiles
	readJSON(t, d, "manifest.json", &m)
	_, home := landing(t)

	for _, c := range []struct {
		path, name, kicker, h1, other string
		links                         []string
	}{
		{"/weft", "weft", "Weft · the frontend", "The threads you see.", "/warp", []string{"/docs/guides/adaptive", "/docs/guides/themes", "/docs/guides/pages-and-islands", "/docs/guides/markdown", "/docs/guides/types-from-go", "/docs/guides/agents"}},
		{"/warp", "warp", "Warp · the backend", "The threads that hold.", "/weft", []string{"/docs/guides/routes", "/docs/guides/data", "/docs/guides/login", "/docs/guides/mail", "/docs/guides/files", "/docs/guides/live", "/docs/guides/middleware", "/docs/guides/types-from-go", "/docs/guides/go-serving", "/docs/guides/warp", "/docs/getting-started/first-go-handler"}},
	} {
		page := readPage(t, d, c.path)
		hero := element(page, `class="landing-hero landing-hero--`+c.name+`"`)
		if hero == "" {
			t.Fatalf("%s has no hero marked landing-hero--%s, which gives it its picture", c.path, c.name)
		}
		if got := text(element(hero, "<h1")); got != c.h1 {
			t.Errorf("%s: the heading is %q, want %q", c.path, got, c.h1)
		}
		if !strings.Contains(text(hero), c.kicker) {
			t.Errorf("%s does not say which half it is (%q) above its heading", c.path, c.kicker)
		}
		if !strings.Contains(hero, `href="`+c.other+`"`) {
			t.Errorf("%s's hero does not lead to the other half, %s", c.path, c.other)
		}
		if strings.Contains(hero, "<img") {
			t.Errorf("%s's hero has an <img>; its picture is decoration, drawn by the CSS", c.path)
		}
		for _, link := range c.links {
			if !strings.Contains(page, `href="`+link+`"`) {
				t.Errorf("%s does not link to %s", c.path, link)
			}
		}

		// The picture: its own files, as an image-set of AVIF then WebP at the
		// weave's two widths, set by background-image alone, so its box, its
		// size and its fade are the weave's own rules.
		sets := regexp.MustCompile(`\.landing-hero--`+c.name+` \.landing-hero__ground:after\{([^}]*)\}`).FindAllStringSubmatch(page, -1)
		if len(sets) != 2 {
			t.Fatalf("%s: %d rules give the hero its picture, want two (wide and narrow)", c.path, len(sets))
		}
		widths := map[string]bool{}
		ref := regexp.MustCompile(`(/assets/` + c.name + `-(\d+)-[0-9a-f]{8}\.(avif|webp))"?\)?\s*(?:[\d.]+x\s*)?type\("image/(avif|webp)"\)`)
		for _, set := range sets {
			// The build writes the prefixed form beside the standard one: both are background-image.
			for _, decl := range strings.Split(set[1], ";background-image:") {
				if decl = strings.TrimPrefix(decl, "background-image:"); !strings.HasPrefix(decl, "image-set(") && !strings.HasPrefix(decl, "-webkit-image-set(") || strings.Contains(decl, ";") {
					t.Errorf("%s: the picture's rule sets more than background-image, so it could sit elsewhere than the weave does: %.160s", c.path, set[1])
				}
			}
			refs := ref.FindAllStringSubmatch(set[1], -1)
			if len(refs) < 2 || refs[0][3] != "avif" || refs[len(refs)-1][3] != "webp" {
				t.Errorf("%s: an image-set does not offer AVIF first and WebP after: %.200s", c.path, set[1])
			}
			for _, r := range refs {
				widths[r[2]] = true
				f, ok := files[r[1]]
				if !ok {
					t.Errorf("%s: the CSS names %s, which the build did not write", c.path, r[1])
					continue
				}
				if f.Type != "image/"+r[3] || r[3] != r[4] || !f.Immutable {
					t.Errorf("%s is served as %q (given as image/%s), immutable %v", r[1], f.Type, r[4], f.Immutable)
				}
				b, err := fs.ReadFile(d, strings.TrimPrefix(r[1], "/"))
				if err != nil {
					t.Fatal(err)
				}
				if len(b) > landingImageLimit {
					t.Errorf("%s is %d B, over the pictures' limit of %d B", r[1], len(b), landingImageLimit)
				}
				if w, h := pixelSize(b); w != h || (w != 640 && w != 1024) {
					t.Errorf("%s is %d × %d px; the weave's sizes are 640 and 1024 px squares", r[1], w, h)
				}
			}
		}
		if !widths["640"] || !widths["1024"] || len(widths) != 2 {
			t.Errorf("%s: the picture is offered at widths %v, want 640 and 1024", c.path, keys(widths))
		}
		// The weave's own rules are on the page too: the box, the size and the mask the picture is drawn in.
		if !regexp.MustCompile(`\.landing-hero__ground:after\{[^}]*position:absolute[^}]*mask-image:`).MatchString(page) || !regexp.MustCompile(`@supports \([^{]*mask-image:none[^{]*\)\{\.landing-hero__ground:after\{content:""\}\}`).MatchString(page) {
			t.Errorf("%s does not carry the weave's rules, which place and fade its picture", c.path)
		}
		if strings.Contains(strings.Join(m.Hints[c.path], " "), c.name+"-") {
			t.Errorf("%s preloads its picture; the heading paints first", c.path)
		}

		// The header marks the half, as the page itself.
		nav := element(page, `class="site-nav"`)
		if !regexp.MustCompile(`<a[^>]*href="`+c.path+`"[^>]*aria-current="page"`).MatchString(nav) && !regexp.MustCompile(`<a[^>]*aria-current="page"[^>]*href="`+c.path+`"`).MatchString(nav) {
			t.Errorf("%s: the header does not mark it as the current page: %s", c.path, nav)
		}
	}

	// Every page's header has the four sections, in order; a page of the gallery is in Weft.
	order := regexp.MustCompile(`href="/weft"[\s\S]*href="/warp"[\s\S]*href="/docs"[\s\S]*href="/skills"`)
	if nav := element(home, `class="site-nav"`); !order.MatchString(nav) {
		t.Errorf("/: the header is not Weft, Warp, Docs, For agents: %s", nav)
	}
	for _, path := range []string{"/weft", "/warp", "/docs", "/weft/components", "/skills"} {
		nav := element(readPage(t, d, path), `class="site-nav"`)
		if !order.MatchString(nav) {
			t.Errorf("%s: the header is not Weft, Warp, Docs, For agents: %s", path, nav)
		}
	}
	if nav := element(readPage(t, d, "/weft/components"), `class="site-nav"`); !regexp.MustCompile(`<a[^>]*(href="/weft"[^>]*aria-current="true"|aria-current="true"[^>]*href="/weft")`).MatchString(nav) {
		t.Errorf("/weft/components: the header does not mark Weft, whose gallery it is: %s", nav)
	}

	// The home page says the two halves by name, what each is, and leads to each.
	halves := element(home, `id="halves"`)
	for _, want := range []string{"One system, two halves.", "Weft, the frontend", "Warp, the backend", `href="/weft"`, `href="/warp"`} {
		if !strings.Contains(halves, want) && !strings.Contains(text(halves), want) {
			t.Errorf("the home page's two halves do not have %q", want)
		}
	}
}

// Each landing of a half is light: HTML from the build, with no more script
// than the home page starts with, and a first view within the home page's.
func TestSectionLandingBudgets(t *testing.T) {
	d := dist(t)
	var m builtFiles
	var r builtRoutes
	readJSON(t, d, "manifest.json", &m)
	readJSON(t, d, "routes.json", &r)
	seen := 0
	for _, p := range r.Pages {
		if p.Path != "/weft" && p.Path != "/warp" {
			continue
		}
		seen++
		b, err := fs.ReadFile(d, p.HTML)
		if err != nil {
			t.Fatal(err)
		}
		first := firstView(t, d, m, p.Path, p.HTML, string(b))
		t.Logf("%s: first view %d B brotli", p.Path, first)
		if first > landingFirstViewLimit {
			t.Errorf("%s's first view is %d B brotli, over the landing page's %d B", p.Path, first, landingFirstViewLimit)
		}
	}
	if seen != 2 {
		t.Fatalf("the build has %d of /weft and /warp", seen)
	}
}

// The gallery moved under Weft, to /weft/components. Every address it had
// keeps answering: released weft binaries, the skills and other sites name
// them. A page's old address is sent on for good, query kept; the files an
// agent fetches (a component's JSON, the parity and sizes tables, the whole
// catalogue) stay where they were, since a tool may not follow a redirect.
func TestGalleryMovedUnderWeft(t *testing.T) {
	srv := httptest.NewServer(siteHandler(t, stagedReleases(t)))
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ask := func(method, path string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, nil)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}
	for path, want := range map[string]string{
		"/components":                   "/weft/components",
		"/components/":                  "/weft/components",
		"/components/date-picker":       "/weft/components/date-picker",
		"/components/date-picker/":      "/weft/components/date-picker",
		"/components/button?theme=lisa": "/weft/components/button?theme=lisa",
		"/components/no-such-component": "/weft/components/no-such-component",
	} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			res := ask(method, path)
			if res.StatusCode != http.StatusPermanentRedirect || res.Header.Get("Location") != want {
				t.Errorf("%s %s: %d to %q, want 308 to %s", method, path, res.StatusCode, res.Header.Get("Location"), want)
			}
		}
	}
	// Where they lead is there; a component that never was is the site's 404.
	for path, want := range map[string]int{"/weft/components": 200, "/weft/components/date-picker": 200, "/weft/components/no-such-component": 404} {
		if res := ask(http.MethodGet, path); res.StatusCode != want {
			t.Errorf("GET %s = %d, want %d", path, res.StatusCode, want)
		}
	}
	// The files stay, served and not sent on.
	for _, path := range []string{"/components/date-picker.json", "/components/parity.md", "/components/sizes.md", "/catalog.json"} {
		if res := ask(http.MethodGet, path); res.StatusCode != 200 {
			t.Errorf("GET %s = %d %s, want 200 where it always was", path, res.StatusCode, res.Header.Get("Location"))
		}
	}
	// Nothing else is taken for the gallery: a path that only begins like it, and a write.
	for _, path := range []string{"/componentsx", "/components/a/b", "/components/Date.Picker"} {
		if res := ask(http.MethodGet, path); res.StatusCode != 404 {
			t.Errorf("GET %s = %d %s, want 404", path, res.StatusCode, res.Header.Get("Location"))
		}
	}
	if res := ask(http.MethodPost, "/components"); res.StatusCode == http.StatusPermanentRedirect {
		t.Error("POST /components is sent on; only a read is")
	}
}
