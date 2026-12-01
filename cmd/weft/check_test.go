package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// What each tool prints becomes findings with the app's own names for files,
// with /, whatever the system's line ends.
func TestCheckReadsTheToolsOutput(t *testing.T) {
	app := filepath.Join(t.TempDir(), "myapp")
	lint := `[{"filePath":` + jsonString(filepath.Join(app, "web", "pages", "index.vue")) + `,"messages":[` +
		`{"ruleId":"weft/no-raw-control","severity":2,"message":"<button> is a raw control; use Weft's Button (weft catalog Button).","line":12,"column":5,"fatal":false},` +
		`{"ruleId":"weft/class-list","severity":1,"message":"9 classes on one element; use Weft's layout components (Stack, Grid, Section) or a class of your own.","line":3,"column":8,"fatal":false},` +
		`{"ruleId":null,"severity":2,"message":"Parsing error: Unexpected token","line":2,"column":6,"fatal":true}]},` +
		`{"filePath":` + jsonString(filepath.Join(app, "web", "answers.ts")) + `,"messages":[]}]`
	got, err := lintFindings(app, lint)
	if err != nil {
		t.Fatal(err)
	}
	want := []checkFinding{
		{"web/pages/index.vue", 12, 5, "weft/no-raw-control", "error", "<button> is a raw control; use Weft's Button (weft catalog Button)."},
		{"web/pages/index.vue", 3, 8, "weft/class-list", "warning", "9 classes on one element; use Weft's layout components (Stack, Grid, Section) or a class of your own."},
		{"web/pages/index.vue", 2, 6, "syntax", "error", "Parsing error: Unexpected token"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("lint findings\n got %+v\nwant %+v", got, want)
	}
	if _, err := lintFindings(app, "not json"); err == nil {
		t.Error("what is not a report was read as one")
	}

	tsc := "web/pages/index.vue(7,9): error TS2322: Type 'string' is not assignable to type 'number'.\r\n" +
		"web/answers.ts(3,1): error TS2345: Argument of type '{ a: number; }' is not assignable to parameter of type 'Thing'.\n" +
		"  Property 'b' is missing in type '{ a: number; }' but required in type 'Thing'.\n" +
		"\nFound 2 errors in 2 files.\n"
	wantTypes := []checkFinding{
		{"web/pages/index.vue", 7, 9, "typescript", "error", "Type 'string' is not assignable to type 'number'. (TS2322)"},
		{"web/answers.ts", 3, 1, "typescript", "error", "Argument of type '{ a: number; }' is not assignable to parameter of type 'Thing'. (TS2345) Property 'b' is missing in type '{ a: number; }' but required in type 'Thing'."},
	}
	if got := typeFindings(app, tsc); !reflect.DeepEqual(got, wantTypes) {
		t.Errorf("type findings\n got %+v\nwant %+v", got, wantTypes)
	}

	vet := "# myapp/app/hello\n" +
		"# [myapp/app/hello]\n" +
		"app/hello/hello.go:14:2: fmt.Printf format %d has arg name of wrong type string\r\n" +
		"./main.go:9:1: missing return\n" +
		"\tand a line that goes on\n"
	wantVet := []checkFinding{
		{"app/hello/hello.go", 14, 2, "go vet", "error", "fmt.Printf format %d has arg name of wrong type string"},
		{"main.go", 9, 1, "go vet", "error", "missing return"},
	}
	if got := vetFindings(app, vet); !reflect.DeepEqual(got, wantVet) {
		t.Errorf("vet findings\n got %+v\nwant %+v", got, wantVet)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// The report as text: a finding a line, a warning marked, then the count.
func TestCheckReportText(t *testing.T) {
	r := checkReport{Findings: []checkFinding{
		{"web/pages/index.vue", 12, 5, "weft/no-raw-control", "error", "<button> is a raw control; use Weft's Button (weft catalog Button)."},
		{"web/pages/index.vue", 3, 8, "weft/class-list", "warning", "9 classes on one element."},
		{"main.go", 9, 0, "go vet", "error", "missing return"},
		{"go.mod", 0, 0, "go vet", "error", "no line"},
	}}
	want := "web/pages/index.vue:12:5: <button> is a raw control; use Weft's Button (weft catalog Button). (weft/no-raw-control)\n" +
		"web/pages/index.vue:3:8: warning: 9 classes on one element. (weft/class-list)\n" +
		"main.go:9: missing return (go vet)\n" +
		"go.mod: no line (go vet)\n" +
		"weft check: 3 errors, 1 warning.\n"
	if got := r.text(); got != want {
		t.Errorf("text\n got %q\nwant %q", got, want)
	}
	for _, c := range []struct {
		findings []checkFinding
		want     string
	}{
		{nil, "weft check: no findings.\n"},
		{[]checkFinding{{"a.ts", 1, 1, "typescript", "error", "x"}}, "a.ts:1:1: x (typescript)\nweft check: 1 error.\n"},
		{[]checkFinding{{"a.vue", 1, 1, "weft/class-list", "warning", "x"}, {"b.vue", 1, 1, "weft/class-list", "warning", "x"}}, "a.vue:1:1: warning: x (weft/class-list)\nb.vue:1:1: warning: x (weft/class-list)\nweft check: 2 warnings.\n"},
	} {
		if got := (checkReport{Findings: c.findings}).text(); got != c.want {
			t.Errorf("text\n got %q\nwant %q", got, c.want)
		}
	}
}

// A path is checked only inside the app, by where it really is.
func TestCheckPaths(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "myapp")
	for _, f := range []string{"myapp/web/pages/index.vue", "outside/secret.vue"} {
		os.MkdirAll(filepath.Dir(filepath.Join(root, f)), 0o755)
		os.WriteFile(filepath.Join(root, f), []byte("<template><p /></template>\n"), 0o644)
	}
	got, err := checkPaths(app, []string{"web", filepath.Join("web", "pages", "index.vue"), filepath.Join(app, "web", "pages")})
	if err != nil || !reflect.DeepEqual(got, []string{"web", "web/pages/index.vue", "web/pages"}) {
		t.Fatalf("paths %v, err %v", got, err)
	}
	refused := func(path, want string) {
		t.Helper()
		_, err := checkPaths(app, []string{path})
		if _, ok := err.(checkRefused); !ok || err.Error() != want {
			t.Errorf("%s: err %v, want %q", path, err, want)
		}
	}
	refused(filepath.Join("web", "nothing.vue"), filepath.Join("web", "nothing.vue")+" does not exist")
	refused("", "an empty path cannot be checked; give a path under "+app)
	refused("..", ".. is outside this app; give a path under "+app)
	outside := filepath.Join(root, "outside", "secret.vue")
	refused(outside, outside+" is outside this app; give a path under "+app)
	outsideMissing := filepath.Join("..", "does-not-exist-outside")
	refused(outsideMissing, outsideMissing+" is outside this app; give a path under "+app)
	refused(filepath.Join("web", "..", "..", "outside"), filepath.Join("web", "..", "..", "outside")+" is outside this app; give a path under "+app)
	// A relative appDir still accepts an absolute path inside it.
	t.Chdir(app)
	if got, err := checkPaths(".", []string{filepath.Join(app, "web", "pages", "index.vue")}); err != nil || !reflect.DeepEqual(got, []string{"web/pages/index.vue"}) {
		t.Errorf("relative appDir with absolute path: got %v, err %v", got, err)
	}
	if runtime.GOOS != "windows" {
		// A link that leads out of the app is outside it.
		link := filepath.Join(app, "web", "pages", "link.vue")
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		refused(filepath.Join("web", "pages", "link.vue"), filepath.Join("web", "pages", "link.vue")+" is outside this app; give a path under "+app)
	}
}

// weft check outside an app, and with a flag it does not take.
func TestCheckRefuses(t *testing.T) {
	t.Chdir(t.TempDir())
	code, out, errs := runCmd("check")
	if code != 2 || out != "" || errs != "weft check: "+errNoApp+"\n" {
		t.Errorf("outside an app: exit %d, stdout %q, stderr %q", code, out, errs)
	}
	code, _, errs = runCmd("check", "--fix")
	if code != 2 || !strings.HasSuffix(errs, "; "+checkUsage+"\n") {
		t.Errorf("--fix: exit %d, stderr %q", code, errs)
	}
	code, out, _ = runCmd("check", "--help")
	if code != 0 || out != "Usage is weft check [--json] [path...].\n" {
		t.Errorf("--help: exit %d, stdout %q", code, out)
	}

	// A fresh clone (no node_modules, no .weft) or an app without the plugin:
	// weft check exits 2 with one sentence and changes nothing, even with no
	// go or pnpm on PATH.
	app := t.TempDir()
	t.Chdir(app)
	t.Setenv("PATH", t.TempDir())
	if err := os.WriteFile(filepath.Join(app, "package.json"), []byte(`{"name":"old","weft":{"version":"0.4.0"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errs = runCmd("check")
	if code != 2 || out != "" || errs != `weft check: this app has no @weft/eslint-plugin; add "@weft/eslint-plugin": "workspace:*" to devDependencies in package.json and run pnpm install.`+"\n" {
		t.Errorf("app without plugin: exit %d, stdout %q, stderr %q", code, out, errs)
	}
	if err := os.WriteFile(filepath.Join(app, "package.json"), []byte(`{"name":"fresh","weft":{"version":"0.5.0"},"devDependencies":{"@weft/eslint-plugin":"workspace:*"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errs = runCmd("check")
	// A clone has no .weft either: weft unpack comes before pnpm install.
	if code != 2 || out != "" || errs != "weft check: Weft is not unpacked in this app; run weft unpack, then pnpm install.\n" {
		t.Errorf("fresh clone: exit %d, stdout %q, stderr %q", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(app, ".weft")); err == nil {
		t.Error("weft check created .weft in a fresh clone")
	}
}

// In a made app: no findings; then a raw <button>, a type error and a go vet
// finding, each with its rule, as text and as JSON; a warning alone does not
// fail; a path limits the check to the lint rules over it; and an app
// without the plugin is told the line to add.
func TestCheckInApp(t *testing.T) {
	inTempDir(t, "work")
	app := copyApp(t, ".")
	t.Chdir(app)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(app, filepath.FromSlash(name)), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, out, errs := runCmd("check")
	if code != 0 || out != "weft check: no findings.\n" {
		t.Fatalf("a new app: exit %d, stdout %q, stderr %q", code, out, errs)
	}

	// A warning alone: said, and no failure.
	write("web/pages/long.vue", "<template>\n  <div class=\"a b c d e f g h i\">nine</div>\n</template>\n")
	code, out, _ = runCmd("check")
	if code != 0 || out != "web/pages/long.vue:2:8: warning: 9 classes on one element; use Weft's layout components (Stack, Grid, Section) or a class of your own. (weft/class-list)\nweft check: 1 warning.\n" {
		t.Errorf("a warning alone: exit %d, stdout %q", code, out)
	}
	if err := os.Remove(filepath.Join(app, "web", "pages", "long.vue")); err != nil {
		t.Fatal(err)
	}

	write("web/pages/raw.vue", "<script setup vapor lang=\"ts\">\nconst n: number = 'one'\n</script>\n\n<template>\n  <button>{{ n }}</button>\n</template>\n")
	write("app/hello/vet.go", "package hello\n\nimport \"fmt\"\n\nfunc vetted() { fmt.Printf(\"%d\\n\", \"one\") }\n")
	code, out, errs = runCmd("check")
	if code != 1 {
		t.Fatalf("three findings: exit %d, stdout %q, stderr %q", code, out, errs)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 4 ||
		!strings.HasPrefix(lines[0], "app/hello/vet.go:5:") || !strings.HasSuffix(lines[0], "(go vet)") ||
		!strings.HasPrefix(lines[1], "web/pages/raw.vue:2:7: Type 'string' is not assignable to type 'number'. (TS2322)") || !strings.HasSuffix(lines[1], "(typescript)") ||
		lines[2] != "web/pages/raw.vue:6:3: <button> is a raw control; use Weft's Button (weft catalog Button). (weft/no-raw-control)" ||
		lines[3] != "weft check: 3 errors." {
		t.Errorf("three findings, sorted by file and line:\n%s", out)
	}

	code, out, _ = runCmd("check", "--json")
	var report checkReport
	if err := json.Unmarshal([]byte(out), &report); code != 1 || err != nil || len(report.Findings) != 3 || report.Skipped == nil {
		t.Fatalf("--json: exit %d, err %v, stdout %q", code, err, out)
	}
	if f := report.Findings[2]; f != (checkFinding{"web/pages/raw.vue", 6, 3, "weft/no-raw-control", "error", "<button> is a raw control; use Weft's Button (weft catalog Button)."}) {
		t.Errorf("--json: the lint finding is %+v", f)
	}

	// A path: the lint rules over it, and nothing else.
	code, out, _ = runCmd("check", filepath.Join("web", "pages", "raw.vue"))
	if code != 1 || out != "web/pages/raw.vue:6:3: <button> is a raw control; use Weft's Button (weft catalog Button). (weft/no-raw-control)\nweft check: 1 error.\n" {
		t.Errorf("one path: exit %d, stdout %q", code, out)
	}
	code, out, _ = runCmd("check", filepath.Join("web", "components"))
	if code != 0 || out != "weft check: no findings.\n" {
		t.Errorf("a folder with nothing wrong: exit %d, stdout %q", code, out)
	}
	code, out, _ = runCmd("check", "main.go")
	if code != 0 || out != "weft check: no findings.\n" {
		t.Errorf("a non-linted file: exit %d, stdout %q", code, out)
	}
	code, out, _ = runCmd("check", filepath.Join("web", ".weft-types"))
	if code != 0 || out != "weft check: no findings.\n" {
		t.Errorf("an ignored folder: exit %d, stdout %q", code, out)
	}
	code, out, errs = runCmd("check", "")
	if code != 2 || out != "" || errs != "weft check: an empty path cannot be checked; give a path under "+app+".\n" {
		t.Errorf("an empty path: exit %d, stdout %q, stderr %q", code, out, errs)
	}
	code, out, errs = runCmd("check", "..")
	if code != 2 || out != "" || errs != "weft check: "+filepath.Dir(app)+" is outside this app; give a path under "+app+".\n" {
		t.Errorf("a path outside: exit %d, stdout %q, stderr %q", code, out, errs)
	}

	// Without go or pnpm on PATH, weft check still lints and type-checks, and skips go vet with one sentence.
	if runtime.GOOS != "windows" {
		if nodePath, err := exec.LookPath("node"); err == nil {
			onlyNode := t.TempDir()
			if err := os.Symlink(nodePath, filepath.Join(onlyNode, "node")); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", onlyNode)
			code, out, errs = runCmd("check")
			if code != 1 || !strings.Contains(errs, "weft check: go vet was skipped, since go is not on PATH; install Go 1.26 or later from https://go.dev/dl.\n") || strings.Contains(out, "(go vet)") || !strings.Contains(out, "(weft/no-raw-control)") || !strings.Contains(out, "(typescript)") {
				t.Errorf("without go on PATH: exit %d, stdout %q, stderr %q", code, out, errs)
			}
		}
	}

	// check, as weft mcp calls it, takes paths relative to the app.
	r, err := check(context.Background(), app, []string{"web/pages/raw.vue"})
	if err != nil || len(r.Findings) != 1 || r.Findings[0].Rule != "weft/no-raw-control" {
		t.Errorf("check with a relative path: %+v, err %v", r, err)
	}

	// An app from before the lint rules: the one line to add (through the CLI too).
	pkg := readFile(t, "package.json")
	stripped := strings.Replace(pkg, "    \"@weft/eslint-plugin\": \"workspace:*\",\n", "", 1)
	if stripped == pkg {
		t.Fatal("the app's package.json has no @weft/eslint-plugin line")
	}
	write("package.json", stripped)
	if err := os.Rename(filepath.Join(app, "node_modules", "@weft", "eslint-plugin"), filepath.Join(app, "node_modules", "@weft", "eslint-plugin-away")); err != nil {
		t.Fatal(err)
	}
	code, out, errs = runCmd("check")
	if code != 2 || out != "" || errs != `weft check: this app has no @weft/eslint-plugin; add "@weft/eslint-plugin": "workspace:*" to devDependencies in package.json and run pnpm install.`+"\n" {
		t.Errorf("without the plugin: exit %d, stdout %q, stderr %q", code, out, errs)
	}
	write("package.json", pkg)
	code, out, errs = runCmd("check")
	if code != 2 || out != "" || errs != "weft check: the app's packages are not installed; run pnpm install.\n" {
		t.Errorf("with the plugin listed and not installed: exit %d, stdout %q, stderr %q", code, out, errs)
	}
}

// weft check looks and changes nothing: in an app made without installing,
// it installs and unpacks nothing, and says in one sentence what to run.
func TestCheckInstallsNothing(t *testing.T) {
	if testing.Short() {
		t.Skip("stages the bundle")
	}
	inTempDir(t, "work")
	if code, _, errs := create(t, "fresh", "--no-install"); code != 0 {
		t.Fatalf("weft create --no-install: exit %d: %s", code, errs)
	}
	app, err := filepath.Abs("fresh")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(app)
	for _, args := range [][]string{{"check"}, {"check", "--json"}, {"check", "web"}} {
		code, out, errs := runCmd(args...)
		if code != 2 || out != "" || errs != "weft check: the app's packages are not installed; run pnpm install.\n" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errs)
		}
	}
	if exists(t, filepath.Join(app, "node_modules")) {
		t.Error("weft check installed the app's packages")
	}
	// A clone, which has no .weft either: weft unpack comes first.
	if err := os.Rename(filepath.Join(app, ".weft"), filepath.Join(filepath.Dir(app), "weft-away")); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runCmd("check")
	if code != 2 || out != "" || errs != "weft check: Weft is not unpacked in this app; run weft unpack, then pnpm install.\n" {
		t.Errorf("without .weft: exit %d, stdout %q, stderr %q", code, out, errs)
	}
	if exists(t, filepath.Join(app, ".weft")) || exists(t, filepath.Join(app, "node_modules")) {
		t.Error("weft check unpacked Weft or installed the app's packages")
	}
}
