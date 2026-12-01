package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// checkFinding is one thing weft check found: where, which rule, and the
// sentence that says what to do.
type checkFinding struct {
	File     string `json:"file"`     // relative to the app, with /
	Line     int    `json:"line"`     // from 1; 0 when the tool gave none
	Column   int    `json:"column"`   // from 1; 0 when the tool gave none
	Rule     string `json:"rule"`     // weft/no-raw-control, syntax, typescript, go vet
	Severity string `json:"severity"` // error or warning
	Message  string `json:"message"`
}

// checkReport is what weft check found, and what it could not look at.
type checkReport struct {
	Findings []checkFinding `json:"findings"`
	// Skipped has one sentence for each check that did not run.
	Skipped []string `json:"skipped"`
}

// errors counts the findings that fail a check; warnings the others.
func (r checkReport) counts() (errs, warnings int) {
	for _, f := range r.Findings {
		if f.Severity == "warning" {
			warnings++
		} else {
			errs++
		}
	}
	return errs, warnings
}

// text is the report as weft check prints it: a finding a line, then a line
// that counts them.
func (r checkReport) text() string {
	var b strings.Builder
	for _, f := range r.Findings {
		where := f.File
		if f.Line > 0 {
			where += ":" + strconv.Itoa(f.Line)
			if f.Column > 0 {
				where += ":" + strconv.Itoa(f.Column)
			}
		}
		warning := ""
		if f.Severity == "warning" {
			warning = "warning: "
		}
		fmt.Fprintf(&b, "%s: %s%s (%s)\n", where, warning, f.Message, f.Rule)
	}
	errs, warnings := r.counts()
	switch {
	case errs == 0 && warnings == 0:
		b.WriteString("weft check: no findings.\n")
	case warnings == 0:
		fmt.Fprintf(&b, "weft check: %s.\n", plural(errs, "error"))
	case errs == 0:
		fmt.Fprintf(&b, "weft check: %s.\n", plural(warnings, "warning"))
	default:
		fmt.Fprintf(&b, "weft check: %s, %s.\n", plural(errs, "error"), plural(warnings, "warning"))
	}
	return b.String()
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// checkRefused is why weft check could look at nothing: a path that is not
// the app's, or an app that has no lint rules. Its text is one sentence.
type checkRefused struct{ why string }

func (e checkRefused) Error() string { return e.why }

const checkUsage = "usage is weft check [--json] [path...]."

// checkCmd is weft check: Weft's lint rules over web/, then, with no path
// given, the type check and go vet. It exits 0 with no error found, 1 with
// one, and 2 when it could not check.
func checkCmd(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	defer stop()
	fl := flag.NewFlagSet("check", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	asJSON := fl.Bool("json", false, "")
	if code, done := flagsFailed(fl.Parse(args), "check", checkUsage, stdout, stderr); done {
		return code
	}
	appDir, err := findApp(".")
	if err != nil {
		fmt.Fprintf(stderr, "weft check: %s\n", errNoApp)
		return 2
	}
	// A path is given as the shell has it, from the folder the command runs in.
	// An empty string stays empty so checkPaths refuses it instead of checking the whole app.
	paths := make([]string, 0, fl.NArg())
	for _, p := range fl.Args() {
		if strings.TrimSpace(p) == "" {
			paths = append(paths, p)
			continue
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			fail(stderr, "check", err)
			return 2
		}
		paths = append(paths, abs)
	}
	report, err := check(ctx, appDir, paths)
	if errors.Is(err, context.Canceled) {
		return 130
	}
	if err != nil {
		fail(stderr, "check", err)
		return 2
	}
	for _, s := range report.Skipped {
		fmt.Fprintf(stderr, "weft check: %s\n", s)
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		enc.Encode(report)
	} else {
		io.WriteString(stdout, report.text())
	}
	if errs, _ := report.counts(); errs > 0 {
		return 1
	}
	return 0
}

// check looks at the app in appDir, whose packages are installed: Weft's
// lint rules over paths (files or folders of the app, absolute or relative
// to appDir; none means web/), and with no path the type check and go vet
// too, which look at the whole app. A checkRefused error means nothing was
// checked.
func check(ctx context.Context, appDir string, paths []string) (checkReport, error) {
	report := checkReport{Findings: []checkFinding{}, Skipped: []string{}}
	rel, err := checkPaths(appDir, paths)
	if err != nil {
		return report, err
	}
	lint := filepath.Join(appDir, "node_modules", "@weft", "eslint-plugin", "bin", "weft-lint.js")
	if _, err := os.Stat(lint); err != nil {
		if pkg, _ := os.ReadFile(filepath.Join(appDir, "package.json")); !bytes.Contains(pkg, []byte(`"@weft/eslint-plugin"`)) {
			return report, checkRefused{`this app has no @weft/eslint-plugin; add "@weft/eslint-plugin": "workspace:*" to devDependencies in package.json and run pnpm install`}
		}
		// A clone has no .weft either, and pnpm install needs its packages.
		if _, err := os.Stat(filepath.Join(appDir, ".weft", "packages")); err != nil {
			return report, checkRefused{"Weft is not unpacked in this app; run weft unpack, then pnpm install"}
		}
		return report, checkRefused{"the app's packages are not installed; run pnpm install"}
	}
	out, errOut, err := runTool(ctx, appDir, "node", append([]string{lint}, rel...)...)
	if ctx.Err() != nil {
		return report, ctx.Err()
	}
	if err != nil {
		// weft-lint's own sentence, when it wrote one.
		if said := strings.TrimSpace(errOut); strings.HasPrefix(said, "weft-lint: ") {
			return report, checkRefused{strings.TrimSuffix(strings.TrimPrefix(said, "weft-lint: "), ".")}
		}
		return report, checkRefused{fmt.Sprintf("the lint rules could not run (%v); run pnpm install, and check that node is 22.18 or later", err)}
	}
	found, err := lintFindings(appDir, out)
	if err != nil {
		return report, checkRefused{fmt.Sprintf("the lint rules printed what is not their report (%v); run pnpm install", err)}
	}
	report.Findings = append(report.Findings, found...)

	if len(rel) == 0 {
		report.typeCheck(ctx, appDir)
		report.goVet(ctx, appDir)
	}
	if ctx.Err() != nil {
		return report, ctx.Err()
	}
	sort.SliceStable(report.Findings, func(i, j int) bool {
		a, b := report.Findings[i], report.Findings[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Column < b.Column
	})
	return report, nil
}

// checkPaths is each path as weft-lint takes it, relative to the app with /,
// after refusing one that is empty, does not exist, or is not inside the
// app, by where it really is: a link out of the app is outside it.
func checkPaths(appDir string, paths []string) ([]string, error) {
	absApp, err := filepath.Abs(appDir)
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(absApp)
	if err != nil {
		return nil, err
	}
	rel := make([]string, 0, len(paths))
	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			return nil, checkRefused{fmt.Sprintf("an empty path cannot be checked; give a path under %s", appDir)}
		}
		abs := p
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(absApp, p)
		}
		clean := filepath.Clean(abs)
		if !withinDir(absApp, clean) && !withinDir(root, clean) {
			return nil, checkRefused{fmt.Sprintf("%s is outside this app; give a path under %s", p, appDir)}
		}
		real, err := filepath.EvalSymlinks(clean)
		if errors.Is(err, os.ErrNotExist) {
			return nil, checkRefused{fmt.Sprintf("%s does not exist", p)}
		}
		if err != nil {
			return nil, checkRefused{fmt.Sprintf("%s cannot be read (%v)", p, err)}
		}
		r, err := filepath.Rel(root, real)
		if err != nil || !relInside(r) {
			return nil, checkRefused{fmt.Sprintf("%s is outside this app; give a path under %s", p, appDir)}
		}
		rel = append(rel, filepath.ToSlash(r))
	}
	return rel, nil
}

func withinDir(base, target string) bool {
	r, err := filepath.Rel(base, target)
	return err == nil && relInside(r)
}

func relInside(r string) bool {
	return r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) && !filepath.IsAbs(r)
}

// runTool runs a tool in the app's folder and returns what it wrote.
func runTool(ctx context.Context, appDir, name string, args ...string) (stdout, stderr string, err error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = appDir
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	return out.String(), errOut.String(), err
}

// appFile is a tool's name for a file as a finding has it: relative to the
// app, with /. A file outside the app keeps its whole path.
func appFile(appDir, file string) string {
	if !filepath.IsAbs(file) {
		return filepath.ToSlash(filepath.Clean(file))
	}
	for _, root := range []string{appDir, evalOr(appDir)} {
		if r, err := filepath.Rel(root, file); err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(r)
		}
	}
	return filepath.ToSlash(file)
}

func evalOr(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// lintFindings reads weft-lint's report: ESLint's results as JSON.
func lintFindings(appDir, report string) ([]checkFinding, error) {
	var results []struct {
		FilePath string `json:"filePath"`
		Messages []struct {
			RuleID   *string `json:"ruleId"`
			Severity int     `json:"severity"`
			Message  string  `json:"message"`
			Line     int     `json:"line"`
			Column   int     `json:"column"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(report), &results); err != nil {
		return nil, err
	}
	var found []checkFinding
	for _, r := range results {
		for _, m := range r.Messages {
			f := checkFinding{File: appFile(appDir, r.FilePath), Line: m.Line, Column: m.Column, Rule: "syntax", Severity: "error", Message: m.Message}
			if m.RuleID != nil {
				f.Rule = *m.RuleID
			}
			if m.Severity == 1 {
				f.Severity = "warning"
			}
			found = append(found, f)
		}
	}
	return found, nil
}

// typeCheck adds what vue-tsc finds in the app, or says why it did not run.
func (r *checkReport) typeCheck(ctx context.Context, appDir string) {
	tsc := filepath.Join(appDir, "node_modules", "vue-tsc", "bin", "vue-tsc.js")
	if _, err := os.Stat(tsc); err != nil {
		r.Skipped = append(r.Skipped, "the type check was skipped, since this app has no vue-tsc; add it to devDependencies in package.json and run pnpm install.")
		return
	}
	if _, err := os.Stat(filepath.Join(appDir, "web", ".weft-types", "api.ts")); err != nil {
		r.Skipped = append(r.Skipped, "the type check was skipped, since web/.weft-types/api.ts is not written yet; run weft gen.")
		return
	}
	out, errOut, err := runTool(ctx, appDir, "node", tsc, "-p", filepath.Join("web", "tsconfig.json"), "--noEmit", "--pretty", "false")
	if ctx.Err() != nil {
		return
	}
	found := typeFindings(appDir, out)
	r.Findings = append(r.Findings, found...)
	if err != nil && len(found) == 0 {
		r.Skipped = append(r.Skipped, fmt.Sprintf("the type check did not finish (%s); run pnpm typecheck to see why.", firstLine(errOut+out, err)))
	}
}

// tscLine is a line of tsc's plain output: file(line,col): error TS2322: text.
var tscLine = regexp.MustCompile(`^(.+?)\((\d+),(\d+)\): (error|warning) (TS\d+): (.*)$`)

// typeFindings reads vue-tsc's output with --pretty false. A line that goes
// on from the one before (an indented one) is added to its message.
func typeFindings(appDir, out string) []checkFinding {
	var found []checkFinding
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if m := tscLine.FindStringSubmatch(line); m != nil {
			ln, _ := strconv.Atoi(m[2])
			col, _ := strconv.Atoi(m[3])
			found = append(found, checkFinding{File: appFile(appDir, m[1]), Line: ln, Column: col, Rule: "typescript", Severity: m[4], Message: m[6] + " (" + m[5] + ")"})
		} else if len(found) > 0 && strings.HasPrefix(line, "  ") && strings.TrimSpace(line) != "" {
			found[len(found)-1].Message += " " + strings.TrimSpace(line)
		}
	}
	return found
}

// goVet adds what go vet finds in the app's Go, or says why it did not run.
func (r *checkReport) goVet(ctx context.Context, appDir string) {
	if _, err := exec.LookPath("go"); err != nil {
		r.Skipped = append(r.Skipped, "go vet was skipped, since go is not on PATH; install Go 1.26 or later from https://go.dev/dl.")
		return
	}
	// With the dev tag, as weft dev builds: without it dist.go embeds web/dist, which a build writes.
	out, errOut, err := runTool(ctx, appDir, "go", "vet", "-tags", "dev", "./...")
	if ctx.Err() != nil {
		return
	}
	found := vetFindings(appDir, errOut+out)
	r.Findings = append(r.Findings, found...)
	if err != nil && len(found) == 0 {
		r.Skipped = append(r.Skipped, fmt.Sprintf("go vet did not finish (%s); run go vet -tags dev ./... to see why.", firstLine(errOut+out, err)))
	}
}

// vetLine is a line of go vet, or of the compiler: file.go:line:col: text.
var vetLine = regexp.MustCompile(`^(.+?\.go):(\d+)(?::(\d+))?: (.*)$`)

// vetFindings reads go vet's output; the lines that name a package (# pkg)
// or go on from a finding are left out.
func vetFindings(appDir, out string) []checkFinding {
	var found []checkFinding
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		m := vetLine.FindStringSubmatch(line)
		if m == nil || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "\t") {
			continue
		}
		ln, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		found = append(found, checkFinding{File: appFile(appDir, strings.TrimPrefix(m[1], "./")), Line: ln, Column: col, Rule: "go vet", Severity: "error", Message: m[4]})
	}
	return found
}

// firstLine is the first line a tool wrote, or its error when it wrote none.
func firstLine(out string, err error) string {
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return err.Error()
}
