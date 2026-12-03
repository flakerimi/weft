package main

import (
	"encoding/json"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The landing page, /, as the build made it from pages/index.vue and the
// approved design's second pass (docs/design/site-2026-11-21-v2/): the night
// hero with one app drawn twice by the real components (a desktop and a
// phone), the bento of screens, the adaptive demo,
// the benchmark bars from bench/results/, and the agents section from the
// catalogue.

// benchResults is the parts of bench/results/<date>.json the page shows.
type benchResults struct {
	Date    string `json:"date"`
	Machine struct {
		Chip string `json:"chip"`
	} `json:"machine"`
	Targets []struct {
		ID    string `json:"id"`
		Label string `json:"label"`
		// Kind is own, gzip or packed; results from before 2026-11-25 have none.
		Kind string `json:"kind"`
		Load struct {
			RPS struct {
				Median float64 `json:"median"`
			} `json:"rps"`
		} `json:"load"`
		TTFB struct {
			MedianMS float64 `json:"median_ms"`
		} `json:"ttfb"`
	} `json:"targets"`
}

// newestBench is the results file with the latest date in its name.
func newestBench(t *testing.T) (string, benchResults) {
	t.Helper()
	files, err := filepath.Glob("../bench/results/*.json")
	if err != nil {
		t.Fatal(err)
	}
	dated := regexp.MustCompile(`/\d{4}-\d{2}-\d{2}\.json$`)
	var names []string
	for _, f := range files {
		if dated.MatchString(filepath.ToSlash(f)) {
			names = append(names, f)
		}
	}
	if len(names) == 0 {
		t.Fatal("bench/results has no results named <date>.json")
	}
	sort.Strings(names)
	b, err := os.ReadFile(names[len(names)-1])
	if err != nil {
		t.Fatal(err)
	}
	var r benchResults
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return names[len(names)-1], r
}

// thousands writes 124503 as 124,503.
func thousands(n float64) string {
	s := strconv.FormatInt(int64(n+0.5), 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

var (
	tag        = regexp.MustCompile(`<[^>]+>`)
	landingH2  = regexp.MustCompile(`<h2 id="[a-z]+-title">(.*?)</h2>`)
	islandTags = regexp.MustCompile(`<weft-island data-id="([^"]+)" data-when="([^"]+)"`)
)

// text is what an HTML fragment reads as: no tags, no hydration markers, entities decoded.
func text(fragment string) string {
	return html.UnescapeString(tag.ReplaceAllString(htmlComment.ReplaceAllString(fragment, ""), ""))
}

func landing(t *testing.T) (fs.FS, string) {
	t.Helper()
	d := dist(t)
	var r builtRoutes
	readJSON(t, d, "routes.json", &r)
	for _, p := range r.Pages {
		if p.Path == "/" {
			b, err := fs.ReadFile(d, p.HTML)
			if err != nil {
				t.Fatal(err)
			}
			return d, string(b)
		}
	}
	t.Fatal("routes.json has no page at /")
	return nil, ""
}

// The sections in the design's order, the hero's copy, and the islands: the
// copy button when idle and the adaptive demo when it comes into view.
func TestLandingPage(t *testing.T) {
	_, page := landing(t)
	var got []string
	for _, m := range landingH2.FindAllStringSubmatch(page, -1) {
		got = append(got, text(m[1]))
	}
	want := []string{
		"One system, two halves.",
		"Screens you’d ship, made from the parts on this site.",
		"Write a component once. It adapts.",
		"One binary, nothing left to do per request.",
		"Made to be built with an agent.",
		"Start with one command.",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("the sections are %q, want %q", got, want)
	}
	h1 := element(page, "<h1")
	if text(h1) != "One component tree, every screen." {
		t.Errorf("the h1 is %q", text(h1))
	}
	// The header's wordmark is the owner's file, drawn as a mask; the hero's thread is CSS.
	if !strings.Contains(page, `<span class="landing-thread" aria-hidden="true">`) {
		t.Error("the hero has no thread")
	}
	if !strings.Contains(page, "url(/weft.svg)") {
		t.Error("the wordmark is not drawn from /weft.svg")
	}
	if !strings.Contains(element(page, `class="landing-top"`), `data-weft-scheme="dark"`) {
		t.Error("the header is not drawn light on the night hero")
	}
	if !strings.Contains(text(element(page, `class="landing-install"`)), "curl -fsSL https://weft.base.al/install | sh") {
		t.Error("the hero has no install command")
	}
	var islands []string
	for _, m := range islandTags.FindAllStringSubmatch(page, -1) {
		islands = append(islands, m[1]+"@"+m[2])
	}
	if strings.Join(islands, " ") != "CopyCommand@idle CopyCommand@idle AdaptiveDemo@visible CopyCommand@idle" {
		t.Errorf("the islands are %v, want the copy buttons when idle and the adaptive demo when visible", islands)
	}
	// A keyboard reaches the content first; nothing comes from another site.
	if !strings.Contains(page, `<a class="site-skip" href="#main">`) || !regexp.MustCompile(`<main [^>]*id="main"`).MatchString(page) {
		t.Error("no skip link to the main content")
	}
	// The footer's two links (the repository and Basecode LLC's site) are the only ones out.
	offSite := strings.NewReplacer(`href="https://github.com/flakerimi/weft"`, "", `href="https://basecode.llc"`, "").Replace(page)
	if regexp.MustCompile(`(?i)(src|href)="https?:|url\(https?:`).MatchString(offSite) {
		t.Error("the landing page links or loads something on another site")
	}
}

// agentPrompt is AGENT_PROMPT as site-src/agents/index-md.ts exports it, with
// SITE (agents/llms.ts) in its place: the prompt the hero offers.
func agentPrompt(t *testing.T) string {
	t.Helper()
	read := func(file string, re *regexp.Regexp) string {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		m := re.FindSubmatch(b)
		if m == nil {
			t.Fatalf("%s has no line matching %s; the landing tests read the prompt from it", file, re)
		}
		return string(m[1])
	}
	prompt := read("agents/index-md.ts", regexp.MustCompile("(?m)^export const AGENT_PROMPT = `([^`]*)`$"))
	site := read("agents/llms.ts", regexp.MustCompile(`(?m)^export const SITE = '([^']*)'$`))
	return strings.ReplaceAll(prompt, "${SITE}", site)
}

// The hero's first action is a prompt to hand a coding agent: a label, the
// whole prompt in the HTML (selectable without JavaScript), and a copy
// button after it, named for what it copies (it reads Copy, as the install
// command's does; its name is Copy prompt); then, below, the install
// command, labelled as the way by hand.
func TestLandingAgentPrompt(t *testing.T) {
	want := agentPrompt(t)
	if !strings.HasPrefix(want, "Read https://weft.base.al/index.md ") || !strings.HasSuffix(want, "Then build: ") {
		t.Fatalf("the prompt is %q", want)
	}
	_, page := landing(t)
	hero := element(page, `class="landing-hero"`)
	copyText := text(element(hero, `class="landing-hero__copy"`))
	if n := strings.Count(text(page), want); n != 1 {
		t.Errorf("the page has the whole prompt %d times, want once", n)
	}
	if n := strings.Count(page, "weft.base.al/index.md and follow it"); n != 1 {
		t.Errorf("the page's HTML carries the prompt %d times, want once (the copy button reads it from the page)", n)
	}
	prompt := element(hero, `id="agent-prompt"`)
	if text(prompt) != want {
		t.Errorf("the hero's prompt reads %q, want %q", text(prompt), want)
	}
	at, install := strings.Index(copyText, want), strings.Index(copyText, "curl -fsSL https://weft.base.al/install | sh")
	if at == -1 || install == -1 || at > install {
		t.Errorf("the prompt (at %d) does not come before the install command (at %d) in the hero's copy", at, install)
	}
	for _, label := range []string{"Give this to your agent", "or install it yourself"} {
		if !strings.Contains(copyText, label) {
			t.Errorf("the hero has no label %q", label)
		}
	}
	if strings.Index(copyText, "Give this to your agent") > at || strings.Index(copyText, "or install it yourself") < at {
		t.Error("the labels are not the prompt's before it and the install command's after it")
	}
	// The copy button comes after the prompt and copies it by its id, and its name says what it copies.
	after := hero[strings.Index(hero, `id="agent-prompt"`):]
	island := element(after, `<weft-island data-id="CopyCommand"`)
	if island == "" || strings.Index(after, `<weft-island data-id="CopyCommand"`) > strings.Index(after, `class="landing-install"`) {
		t.Fatal("no copy button between the prompt and the install command")
	}
	if !strings.Contains(island, `aria-controls="agent-prompt"`) {
		t.Error("the prompt's copy button does not copy the element with id agent-prompt")
	}
	// Its name says what it copies, and holds the word it shows (Copy).
	button := element(island, "<button")
	if !strings.Contains(button, `aria-label="Copy prompt"`) || strings.TrimSpace(text(button)) != "Copy" {
		t.Errorf("the prompt's copy button is not named Copy prompt and labelled Copy: %.300s", button)
	}
}

// The page's one automatic motion is the hero thread pulling across, and
// it stays still when motion is reduced.
func TestLandingMotion(t *testing.T) {
	css, err := os.ReadFile("styles/landing.css")
	if err != nil {
		t.Fatal(err)
	}
	s := string(css)
	if n := strings.Count(s, "@keyframes"); n != 1 {
		t.Errorf("landing.css has %d @keyframes, want 1 (the thread)", n)
	}
	if n := len(regexp.MustCompile(`\banimation(-name)?\s*:`).FindAllString(s, -1)); n != 2 {
		t.Errorf("landing.css sets animation %d times, want 2 (the thread, and none when motion is reduced)", n)
	}
	reduced := regexp.MustCompile(`(?s)@media \(prefers-reduced-motion: reduce\) \{\s*\.landing-thread \{ animation: none;`)
	if !reduced.MatchString(s) {
		t.Error("the thread still moves when motion is reduced")
	}
	_, page := landing(t)
	if !strings.Contains(page, "prefers-reduced-motion:reduce") && !strings.Contains(page, "prefers-reduced-motion: reduce") {
		t.Error("the page's CSS does not stop the thread when motion is reduced")
	}
}

// Without JavaScript the demo reads: the code, then both forms drawn by the
// server as labelled, inert previews (the real DatePicker and Calendar, in
// pointer and touch), and a note in the island's place.
func TestLandingWithoutJavaScript(t *testing.T) {
	_, page := landing(t)
	source, err := os.ReadFile("components/landing/VisitDay.vue")
	if err != nil {
		t.Fatal(err)
	}
	code := element(page, `class="landing-code landing-code--source"`)
	if strings.TrimSpace(text(element(code, "<pre"))) != strings.TrimSpace(string(source)) {
		t.Error("the demo's code is not components/landing/VisitDay.vue as it is")
	}
	for _, p := range []struct{ marker, title, input, calendar string }{
		{`class="landing-frame landing-frame--pointer"`, "Mouse and keyboard", "pointer", `data-form="field"`},
		{`class="landing-frame landing-frame--touch"`, "Touch", "touch", `data-form="button"`},
	} {
		frame := element(page, p.marker)
		if frame == "" {
			t.Errorf("no %s preview", p.input)
			continue
		}
		if !strings.Contains(text(element(frame, "<figcaption")), p.title) || !strings.Contains(text(element(frame, "<figcaption")), "Preview") {
			t.Errorf("the %s preview is not labelled %q, a preview", p.input, p.title)
		}
		preview := element(frame, `class="landing-preview"`)
		if !regexp.MustCompile(`^<div class="landing-preview" inert`).MatchString(preview) {
			t.Errorf("the %s preview is not inert", p.input)
		}
		if !strings.Contains(preview, `data-weft-input="`+p.input+`"`) || !strings.Contains(preview, p.calendar) || !strings.Contains(preview, "weft-calendar") {
			t.Errorf("the %s preview is not the DatePicker and its calendar drawn for %s", p.input, p.input)
		}
	}
	demo := element(page, `data-id="AdaptiveDemo"`)
	if !strings.Contains(text(demo), "JavaScript") {
		t.Error("before it starts, the demo's island does not say what it needs")
	}
	if strings.Contains(demo, "weft-date-picker") || strings.Contains(demo, "weft-toggle-group") {
		t.Error("the demo's island draws controls that cannot work before it starts")
	}
}

// The bars are the newest results file's, never typed into the page.
func TestLandingBenchmark(t *testing.T) {
	file, r := newestBench(t)
	_, page := landing(t)
	bench := element(page, `class="landing-bench"`)
	if bench == "" {
		t.Fatal("no benchmark bars")
	}
	// A bar for each site behind the server it ships with; the benchmark's
	// plain Go servers are not bars, and the note gives the range of the
	// pre-compressed one.
	shown, packedMin, packedMax := 0, 0.0, 0.0
	for _, target := range r.Targets {
		switch target.Kind {
		case "", "own":
			shown++
		case "packed":
			if n := target.Load.RPS.Median; packedMin == 0 || n < packedMin {
				packedMin = n
			}
			packedMax = max(packedMax, target.Load.RPS.Median)
		}
	}
	if rows := strings.Count(bench, `role="row"`); rows != shown {
		t.Errorf("%d bars for %d sites behind their own servers in %s", rows, shown, file)
	}
	for _, target := range r.Targets {
		if target.Kind != "" && target.Kind != "own" {
			if strings.Contains(text(bench), thousands(target.Load.RPS.Median)) {
				t.Errorf("%s: a plain Go server has a bar", target.ID)
			}
			continue
		}
		n := thousands(target.Load.RPS.Median)
		if !strings.Contains(text(bench), n) {
			t.Errorf("%s: no bar reads %s requests per second", target.ID, n)
		}
		if !strings.Contains(text(bench), target.Label) {
			t.Errorf("%s: no bar is labelled %q", target.ID, target.Label)
		}
		if target.ID == "weft" {
			ttfb := strconv.FormatFloat(target.TTFB.MedianMS, 'f', 2, 64) + " ms"
			if !strings.Contains(text(page), ttfb+" to first byte") {
				t.Errorf("the facts do not say %s to first byte", ttfb)
			}
		}
	}
	note := text(element(page, `class="landing-bench-note"`))
	musts := []string{r.Machine.Chip, "The gap is the server", "less JavaScript"}
	if packedMax > 0 {
		musts = append(musts, thousands(packedMin)+" to "+thousands(packedMax))
	}
	for _, must := range musts {
		if !strings.Contains(note, must) {
			t.Errorf("the note under the bars does not say %q", must)
		}
	}
	// Typed into no source file of the page.
	for _, f := range []string{"pages/index.vue", "landing/model.ts", "styles/landing.css"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, target := range r.Targets {
			for _, n := range []string{thousands(target.Load.RPS.Median), strconv.Itoa(int(target.Load.RPS.Median))} {
				if strings.Contains(string(b), n) {
					t.Errorf("%s has %s typed in; read it from bench/results", f, n)
				}
			}
		}
	}
}

// The agents section shows the DatePicker's catalogue entry, line for line,
// and links the skills, /index.md and /llms.txt.
func TestLandingAgents(t *testing.T) {
	_, _, plain := readCatalog(t)
	var entry map[string]any
	for _, c := range plain {
		if m := c.(map[string]any); m["name"] == "DatePicker" {
			entry = m
		}
	}
	if entry == nil {
		t.Fatal("the catalogue has no DatePicker")
	}
	_, page := landing(t)
	agents := element(page, `id="agents"`)
	code := text(element(agents, "<pre"))
	for _, key := range []string{"name", "purpose"} {
		want, _ := json.Marshal(entry[key])
		if !strings.Contains(code, `"`+key+`": `+string(want)) {
			t.Errorf("the agents section does not show the DatePicker's %s as the catalogue has it", key)
		}
	}
	input, _ := json.Marshal(entry["adapts"].(map[string]any)["input"])
	unescaped := strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(string(input))
	if !strings.Contains(code, `"input": `+unescaped) {
		t.Error("the agents section does not show how the DatePicker adapts to input, as the catalogue has it")
	}
	for _, href := range []string{`href="/skills"`, `href="/index.md"`, `href="/llms.txt"`, `href="/components/date-picker.json"`, `href="/catalog.json"`} {
		if !strings.Contains(agents, href) {
			t.Errorf("the agents section has no link %s", href)
		}
	}
}

// The landing page's budgets, brotli, all bytes. First view at most 23 KB:
// what a browser fetches before an idle island starts, which is the HTML
// with its CSS inlined, any stylesheet it links, the loader (boot-*.js) and
// every module the page or its Early Hints preload (fonts are cached and
// preloaded, so not counted). Neither island starts on load, so nothing of
// the runtime is in it. Then the runtime (client-*.js, Vue and the
// hydration, fetched once when the copy button starts at idle) and each
// island's chunk with the chunks it imports: with the first view, what the
// page loads before anyone touches it. Then what the islands load on
// demand: the date picker's popover and calendar, fetched when the pointer
// or focus first comes to it.
//
// The second design pass (docs/design/site-2026-11-21-v2) ruled the first
// view up from 12 KB to 22 KB and the landing page's total, runtime
// included, to 82 KB: the hero draws one app twice (a desktop and a phone)
// and the bento five screens, all with the real components, as HTML and CSS
// from the server, so the first view grows by their markup and their
// components' CSS, and nothing else does. The total is what a visitor loads
// without touching anything: the first view, the runtime and the islands.
// What the islands load on demand (the date picker's popover and calendar,
// when the pointer or focus first comes to it) keeps the limit the polish
// pass set, which moved them to a chunk of their own: 15,172 B then, plus
// 10 %; and the demo's island likewise 14,790 B plus 10 %. (Counting the
// chunks loaded on demand as well, as the 75 KB limit of the final fix wave
// did, could not hold both rulings: the islands and those chunks alone are
// about 63.6 KB, leaving 20.3 KB, not 22, for the first view.) Islands load
// only what they need: the copy button's chunk imports nothing of the
// demo's, and the demo loads when it comes into view.
//
// The pictures on the page (the weave in the hero and the loom at the close,
// from docs/design/hero-2026-11-23/) are counted like the fonts, apart from the
// first view, each with a limit of its own: the ruling of 2026-11-23 holds
// every served variant of a picture, AVIF or WebP at any width, to 60 KB.
// The markup and CSS that show a picture are part of the first view. The
// owner's ruling of 2026-11-24 moved the first view from 22 KB to 23 KB for
// the closing section with the loom, below the fold, which adds markup and
// CSS and no script. The owner's decision of 2026-11-28 raised it from
// 23,552 B to 24,800 B for the Theme menu in the header (its pre-paint
// script, its button and its empty popover), keeping the approved hero (five
// devices on the desktop) and its copy: the page drew 23,760 B with the menu,
// leaving about 1 KB of room.
const (
	landingImageLimit     = 60 * 1024
	landingFirstViewLimit = 24800
	landingTotalLimit     = 82 * 1024
	landingDemoLimit      = 16269 // 14,790 B plus 10 %
	landingOnDemandLimit  = 16689 // 15,172 B plus 10 %
)

func TestLandingBudgets(t *testing.T) {
	d := dist(t)
	var m builtFiles
	var r builtRoutes
	readJSON(t, d, "manifest.json", &m)
	readJSON(t, d, "routes.json", &r)
	for _, p := range r.Pages {
		if p.Path != "/" {
			continue
		}
		b, err := fs.ReadFile(d, p.HTML)
		if err != nil {
			t.Fatal(err)
		}
		page := string(b)
		first := firstView(t, d, m, p.Path, p.HTML, page)
		runtime := pageRuntime(t, d, page)
		if runtime == "" {
			t.Fatal("the landing page loads no runtime")
		}
		later := map[string]bool{}
		staticImports(t, d, runtime, later)
		for _, key := range islandChunks(t, d, runtime, p.Islands) {
			later[key] = true
		}
		// What first view already fetched is not fetched again.
		seen := map[string]bool{}
		staticImports(t, d, moduleScript.FindStringSubmatch(page)[1], seen)
		rest := 0
		for key := range later {
			if !seen[key] {
				rest += brotliSize(t, d, m, key)
			}
		}
		// What the islands load on demand, and what that imports, not fetched before.
		onDemand := 0
		for key := range dynamicImports(t, d, keys(later)) {
			if !later[key] && !seen[key] {
				onDemand += brotliSize(t, d, m, key)
			}
		}
		copyChunks := 0
		for _, key := range islandChunks(t, d, runtime, []string{"CopyCommand"}) {
			copyChunks += brotliSize(t, d, m, key)
		}
		demo := 0
		for _, key := range islandChunks(t, d, runtime, []string{"AdaptiveDemo"}) {
			demo += brotliSize(t, d, m, key)
		}
		t.Logf("landing, brotli: first view %d B; then the runtime and islands %d B (copy button %d B, demo %d B, runtime %d B); total %d B; then on demand %d B (%d B with it)",
			first, rest, copyChunks, demo, brotliSize(t, d, m, runtime), first+rest, onDemand, first+rest+onDemand)
		if first > landingFirstViewLimit {
			t.Errorf("the landing page's first view is %d B brotli, over %d B", first, landingFirstViewLimit)
		}
		if first+rest > landingTotalLimit {
			t.Errorf("the landing page with its runtime and islands is %d B brotli, over %d B", first+rest, landingTotalLimit)
		}
		if onDemand > landingOnDemandLimit {
			t.Errorf("the landing page's islands load %d B brotli on demand, over %d B", onDemand, landingOnDemandLimit)
		}
		if demo > landingDemoLimit {
			t.Errorf("the adaptive demo's island starts with %d B brotli, over %d B; what it draws only when open belongs in a chunk it loads on demand", demo, landingDemoLimit)
		}
		if onDemand == 0 {
			t.Error("the islands load nothing on demand; the date picker's popover and calendar are in the demo's chunks")
		}
		if copyChunks > 2*1024 {
			t.Errorf("the copy button loads %d B brotli; it imports more than it needs", copyChunks)
		}
		if pre := modulePreload.FindAllStringSubmatch(page, -1); len(pre) != 0 {
			t.Errorf("the landing page preloads %v; no island starts on load, so nothing is preloaded", pre)
		}
		if n := len(moduleScript.FindAllString(page, -1)); n != 1 {
			t.Errorf("the landing page has %d module scripts, want 1", n)
		}
		// The demo's Vue features stay out of the runtime the docs and skills
		// load for their copy buttons (package.json gives those sections their own).
		checked := 0
		for _, q := range r.Pages {
			if (strings.HasPrefix(q.Path, "/docs") || strings.HasPrefix(q.Path, "/skills")) && len(q.Islands) > 0 {
				checked++
				b, err := fs.ReadFile(d, q.HTML)
				if err != nil {
					t.Fatal(err)
				}
				if pageRuntime(t, d, string(b)) == runtime {
					t.Errorf("%s loads the landing page's runtime %s", q.Path, runtime)
				}
			}
		}
		if checked == 0 {
			t.Error("no /docs or /skills page with islands was checked for runtime isolation")
		}
		return
	}
	t.Fatal("routes.json has no page at /")
}

var dynamicImport = regexp.MustCompile("import\\(\\s*[`\"']\\./([\\w.-]+\\.js)[`\"']")

// dynamicImports is every chunk the given chunks import on demand
// (`import("./x.js")`), with what those import, statically or on demand,
// the runtime and the loader aside.
func dynamicImports(t *testing.T, d fs.FS, from []string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	var walk func(key string)
	walk = func(key string) {
		b, err := fs.ReadFile(d, strings.TrimPrefix(key, "/"))
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range dynamicImport.FindAllStringSubmatch(string(b), -1) {
			lazy := "/assets/" + imp[1]
			if out[lazy] || strings.HasPrefix(lazy, "/assets/client-") || strings.HasPrefix(lazy, "/assets/boot-") {
				continue
			}
			static := map[string]bool{}
			staticImports(t, d, lazy, static)
			for k := range static {
				if !strings.HasPrefix(k, "/assets/client-") && !strings.HasPrefix(k, "/assets/boot-") && !out[k] {
					out[k] = true
					walk(k)
				}
			}
		}
	}
	for _, key := range from {
		if !strings.HasPrefix(key, "/assets/client-") && !strings.HasPrefix(key, "/assets/boot-") {
			walk(key)
		}
	}
	return out
}

func keys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// The hero draws one app, Northline's device list, twice with the real
// components, each frame drawn by the server and inert, with no script and
// no prefetch: a desktop (pointer) with its sidebar, breadcrumb, actions,
// three stat cards, a table with badges and a menu drawn open; and a phone
// (touch) where the same table is its cards and the same menu a bottom
// sheet over its backdrop. A screen reader is told what the picture shows.
func TestLandingHeroFrames(t *testing.T) {
	_, page := landing(t)
	hero := element(page, `class="landing-hero"`)
	if hero == "" {
		t.Fatal("no hero")
	}
	for _, f := range []struct {
		marker, input string
		must          []string
	}{
		{`class="hero-frame hero-frame--desk"`, "pointer", []string{`class="weft-nav`, `class="weft-breadcrumb`, `data-layout="table"`, `class="weft-badge`, `role="menu"`, `data-form="floating"`, "Northline", "Prishtina"}},
		{`class="hero-frame hero-frame--phone"`, "touch", []string{`data-layout="cards"`, `class="weft-badge`, `role="menu"`, `data-form="sheet"`, "weft-overlay-backdrop"}},
	} {
		frame := element(hero, f.marker)
		if frame == "" {
			t.Errorf("the hero has no %s frame", f.input)
			continue
		}
		if start := frame[:strings.Index(frame, ">")]; !regexp.MustCompile(`\sinert[\s>=]|\sinert$`).MatchString(start) || !strings.Contains(start, "data-weft-no-prefetch") {
			t.Errorf("the %s frame is not inert and kept from prefetching", f.input)
		}
		if !strings.Contains(frame, `data-weft-input="`+f.input+`"`) {
			t.Errorf("the %s frame is not drawn for %s", f.input, f.input)
		}
		for _, m := range f.must {
			if !strings.Contains(frame, m) {
				t.Errorf("the %s frame has no %s", f.input, m)
			}
		}
		if strings.Contains(frame, "<script") || strings.Contains(frame, "<weft-island") {
			t.Errorf("the %s frame carries a script or an island", f.input)
		}
	}
	if n := strings.Count(element(hero, `class="hero-frame hero-frame--desk"`), `class="weft-stat-card"`); n != 3 {
		t.Errorf("the desktop frame has %d stat cards, want 3", n)
	}
	if text(element(hero, `class="landing-frames-note`)) == "" {
		t.Error("the frames say nothing to a screen reader")
	}
}

// "Screens you'd ship": five scenes on tiles, each drawn by the server from
// the real components, inert, with a caption that names the scene and links
// each component it uses to its page.
func TestLandingScreens(t *testing.T) {
	_, page := landing(t)
	screens := element(page, `id="screens"`)
	if screens == "" {
		t.Fatal("no screens section")
	}
	for _, s := range []struct {
		scene      string
		components []string
		must       string
	}{
		{"Settings", []string{"Form", "FormField", "Input", "Select", "RadioGroup", "Switch", "Button"}, `class="weft-switch`},
		{"Search anything", []string{"CommandPalette", "Kbd"}, "<mark>"},
		{"Maintenance window", []string{"DateRangePicker", "Calendar", "Popover"}, `data-in-place="bottom-start"`},
		{"Activity", []string{"Timeline", "Avatar"}, `<span class="weft-avatar__initials" aria-hidden="true">!</span>`},
		{"Restore", []string{"FileUpload", "Stack", "Icon", "Progress", "Toast", "Button"}, `class="weft-toast`},
	} {
		at := strings.Index(screens, `<strong>`+s.scene+`</strong>`)
		if at == -1 {
			t.Errorf("no tile is captioned %q", s.scene)
			continue
		}
		tile := screens[strings.LastIndex(screens[:at], `<figure class="landing-tile`):]
		tile = element(tile, `<figure`)
		picture := element(tile, `class="landing-tile__stage"`)
		if start := picture[:strings.Index(picture, ">")]; !regexp.MustCompile(`\sinert[\s>=]|\sinert$`).MatchString(start) || !strings.Contains(start, "data-weft-no-prefetch") {
			t.Errorf("%s: the picture is not inert and kept from prefetching", s.scene)
		}
		if !strings.Contains(picture, s.must) {
			t.Errorf("%s: the picture has no %s", s.scene, s.must)
		}
		// Drawn by the components alone: no part of it is the site's own markup.
		if own := regexp.MustCompile(`class="scene-[a-z]+__[a-z-]+"`).FindString(picture); own != "" {
			t.Errorf("%s: part of the picture is drawn by the site (%s), not by a component", s.scene, own)
		}
		caption := element(tile, `<figcaption`)
		for _, name := range s.components {
			if !strings.Contains(caption, `href="/weft/components/`+slugOf(name)+`"`) {
				t.Errorf("%s: the caption does not link %s to /weft/components/%s", s.scene, name, slugOf(name))
			}
		}
	}
}

// pixelSize is an AVIF's or a WebP's width and height, read from its header
// (the AVIF's ispe property; the WebP's VP8, VP8L or VP8X chunk), or 0, 0.
func pixelSize(b []byte) (int, int) {
	le := func(p []byte) int {
		n := 0
		for i := len(p) - 1; i >= 0; i-- {
			n = n<<8 | int(p[i])
		}
		return n
	}
	if len(b) > 30 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		switch string(b[12:16]) {
		case "VP8 ":
			return le(b[26:28]) & 0x3fff, le(b[28:30]) & 0x3fff
		case "VP8L":
			bits := le(b[21:25])
			return bits&0x3fff + 1, (bits>>14)&0x3fff + 1
		case "VP8X":
			return le(b[24:27]) + 1, le(b[27:30]) + 1
		}
		return 0, 0
	}
	if at := strings.Index(string(b), "ispe"); at >= 0 && at+16 <= len(b) {
		be := func(p []byte) int { return int(p[0])<<24 | int(p[1])<<16 | int(p[2])<<8 | int(p[3]) }
		return be(b[at+8 : at+12]), be(b[at+12 : at+16])
	}
	return 0, 0
}

// servedImage is one picture file of the build: its manifest entry and bytes.
type servedImage struct {
	Type      string `json:"type"`
	Immutable bool   `json:"immutable"`
}

func servedImages(t *testing.T) (fs.FS, map[string]servedImage) {
	t.Helper()
	d := dist(t)
	var m struct {
		Files map[string]servedImage `json:"files"`
	}
	readJSON(t, d, "manifest.json", &m)
	return d, m.Files
}

var pictureFile = regexp.MustCompile(`^/(?:assets/)?(weave|loom)-(\d+)(?:-[0-9a-f]{8})?\.(avif|webp)$`)

// Every picture the landing page shows, each variant at most 60 KB (the
// limit is its own, apart from the first view), and as wide as its name says.
func TestLandingImageSizes(t *testing.T) {
	d, files := servedImages(t)
	n := 0
	for key := range files {
		m := pictureFile.FindStringSubmatch(key)
		if m == nil {
			continue
		}
		n++
		b, err := fs.ReadFile(d, strings.TrimPrefix(key, "/"))
		if err != nil {
			t.Fatal(err)
		}
		if len(b) > landingImageLimit {
			t.Errorf("%s is %d B, over the pictures' limit of %d B; encode it smaller (docs/design/hero-2026-11-23/README.md has the commands)", key, len(b), landingImageLimit)
		}
		w, h := pixelSize(b)
		if strconv.Itoa(w) != m[2] || w != h {
			t.Errorf("%s is %d × %d px, not the %s px square its name says", key, w, h, m[2])
		}
	}
	if n == 0 {
		t.Fatal("the build has no picture of the weave or the loom")
	}
}

// The hero's weave is decoration drawn by the CSS: an image-set of AVIF then
// WebP at two widths, files named by their bytes and cached for good, nothing
// a screen reader is given, and nothing preloaded (the headline paints first).
func TestLandingWeave(t *testing.T) {
	d, files := servedImages(t)
	var m builtFiles
	readJSON(t, d, "manifest.json", &m)
	_, page := landing(t)
	sets := regexp.MustCompile(`image-set\(([^;}]*weave[^;}]*)\)`).FindAllStringSubmatch(page, -1)
	if len(sets) == 0 {
		t.Fatal("the landing page's CSS draws no weave with image-set()")
	}
	widths := map[string]bool{}
	ref := regexp.MustCompile(`(/assets/weave-(\d+)-[0-9a-f]{8}\.(avif|webp))"?\)?\s*(?:[\d.]+x\s*)?type\("image/(avif|webp)"\)`)
	for _, set := range sets {
		refs := ref.FindAllStringSubmatch(set[1], -1)
		if len(refs) < 2 || refs[0][3] != "avif" || refs[len(refs)-1][3] != "webp" {
			t.Errorf("an image-set of the weave does not offer AVIF first and WebP after: %.200s", set[1])
		}
		for _, r := range refs {
			if r[3] != r[4] {
				t.Errorf("%s is given the type image/%s", r[1], r[4])
			}
			widths[r[2]] = true
			f, ok := files[r[1]]
			if !ok {
				t.Errorf("the CSS names %s, which the build did not write", r[1])
				continue
			}
			if f.Type != "image/"+r[3] || !f.Immutable {
				t.Errorf("%s is served as %q, immutable %v; want image/%s, cached for good", r[1], f.Type, f.Immutable, r[3])
			}
		}
	}
	if len(widths) != 2 {
		t.Errorf("the weave is offered at widths %v, want two", keys(widths))
	}
	// Drawn only where a mask can fade it into the band: elsewhere the band is plain.
	if !regexp.MustCompile(`@supports \([^{]*mask-image:none[^{]*\)\{\.landing-hero__ground:after\{content:""\}\}`).MatchString(page) ||
		regexp.MustCompile(`\.landing-hero__ground:after\{[^}]*content:""[^}]*background`).MatchString(page) {
		t.Error("the weave is drawn without testing for a mask; a browser without one would show it as a hard square over the copy")
	}
	if strings.Contains(element(page, `class="landing-hero"`), "<img") {
		t.Error("the hero has an <img>; the weave is decoration, drawn by the CSS")
	}
	if regexp.MustCompile(`<link rel="preload"[^>]*weave`).MatchString(page) || strings.Contains(strings.Join(m.Hints["/"], " "), "weave") {
		t.Error("the landing page preloads the weave; the headline paints first")
	}
}

// The page ends where it began: the install command again, beside the
// owner's loom (docs/design/hero-2026-11-23/loom-source.png) on a dark tile.
// The loom is decoration below the fold: an <img> with an empty alt, its
// size given, loaded lazily, AVIF first and WebP for the rest, at 1× and 2×.
// It is on the landing page and no other.
func TestLandingLoom(t *testing.T) {
	d, files := servedImages(t)
	_, page := landing(t)
	end := element(page, `id="start"`)
	if end == "" {
		t.Fatal("the landing page has no closing section, id=start")
	}
	if !strings.Contains(text(element(end, `class="landing-install"`)), "curl -fsSL https://weft.base.al/install | sh") {
		t.Error("the closing section has no install command")
	}
	picture := element(end, "<picture")
	want := regexp.MustCompile(`^<picture[^>]*><source srcset="/loom-480\.avif, /loom-960\.avif 2x" type="image/avif"><img src="/loom-480\.webp" srcset="/loom-960\.webp 2x" width="480" height="480" alt="" loading="lazy" decoding="async"[^>]*></picture>$`)
	if !want.MatchString(picture) {
		t.Errorf("the closing section's loom is not a lazy, decorative picture of AVIF then WebP at 480 and 960 px: %.400s", picture)
	}
	for _, f := range []string{"/loom-480.avif", "/loom-960.avif", "/loom-480.webp", "/loom-960.webp"} {
		typ := "image/" + f[strings.LastIndex(f, ".")+1:]
		if files[f].Type != typ {
			t.Errorf("%s is served as %q, want %s", f, files[f].Type, typ)
		}
	}
	var r builtRoutes
	readJSON(t, d, "routes.json", &r)
	pages := []string{*r.NotFound}
	for _, p := range r.Pages {
		if p.Path != "/" {
			pages = append(pages, p.HTML)
		}
	}
	for _, p := range pages {
		b, err := fs.ReadFile(d, p)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "loom-") {
			t.Errorf("%s shows the loom; it is the landing page's alone", p)
		}
	}
}
