package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// apiTypes is the typed client weft gen writes from the app's description.
var apiTypes = filepath.Join("web", ".weft-types", "api.ts")

// describeWithin is how long the app's binary has to print its description.
var describeWithin = 30 * time.Second

const (
	// describeMax is the most a description is read of.
	describeMax = 8 << 20
	// shownMax is how much of an output that is not a description is shown.
	shownMax = 200
)

// outputError is an app whose standard output was not its description.
type outputError struct{ sentence string }

func (e outputError) Error() string { return e.sentence }

// cappedBuffer keeps what is written up to max bytes and calls over, once,
// when more comes. The buffer is a field, not embedded, so io.Copy cannot
// reach past Write through bytes.Buffer's ReadFrom.
type cappedBuffer struct {
	buf  bytes.Buffer
	max  int
	over func()
	full bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.full {
		return len(p), nil
	}
	if c.buf.Len()+len(p) > c.max {
		c.full = true
		c.over()
		return len(p), nil
	}
	return c.buf.Write(p)
}

var (
	// errNoDescription is an app that failed to build, exited with an
	// error, or printed something that is not a description; its own output
	// says why.
	errNoDescription = errors.New("the app did not describe itself")
	// errDescribeTimeout is an app still running after describeWithin, as
	// one whose main.go does other work before it reaches its App's Serve.
	errDescribeTimeout = errors.New("the app did not describe itself in time")
	// errBuildFailed is an app whose Go does not build; go build's output
	// says why.
	errBuildFailed = errors.New("go build failed")
	// errSilent is an app that printed nothing and exited 0; it is
	// errNoDescription to weft gen.
	errSilent = fmt.Errorf("the app printed nothing: %w", errNoDescription)
)

// description is what an app built on warp prints when run with
// WARP_DESCRIBE=1: warp's Description, with only the fields weft reads. A
// field it does not know is ignored, so an app built with a newer warp still
// generates.
type description struct {
	Routes []routeInfo `json:"routes"`
	Types  []typeInfo  `json:"types"`
}

type routeInfo struct {
	Module     string            `json:"module"`
	Name       string            `json:"name"`
	Method     string            `json:"method"`
	Path       string            `json:"path"`
	Permission string            `json:"permission"`
	Typed      bool              `json:"typed"`
	PathParams []paramInfo       `json:"path_params"`
	Query      []paramInfo       `json:"query"`
	Body       string            `json:"body"`
	Partial    bool              `json:"partial"`
	Output     *outputInfo       `json:"output"`
	Uploads    map[string]string `json:"uploads"`
}

type paramInfo struct {
	Name  string     `json:"name"`
	TS    string     `json:"ts"`
	Rules []ruleInfo `json:"rules"`
}

type outputInfo struct {
	TS   string `json:"ts"`
	List bool   `json:"list"`
}

type typeInfo struct {
	Name   string      `json:"name"`
	Go     string      `json:"go"`
	Fields []fieldInfo `json:"fields"`
}

type fieldInfo struct {
	Name     string     `json:"name"`
	TS       string     `json:"ts"`
	Optional bool       `json:"optional"`
	Readonly bool       `json:"readonly"`
	Rules    []ruleInfo `json:"rules"`
	Format   string     `json:"format"` // "date", "datetime", "image", "file" or ""
	Accept   string     `json:"accept"`
	Max      int64      `json:"max"`
	Upload   string     `json:"upload"`
}

type ruleInfo struct {
	Name string `json:"name"`
	Arg  string `json:"arg"`
}

// parseDescription reads what an app printed: one JSON object with a
// "routes" list, and nothing else.
func parseDescription(b []byte) (description, error) {
	var probe struct {
		Routes json.RawMessage `json:"routes"`
	}
	if err := json.Unmarshal(b, &probe); err != nil {
		return description{}, err
	}
	if !bytes.HasPrefix(bytes.TrimSpace(probe.Routes), []byte("[")) {
		return description{}, errors.New(`it has no "routes" list`)
	}
	var d description
	err := json.Unmarshal(b, &d)
	return d, err
}

func genCmd(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	defer stop()
	return gen(ctx, args, stdout, stderr)
}

// gen is weft gen until ctx is done.
func gen(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	appDir, code, ok := appCommand("gen", args, stdout, stderr)
	if !ok {
		return code
	}
	if err := writeTypes(appDir, stdout, stderr); err != nil {
		return fail(stderr, "gen", err)
	}
	var wrote bool
	err := step(stdout, stderr, "Building the Go to write the typed client", true, func(_, stderr io.Writer) (err error) {
		wrote, err = genTypes(ctx, "gen", appDir, stderr)
		return err
	})
	if errors.Is(err, errKeptClient) {
		return fail(stderr, "gen", err)
	}
	if errors.Is(err, errNoWarpApp) {
		fmt.Fprintf(stdout, "weft gen: %s, as no package it is built from calls warp.New, so there are no routes to write and %s is the client of an app with none.\n", errNoWarpApp, filepath.ToSlash(apiTypes))
		return 0
	}
	if err != nil {
		return genFailed(stderr, "gen", err)
	}
	if wrote {
		fmt.Fprintf(stdout, "Wrote %s\n", filepath.ToSlash(apiTypes))
	} else {
		fmt.Fprintf(stdout, "%s is up to date\n", filepath.ToSlash(apiTypes))
	}
	return 0
}

// appCommand is the start of a command that takes no argument and runs in an
// app: it parses args, finds the app and passes ensure. When ok is false the
// command returns code.
func appCommand(command string, args []string, stdout, stderr io.Writer) (appDir string, code int, ok bool) {
	return appCommandWith(command, args, stdout, stderr, func(appDir string) error {
		_, err := ensure(appDir, stdout, stderr)
		return err
	})
}

// appCommandWith is appCommand with the step that gets the app ready.
func appCommandWith(command string, args []string, stdout, stderr io.Writer, prepare func(appDir string) error) (appDir string, code int, ok bool) {
	usage := "usage is weft " + command + "."
	fl := flag.NewFlagSet(command, flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	if code, done := flagsFailed(fl.Parse(args), command, usage, stdout, stderr); done {
		return "", code, false
	}
	if fl.NArg() > 0 {
		fmt.Fprintf(stderr, "weft %s: %q is not a flag; %s\n", command, fl.Arg(0), usage)
		return "", 2, false
	}
	appDir, err := findApp(".")
	if err != nil {
		fmt.Fprintf(stderr, "weft %s: %s\n", command, errNoApp)
		return "", 1, false
	}
	if err := prepare(appDir); err != nil {
		return "", fail(stderr, command, err), false
	}
	return appDir, 0, true
}

// genFailed says why weft gen's work failed, under the command's name, and
// returns 1; stopped by a signal, as weft dev is, it says nothing and
// returns 130.
func genFailed(stderr io.Writer, command string, err error) int {
	switch {
	case errors.Is(err, context.Canceled):
		return 130
	case errors.Is(err, errDescribeTimeout):
		fmt.Fprintf(stderr, "weft %s: the app did not describe itself within %d s; check that main.go serves a warp.App, whose Serve prints the description under WARP_DESCRIBE=1, and run weft %s again.\n", command, int(describeWithin.Seconds()), command)
	case errors.Is(err, errBuildFailed):
		fmt.Fprintf(stderr, "weft %s: go build failed; fix what its output above says and run weft %s again.\n", command, command)
	case errors.Is(err, errNoDescription):
		fmt.Fprintf(stderr, "weft %s: the app did not describe itself; fix what its output above says and run weft %s again.\n", command, command)
	default:
		fail(stderr, command, err)
	}
	return 1
}

// devBinary is where weft dev, weft gen and weft build build the app's Go
// server with the dev tag, for this machine: app, or app.exe on Windows.
func devBinary(appDir string) string {
	return filepath.Join(appDir, ".weft", "dev", "app"+exeSuffix(runtime.GOOS))
}

// genTypes builds the app with the dev tag, as weft dev does, and writes its
// typed client; it says whether the file changed. An app that makes no
// warp.App is neither built nor run: it gets the client of an app with no
// routes, and errNoWarpApp, which only weft gen says; over a client that has
// routes, nothing is written, and errKeptClient says why.
func genTypes(ctx context.Context, command, appDir string, stderr io.Writer) (bool, error) {
	d, err := buildAndDescribe(ctx, command, appDir, stderr)
	if errors.Is(err, errNoWarpApp) {
		return writeNoRoutes(appDir)
	}
	if err != nil {
		return false, err
	}
	return writeAPI(appDir, d)
}

// errNoWarpApp is an app no package of which calls warp.New: it has no
// routes to describe, and its description is that of an App with none.
var errNoWarpApp = errors.New("the app has no warp.App")

// errKeptClient is an app with no warp.App whose client has routes, which a
// client with none would replace: it is left as it is, in case the app does
// make an App weft cannot see.
var errKeptClient = fmt.Errorf("%w, as no package it is built from calls warp.New, so %s, which has routes, was left as it was; if the app has routes, make sure its main package is built from one that calls warp.New, and if it has none, remove the file", errNoWarpApp, filepath.ToSlash(apiTypes))

// writeNoRoutes writes the client of an app with no routes, for an app with
// no warp.App, and returns errNoWarpApp; over a client that has routes it
// writes nothing and returns errKeptClient.
func writeNoRoutes(appDir string) (bool, error) {
	if old, err := os.ReadFile(filepath.Join(appDir, apiTypes)); err == nil && clientHasRoutes(old) {
		return false, errKeptClient
	}
	if _, err := writeAPI(appDir, noRoutes); err != nil {
		return false, err
	}
	return false, errNoWarpApp
}

// emptyAPI is a client's api object with nothing in it: export const api =
// at the start of a line, then { and }, with only spaces, line ends and
// comments between them.
var emptyAPI = regexp.MustCompile(`(?m)^export const api\s*=\s*\{(?:\s|//[^\n]*|/\*(?:[^*]|\*+[^*/])*\*+/)*\}`)

// clientHasRoutes says whether src, a client weft gen wrote, has routes:
// whether its api object is anything but empty, whichever weft wrote it, so
// a client with none from an older or a newer weft is not taken for one with
// routes. A file that does not read so, a client or not, counts as having
// routes, so it is never written over by mistake.
func clientHasRoutes(src []byte) bool {
	return !emptyAPI.Match(src)
}

// noRoutes is the description of an app with no routes.
var noRoutes = description{Routes: []routeInfo{}, Types: []typeInfo{}}

// buildAndDescribe builds the app with the dev tag and returns its
// description; for an app that makes no warp.App, noRoutes and errNoWarpApp,
// with nothing built or run.
func buildAndDescribe(ctx context.Context, command, appDir string, stderr io.Writer) (description, error) {
	if !makesApp(appDir) {
		return noRoutes, errNoWarpApp
	}
	bin := devBinary(appDir)
	if !goBuild(ctx, command, appDir, bin, stderr) {
		if ctx.Err() != nil {
			return description{}, ctx.Err()
		}
		return description{}, errBuildFailed
	}
	return describeApp(ctx, command, appDir, bin, describeWithin, stderr)
}

// warpPackage is the import path of Warp, whose New makes the App an app
// describes itself through.
const warpPackage = "github.com/flakerimi/weft/warp"

// makesApp says whether the app makes a warp.App: whether a package its main
// package is built from, with the dev tag and the environment the describing
// build has, calls or takes warp.New, under the name the file imports Warp
// by. Only such an app can describe itself; one that does not (a 0.0.6 app
// after weft upgrade's two-line change) would keep weft waiting for
// describeWithin. The Go tool says which packages those are, and which files
// of each a build takes, so a package in a sibling module, behind a symlink,
// vendored or in a dependency is seen, and a test or a file a build tag
// leaves out is not; Weft's own packages are not looked in. Only the files of
// a package that imports Warp are parsed, so a comment or a string that says
// warp.New does not count. When the Go tool cannot say (the app does not
// compile), or a file does not parse, the answer is yes, so the describing
// build says what is wrong.
func makesApp(appDir string) bool {
	cmd := exec.Command("go", "list", "-deps", "-tags", "dev", "-json=Dir,ImportPath,GoFiles,CgoFiles,Imports,Module,Standard,Error,Incomplete", ".")
	cmd.Dir, cmd.Env = appDir, hostBuildEnv(os.Environ())
	var out []byte
	if runtime.GOOS == "windows" {
		var buf bytes.Buffer
		cmd.Stdout = &buf
		if startGroup(cmd) != nil {
			return true
		}
		err := cmd.Wait()
		unpin(cmd)
		if err != nil {
			return true
		}
		out = buf.Bytes()
	} else {
		var err error
		out, err = cmd.Output()
		if err != nil {
			return true
		}
	}
	fset := token.NewFileSet()
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p struct {
			Dir, ImportPath   string
			GoFiles, CgoFiles []string
			Imports           []string
			Module            *struct{ Path string }
			Standard          bool
			Incomplete        bool
			Error             *struct{ Err string }
		}
		if err := dec.Decode(&p); err == io.EOF {
			return false
		} else if err != nil {
			return true
		}
		if p.Incomplete || p.Error != nil {
			return true // the describing build says what is wrong
		}
		if p.Standard || p.Module != nil && p.Module.Path == weftModule || !slices.Contains(p.Imports, warpPackage) {
			continue
		}
		for _, name := range append(p.GoFiles, p.CgoFiles...) {
			f, err := parser.ParseFile(fset, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil || callsNew(f) {
				return true
			}
		}
	}
}

// weftModule is the module Warp is in, whose own packages make no app's App.
const weftModule = "github.com/flakerimi/weft"

// callsNew says whether f names Warp's New: warp.New under the name f imports
// Warp by, or New itself when f imports Warp's names bare.
func callsNew(f *ast.File) bool {
	local := ""
	for _, imp := range f.Imports {
		if path, err := strconv.Unquote(imp.Path.Value); err != nil || path != warpPackage {
			continue
		}
		switch {
		case imp.Name == nil:
			local = "warp"
		case imp.Name.Name != "_": // an import for its side effects names nothing
			local = imp.Name.Name
		}
	}
	if local == "" {
		return false
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if x, ok := n.X.(*ast.Ident); ok && local != "." && x.Name == local && n.Sel.Name == "New" {
				found = true
			}
		case *ast.Ident:
			if local == "." && n.Name == "New" {
				found = true
			}
		}
		return !found
	})
	return found
}

// regenerate describes the app built at bin and writes its typed client, for
// weft dev, which has just built it. An app that makes no warp.App is not
// run: it gets the client of an app with no routes.
func regenerate(ctx context.Context, appDir, bin string, within time.Duration, stderr io.Writer) (bool, error) {
	if !makesApp(appDir) {
		if _, err := writeNoRoutes(appDir); errors.Is(err, errKeptClient) {
			return false, err
		} else if !errors.Is(err, errNoWarpApp) {
			return false, err
		}
		return false, nil
	}
	d, err := describeApp(ctx, "dev", appDir, bin, within, stderr)
	if err != nil {
		return false, err
	}
	return writeAPI(appDir, d)
}

// describeApp runs bin in the app's folder with the environment and
// WARP_DESCRIBE=1, for at most within, and reads the description from its
// standard output, at most describeMax of it. PORT, a port free at
// localhost as weft dev gives its Go server, and HOST=127.0.0.1 are set too,
// so an app that ignores WARP_DESCRIBE and listens takes neither its real
// port nor a public address while weft waits, and an app that starts before
// it serves has a port Warp's configuration takes. Its standard error
// passes through; of a standard output that is not a description, the first
// shownMax bytes do too, so the app's own words come before weft's sentence.
// command names the weft command running, for freePort's sentence.
func describeApp(ctx context.Context, command, appDir, bin string, within time.Duration, stderr io.Writer) (description, error) {
	port, err := freePort(command)
	if err != nil {
		return description{}, err
	}
	run, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	cmd := exec.CommandContext(run, bin)
	cmd.Dir = appDir
	cmd.Env = append(os.Environ(), "WARP_DESCRIBE=1", "PORT="+strconv.Itoa(port), "HOST=127.0.0.1")
	out := &cappedBuffer{max: describeMax, over: cancel}
	cmd.Stdout, cmd.Stderr = out, raw(stderr)
	cmd.WaitDelay = time.Second
	if runtime.GOOS == "windows" {
		cmd.Cancel = func() error { stopGroup(cmd); return nil }
		err = startGroup(cmd)
		if err == nil {
			err = cmd.Wait()
			stopGroup(cmd)
		}
	} else {
		err = cmd.Run()
	}
	show := func() {
		b := out.buf.Bytes()[:min(out.buf.Len(), shownMax)]
		if len(b) > 0 {
			stderr.Write(b)
			if b[len(b)-1] != '\n' {
				io.WriteString(stderr, "\n")
			}
		}
	}
	switch {
	case ctx.Err() != nil:
		return description{}, ctx.Err()
	case out.full:
		return description{}, outputError{"the app printed more than 8 MB where its description should be; make sure nothing but Warp writes to standard output when WARP_DESCRIBE is set"}
	case errors.Is(run.Err(), context.DeadlineExceeded):
		show()
		return description{}, errDescribeTimeout
	case err != nil:
		show()
		return description{}, errNoDescription
	case out.buf.Len() == 0:
		return description{}, errSilent
	}
	d, err := parseDescription(out.buf.Bytes())
	if err != nil {
		show()
		start := out.buf.Bytes()[:min(out.buf.Len(), 60)]
		for !utf8.Valid(start) {
			start = start[:len(start)-1]
		}
		return description{}, outputError{fmt.Sprintf("the app's standard output was not its description (it starts with %s); make sure nothing else prints there when WARP_DESCRIBE is set", strconv.Quote(string(start)))}
	}
	return d, nil
}

// writeAPI writes the client generated from d to the app's apiTypes, unless
// the file holds those bytes already, so the page dev server does not reload
// for nothing; it says whether it wrote. The file is written beside and
// renamed into place, so it is never read half-written.
func writeAPI(appDir string, d description) (bool, error) {
	src, err := generate(d)
	if err != nil {
		return false, err
	}
	file := filepath.Join(appDir, apiTypes)
	if old, err := os.ReadFile(file); err == nil && bytes.Equal(old, src) {
		return false, nil
	}
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, fmt.Errorf("cannot make %s (%v); make the app's folder writable", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".api.ts.*")
	if err != nil {
		return false, fmt.Errorf("cannot write in %s (%v); make it writable", dir, err)
	}
	_, err = tmp.Write(src)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return false, fmt.Errorf("cannot write %s (%v); make it writable", file, err)
	}
	return true, nil
}

// generatedHeader starts the file; clientCode is the part of it that does
// not depend on the app: the error class and the function every route sends
// its request with.
const generatedHeader = `// Generated by weft gen from the description the app's Go code prints; do not edit it.
// weft dev writes it again after each Go change, and weft build before the pages.
// Requests go to the pages' own origin, under what setBase names; an API on another origin than the pages is not supported yet.
`

const clientCode = `
/** Every rejection of an api function is an ApiError. From the server: its HTTP status and the error shape's code, message and fields. Without an answer: status 0, with code network when the request could not be sent, or bad_request when the arguments would reach another route or be misread. cause holds the error behind it. */
export class ApiError extends Error {
  status: number
  code: string
  fields: Record<string, string>

  constructor(status: number, code: string, message: string, fields: Record<string, string> = {}, cause?: unknown) {
    super(message, cause === undefined ? undefined : { cause })
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = fields
  }
}

let base = ''

/** Puts url in front of every request's path: a path prefix or an absolute URL of the pages' own origin, or, for a script or a test that calls fetch outside a browser, the API's address. An API on another origin than the pages is not supported yet: a browser sends it no session cookie. */
export function setBase(url: string): void {
  base = url.replace(/\/+$/, '')
}

/** The ApiError for arguments that would reach another route, or that the server would misread; no request is sent. */
function refuse(message: string, fields: Record<string, string> = {}, cause?: unknown): ApiError {
  return new ApiError(0, 'bad_request', message, fields, cause)
}

/** Refuses a parameter that has no value to send: undefined, null, or a number that is not finite (NaN, Infinity). */
function given(where: string, value: unknown): void {
  if (value === undefined || value === null || (typeof value === 'number' && !Number.isFinite(value))) {
    throw refuse(` + "`" + `The ${where} is ${String(value)}; give it a value.` + "`" + `)
  }
}

/** One path parameter, encoded. One that is empty, "." or ".." (or only dots) would reach another route, so it is refused, and so is one with no value or that is not well-formed text. */
function segment(name: string, value: string | number | boolean): string {
  given(` + "`" + `${name} in the address` + "`" + `, value)
  const text = String(value)
  if (/^\.*$/.test(text)) throw refuse(` + "`" + `The ${name} in the address cannot be empty, "." or "..".` + "`" + `)
  try {
    return encodeURIComponent(text)
  } catch {
    throw refuse(` + "`" + `The ${name} in the address is not well-formed text.` + "`" + `)
  }
}

/** A {name...} path parameter: its segments, each encoded and checked as segment does. */
function segments(name: string, value: string | number | boolean): string {
  return String(value).split('/').map((part) => segment(name, part)).join('/')
}

/** The query string for query. An undefined or null value is left out, at the top and inside a list or a filter, and so is a filter whose value is ''; a list is repeated, and a filter map is written name[key]=value. */
function search(query: Record<string, string | number | boolean | (string | null | undefined)[] | Record<string, string | null | undefined> | null | undefined> = {}): string {
  const params = new URLSearchParams()
  for (const [name, value] of Object.entries(query)) {
    if (value === undefined || value === null) continue
    if (Array.isArray(value)) {
      for (const item of value) {
        if (item !== undefined && item !== null) params.append(name, item)
      }
    } else if (typeof value === 'object') {
      for (const [key, item] of Object.entries(value)) {
        if (key === '' || /[[\]]/.test(key)) throw refuse('A filter name cannot be empty or contain [ or ].')
        if (item !== undefined && item !== null && item !== '') params.append(` + "`" + `${name}[${key}]` + "`" + `, item)
      }
    } else {
      given(` + "`" + `${name} in the query` + "`" + `, value)
      params.append(name, String(value))
    }
  }
  const text = params.toString()
  return text === '' ? '' : ` + "`" + `?${text}` + "`" + `
}

/** body as JSON. A number JSON cannot carry (NaN, an infinity, a bigint) and an undefined in a list, which JSON.stringify writes as null or cannot write, are refused on their field, named as the server names fields (the keys of objects joined by dots, a list's index left out), so the server never reads them as null. */
function json(body: unknown): string {
  const paths = new WeakMap<object, string>()
  try {
    return JSON.stringify(body, function (this: unknown, key: string, value: unknown) {
      const holder = paths.get(this as object) ?? ''
      const path = key === '' || Array.isArray(this) ? holder : holder === '' ? key : ` + "`" + `${holder}.${key}` + "`" + `
      if (typeof value === 'bigint' || (typeof value === 'number' && !Number.isFinite(value))) {
        throw refuse('1 field has the wrong type.', { [path]: 'Send a number.' })
      }
      if (value === undefined && Array.isArray(this)) throw refuse('1 field has the wrong type.', { [path]: 'Send a value, not null.' })
      if (typeof value === 'object' && value !== null) paths.set(value, path)
      return value
    })
  } catch (error) {
    if (error instanceof ApiError) throw error
    throw refuse('The body cannot be written as JSON; its cause says why.', {}, error)
  }
}

/** Sends one request, with body as JSON when given, and reads the answer as JSON unless the route answers nothing. */
async function send<T>(method: string, path: string, options: { body?: unknown; none?: boolean } = {}): Promise<T> {
  const init: { method: string; credentials: 'same-origin'; headers?: Record<string, string>; body?: string } = { method, credentials: 'same-origin' }
  if ('body' in options) {
    init.headers = { 'Content-Type': 'application/json' }
    init.body = json(options.body)
  }
  let res: Response
  try {
    res = await fetch(base + path, init)
  } catch (error) {
    throw new ApiError(0, 'network', error instanceof Error ? error.message : String(error), {}, error)
  }
  if (!res.ok) throw await failure(res)
  if (options.none || res.status === 204) return undefined as T
  try {
    return (await res.json()) as T
  } catch (error) {
    throw new ApiError(res.status, 'http', 'The answer was not JSON.', {}, error)
  }
}

/** The ApiError for an answer that is not a success: from the error shape, or from the status when the body is not that shape. */
async function failure(res: Response): Promise<ApiError> {
  const shape: unknown = await res.json().catch(() => undefined)
  const error = typeof shape === 'object' && shape !== null ? (shape as { error?: unknown }).error : undefined
  if (typeof error === 'object' && error !== null) {
    const { code, message, fields } = error as { code?: unknown; message?: unknown; fields?: unknown }
    if (typeof code === 'string' && typeof message === 'string') {
      return new ApiError(res.status, code, message, typeof fields === 'object' && fields !== null ? (fields as Record<string, string>) : {})
    }
  }
  return new ApiError(res.status, 'http', res.statusText || String(res.status))
}
`

const fieldRulesCode = `
/** The rules of one field that @weft/ui's Form checks in the browser, and the kind of value it holds, so a form knows what control to draw. */
export interface FieldRules {
  kind: 'string' | 'number' | 'boolean' | 'list' | 'record' | 'object' | 'unknown'
  required?: boolean
  min?: number
  max?: number
  email?: boolean
  url?: boolean
  enum?: string[]
  /** A time ('date' is a date alone, midnight in UTC, shown and entered as written; 'datetime' an instant, shown and entered in the browser's time zone and sent in UTC) or an uploaded file ('image' or 'file'). */
  format?: 'date' | 'datetime' | 'image' | 'file'
  /** The allowed MIME types for an 'image' or 'file' field, comma-separated. */
  accept?: string
  /** The upload route (POST /api/files/<table>/<field>) for an 'image' or 'file' field. */
  upload?: string
  /** null is the field's empty value: a pointer in Go, so an emptied control sends null, which clears it. */
  nullable?: boolean
}
`

// ownTypeNames are the type names the generated file declares or uses
// itself, which an app's type may not have.
var ownTypeNames = map[string]bool{
	"ApiError": true, "FieldRules": true, "Partial": true, "Promise": true, "Record": true, "Response": true,
}

// reservedTypeNames are the names TypeScript refuses for an interface, or
// misreads where one is used as a type: ECMAScript's reserved words, those
// strict mode reserves, TypeScript's predefined types, and its type
// operators.
var reservedTypeNames = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`await break case catch class const continue debugger default delete do else enum export
		extends false finally for function if import in instanceof new null return super switch this throw true try typeof var
		void while with yield
		implements interface let package private protected public static
		any bigint boolean never number object string symbol undefined unknown
		infer keyof readonly unique`) {
		reservedTypeNames[w] = true
	}
}

// objectMembers are the properties every JavaScript object has. TypeScript
// checks an optional property of one of these names against the object's
// own, so an optional field or a query parameter named so refuses every
// value; a required field of that name compiles, in a type's output or a whole body; a partial body makes every field optional.
var objectMembers = map[string]bool{
	"constructor": true, "toString": true, "toLocaleString": true, "valueOf": true, "hasOwnProperty": true,
	"isPrototypeOf": true, "propertyIsEnumerable": true,
}

// paramReserved are the names a path parameter cannot keep in TypeScript:
// JavaScript's reserved words, and the names a route's function uses inside
// it, which a parameter of that name would hide.
var paramReserved = map[string]bool{
	"body": true, "query": true, "send": true, "search": true, "segment": true, "segments": true, "refuse": true,
	"encodeURIComponent": true, "String": true,
	"arguments": true, "eval": true, "undefined": true, "await": true, "break": true, "case": true, "catch": true,
	"class": true, "const": true, "continue": true, "debugger": true, "default": true, "delete": true, "do": true,
	"else": true, "enum": true, "export": true, "extends": true, "false": true, "finally": true, "for": true,
	"function": true, "if": true, "implements": true, "import": true, "in": true, "instanceof": true,
	"interface": true, "let": true, "new": true, "null": true, "package": true, "private": true, "protected": true,
	"public": true, "return": true, "static": true, "super": true, "switch": true, "this": true, "throw": true,
	"true": true, "try": true, "typeof": true, "var": true, "void": true, "while": true, "with": true, "yield": true,
}

// apiModule is one module's routes as api has them.
type apiModule struct {
	name   string // as the description has it; "" for the routes outside one
	key    string // its name in api
	routes []routeInfo
	keys   []string
}

// generate writes the TypeScript client of an app from its description: an
// interface per type, api.<module>.<name>() for each typed route, and the
// rules of each type a route takes as its body. The same description gives
// the same bytes. A module or route name TypeScript cannot use, two that
// become one, and a type named as one the file uses itself are errors.
func generate(d description) ([]byte, error) {
	// A partial body makes every field optional, so a field named as an
	// Object member breaks there as an optional one does.
	partial := map[string]bool{}
	for _, r := range d.Routes {
		if r.Typed && r.Partial && r.Body != "" {
			partial[r.Body] = true
		}
	}
	for _, t := range d.Types {
		if ownTypeNames[t.Name] {
			return nil, fmt.Errorf("the type %s (%s) has a name the generated file uses itself; rename the Go type", t.Name, t.Go)
		}
		if reservedTypeNames[t.Name] {
			return nil, fmt.Errorf("the type %s (%s) has a name TypeScript reserves; rename the Go type", t.Name, t.Go)
		}
		for _, f := range t.Fields {
			if partial[t.Name] && objectMembers[f.Name] {
				return nil, fmt.Errorf("the field %s.%s has the name of a property every JavaScript object has, which TypeScript then cannot check where a route takes %s as a partial body; give it another json name", t.Name, f.Name, t.Name)
			}
			if f.Optional && objectMembers[f.Name] {
				return nil, fmt.Errorf("the optional field %s.%s has the name of a property every JavaScript object has, which TypeScript then cannot check; make it required or give it another json name", t.Name, f.Name)
			}
		}
	}
	modules, err := apiModules(d.Routes)
	if err != nil {
		return nil, err
	}

	var b strings.Builder
	b.WriteString(generatedHeader)
	b.WriteString(clientCode)

	seenGo := map[string]bool{}
	for _, t := range d.Types {
		b.WriteString("\n")
		isInput := seenGo[t.Go]
		if isInput {
			fmt.Fprintf(&b, "/** %s as a route takes it: without its readonly fields. */\n", comment(t.Go))
		} else {
			fmt.Fprintf(&b, "/** %s */\n", comment(t.Go))
		}
		seenGo[t.Go] = true
		if len(t.Fields) == 0 {
			fmt.Fprintf(&b, "export interface %s {}\n", t.Name)
			continue
		}
		fmt.Fprintf(&b, "export interface %s {\n", t.Name)
		for _, f := range t.Fields {
			opt := ""
			if f.Optional {
				opt = "?"
			}
			ts := enumTS(f.TS, f.Rules, true)
			if isInput && (f.Format == "image" || f.Format == "file") {
				if strings.HasSuffix(ts, " | null") {
					ts = "{ id: number } | null"
				} else {
					ts = "{ id: number }"
				}
			}
			fmt.Fprintf(&b, "  %s%s: %s\n", key(f.Name), opt, ts)
		}
		b.WriteString("}\n")
	}

	b.WriteString("\n/** The app's API: a function for each route, by module and name. Every failure is an ApiError, including when nothing could be sent. */\n")
	if len(modules) == 0 {
		b.WriteString("export const api = {}\n")
	} else {
		b.WriteString("export const api = {\n")
		for _, m := range modules {
			fmt.Fprintf(&b, "  %s: {\n", m.key)
			for i, r := range m.routes {
				writeRoute(&b, m.keys[i], r)
			}
			writeModuleUploads(&b, m)
			b.WriteString("  },\n")
		}
		b.WriteString("}\n")
	}

	b.WriteString(fieldRulesCode)
	writeSchema(&b, d)
	return []byte(b.String()), nil
}

// apiModules groups the typed routes by module, in the order each module
// first appears, and names each module and route as api has them.
func apiModules(routes []routeInfo) ([]*apiModule, error) {
	var modules []*apiModule
	byName := map[string]*apiModule{}
	byKey := map[string]*apiModule{}
	for _, r := range routes {
		if !r.Typed {
			continue
		}
		m := byName[r.Module]
		if m == nil {
			m = &apiModule{name: r.Module, key: "app"}
			if r.Module != "" {
				m.key = camel(r.Module)
				if why, digit := notIdent(m.key); why != "" {
					fix := "rename the module to letters, digits and _"
					if digit {
						fix = "rename the module so it starts with a letter"
					}
					if m.key == "" {
						return nil, fmt.Errorf("module %q becomes nothing, since it is only _, - and .; %s", r.Module, fix)
					}
					return nil, fmt.Errorf("module %q becomes api.%s, which TypeScript cannot use as a name since %s; %s", r.Module, m.key, why, fix)
				}
			}
			if other := byKey[m.key]; other != nil {
				first, second := other, m
				if second.name == "" {
					first, second = second, first
				}
				if first.name == "" {
					return nil, fmt.Errorf("the routes outside any module and module %q both become api.app; rename the module", second.name)
				}
				return nil, fmt.Errorf("modules %q and %q both become api.%s; rename one", other.name, m.name, m.key)
			}
			byName[r.Module], byKey[m.key] = m, m
			modules = append(modules, m)
		}
		where := fmt.Sprintf("of module %q", r.Module)
		if r.Module == "" {
			where = "outside any module"
		}
		k := camel(r.Name)
		if why, digit := notIdent(k); why != "" {
			fix := "give it a warp.Name of letters, digits and _"
			if digit {
				fix = "give it a warp.Name that starts with a letter"
			}
			if k == "" {
				return nil, fmt.Errorf("route %q %s becomes nothing, since it is only _, - and .; %s", r.Name, where, fix)
			}
			return nil, fmt.Errorf("route %q %s becomes %s, which TypeScript cannot use as a name since %s; %s", r.Name, where, k, why, fix)
		}
		if err := checkParams(r, where); err != nil {
			return nil, err
		}
		for _, q := range r.Query {
			if objectMembers[q.Name] {
				return nil, fmt.Errorf("route %q %s has the query parameter %s, the name of a property every JavaScript object has, which TypeScript then cannot check; give it another query name", r.Name, where, q.Name)
			}
		}
		if i := slices.Index(m.keys, k); i >= 0 {
			return nil, fmt.Errorf("routes %q and %q %s both become %s; give one a warp.Name", m.routes[i].Name, r.Name, where, k)
		}
		m.routes = append(m.routes, r)
		m.keys = append(m.keys, k)
	}
	return modules, nil
}

// wildcards returns the path's wildcards, in order, as {name} or {name...}
// are written: each one's name and whether it takes the rest of the path.
// {$} is left out.
func wildcards(path string) (names []string, rest []bool) {
	for {
		open := strings.IndexByte(path, '{')
		if open < 0 {
			return names, rest
		}
		end := strings.IndexByte(path[open:], '}')
		if end < 0 {
			return names, rest
		}
		wild := path[open+1 : open+end]
		path = path[open+end+1:]
		if wild == "$" {
			continue
		}
		names = append(names, strings.TrimSuffix(wild, "..."))
		rest = append(rest, strings.HasSuffix(wild, "..."))
	}
}

// paramIdent is a path parameter's name in TypeScript: as it is, with _
// after a name it cannot keep.
func paramIdent(name string) string {
	if paramReserved[name] || !isIdent(name) {
		return name + "_"
	}
	return name
}

// checkParams refuses a route two of whose path parameters become one name.
func checkParams(r routeInfo, where string) error {
	names, _ := wildcards(r.Path)
	seen := map[string]string{}
	for _, n := range names {
		id := paramIdent(n)
		if other, ok := seen[id]; ok {
			return fmt.Errorf("route %q %s has the path parameters {%s} and {%s}, which both become %s in TypeScript; rename one", r.Name, where, other, n, id)
		}
		seen[id] = n
	}
	return nil
}

// writeRoute writes one route's function: its path parameters in path
// order, then its body, then its query as one object.
func writeRoute(b *strings.Builder, name string, r routeInfo) {
	types := map[string]string{}
	for _, p := range r.PathParams {
		types[p.Name] = enumTS(p.TS, p.Rules, false)
	}
	var params []string
	var path strings.Builder // a template literal's text
	hasParams := false
	rest := r.Path
	for {
		open := strings.IndexByte(rest, '{')
		end := strings.IndexByte(rest[max(open, 0):], '}')
		if open < 0 || end < 0 {
			path.WriteString(templateText(rest))
			break
		}
		end += open
		path.WriteString(templateText(rest[:open]))
		wild := rest[open+1 : end]
		rest = rest[end+1:]
		if wild == "$" {
			continue
		}
		many := strings.HasSuffix(wild, "...")
		wild = strings.TrimSuffix(wild, "...")
		ident := paramIdent(wild)
		ts := types[wild]
		if ts == "" {
			ts = "string"
		}
		params = append(params, ident+": "+ts)
		hasParams = true
		if many {
			fmt.Fprintf(&path, "${segments(%s, %s)}", quote(wild), ident)
		} else {
			fmt.Fprintf(&path, "${segment(%s, %s)}", quote(wild), ident)
		}
	}
	if r.Body != "" {
		if r.Partial {
			params = append(params, "body: Partial<"+r.Body+">")
		} else {
			params = append(params, "body: "+r.Body)
		}
	}
	if len(r.Query) > 0 {
		fields := make([]string, len(r.Query))
		for i, q := range r.Query {
			fields[i] = key(q.Name) + "?: " + enumTS(q.TS, q.Rules, false)
		}
		params = append(params, "query?: { "+strings.Join(fields, "; ")+" }")
		path.WriteString("${search(query)}")
		hasParams = true
	}

	out := "void"
	if r.Output != nil {
		out = r.Output.TS
		if r.Output.List {
			if strings.Contains(out, " | ") {
				out = "(" + out + ")"
			}
			out += "[]"
		}
	}
	pathExpr := quote(r.Path)
	if hasParams {
		pathExpr = "`" + path.String() + "`"
	}
	var options []string
	if r.Body != "" {
		options = append(options, "body")
	}
	if r.Output == nil {
		options = append(options, "none: true")
	}
	call := fmt.Sprintf("send(%s, %s", quote(r.Method), pathExpr)
	if len(options) > 0 {
		call += ", { " + strings.Join(options, ", ") + " }"
	}
	call += ")"

	doc := r.Method + " " + r.Path
	if r.Permission != "" {
		doc += " (" + r.Permission + ")"
	}
	fmt.Fprintf(b, "    /** %s */\n", comment(doc))
	fmt.Fprintf(b, "    async %s(%s): Promise<%s> {\n", name, strings.Join(params, ", "), out)
	fmt.Fprintf(b, "      return %s\n", call)
	b.WriteString("    },\n")
}

// writeModuleUploads writes an uploads map on api.<module> when any route in
// the module has RouteInfo.Uploads and no route in the module is named
// "uploads".
func writeModuleUploads(b *strings.Builder, m *apiModule) {
	if slices.Contains(m.keys, "uploads") {
		return
	}
	uploads := map[string]string{}
	for _, r := range m.routes {
		for k, v := range r.Uploads {
			uploads[k] = v
		}
	}
	if len(uploads) == 0 {
		return
	}
	keys := make([]string, 0, len(uploads))
	for k := range uploads {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, literalKey(k)+": "+quote(uploads[k]))
	}
	fmt.Fprintf(b, "    uploads: { %s },\n", strings.Join(parts, ", "))
}

// writeSchema writes the rules of each type some route takes as its body, in
// the description's order of types.
func writeSchema(b *strings.Builder, d description) {
	bodies := map[string]bool{}
	routeUploads := map[string]map[string]string{}
	routeConflicts := map[string]map[string]bool{}
	for _, r := range d.Routes {
		if r.Typed && r.Body != "" {
			bodies[r.Body] = true
			for k, u := range r.Uploads {
				if routeUploads[r.Body] == nil {
					routeUploads[r.Body] = map[string]string{}
					routeConflicts[r.Body] = map[string]bool{}
				}
				if prev, ok := routeUploads[r.Body][k]; ok && prev != u {
					routeConflicts[r.Body][k] = true
				} else {
					routeUploads[r.Body][k] = u
				}
			}
		}
	}
	var types []typeInfo
	for _, t := range d.Types {
		if bodies[t.Name] {
			types = append(types, t)
			delete(bodies, t.Name)
		}
	}
	b.WriteString("\n/** The rules of each type a route takes as its body, by the type's name and then the field's, for a form to check before it sends. unique, and every rule of a nested type, are checked by the server only, and arrive as its field errors. */\n")
	if len(types) == 0 {
		b.WriteString("export const schema = {}\n")
		return
	}
	b.WriteString("export const schema: {\n")
	for _, t := range types {
		fmt.Fprintf(b, "  %s: { [K in keyof %s]-?: FieldRules }\n", key(t.Name), t.Name)
	}
	b.WriteString("} = {\n")
	for _, t := range types {
		fmt.Fprintf(b, "  %s: {\n", literalKey(t.Name))
		for _, f := range t.Fields {
			if f.Readonly {
				continue
			}
			if f.Upload == "" && !routeConflicts[t.Name][f.Name] {
				f.Upload = routeUploads[t.Name][f.Name]
			}
			fmt.Fprintf(b, "    %s: { %s },\n", literalKey(f.Name), strings.Join(fieldRules(f), ", "))
		}
		b.WriteString("  },\n")
	}
	b.WriteString("}\n")
}

// fieldRules is a field's entry in schema: its kind, its format for a date,
// datetime, image or file (with accept, max and upload for an image or file),
// then the rules Form checks, in the tag's order, then nullable for a pointer,
// whose emptied control a Form sends as null. unique, which only the database
// can check, date, which the format says, and a rule weft does not know are
// left out.
func fieldRules(f fieldInfo) []string {
	entries := []string{"kind: " + quote(kind(f.TS))}
	if f.Format == "date" || f.Format == "datetime" || f.Format == "image" || f.Format == "file" {
		entries = append(entries, "format: "+quote(f.Format))
	}
	if f.Accept != "" {
		entries = append(entries, "accept: "+quote(f.Accept))
	}
	if f.Max > 0 {
		entries = append(entries, "max: "+strconv.FormatInt(f.Max, 10))
	}
	if f.Upload != "" {
		entries = append(entries, "upload: "+quote(f.Upload))
	}
	for _, r := range f.Rules {
		switch r.Name {
		case "required", "email", "url":
			entries = append(entries, r.Name+": true")
		case "min", "max":
			if n, err := strconv.ParseFloat(r.Arg, 64); err == nil {
				entries = append(entries, r.Name+": "+strconv.FormatFloat(n, 'f', -1, 64))
			}
		case "enum":
			var values []string
			for _, v := range strings.Split(r.Arg, "|") {
				if v != "" {
					values = append(values, quote(v))
				}
			}
			if len(values) > 0 {
				entries = append(entries, "enum: ["+strings.Join(values, ", ")+"]")
			}
		}
	}
	if strings.HasSuffix(f.TS, " | null") {
		entries = append(entries, "nullable: true") // a pointer, which null clears
	}
	return entries
}

// enumTS refines a string or number TypeScript type with an enum rule into a
// literal union of its values ('draft' | 'live' or 1 | 2 | 3), keeping | null
// for a pointer. On a struct field that is not required and not a pointer, the
// server accepts and answers the zero value (the empty string or 0), so it is
// included first.
func enumTS(ts string, rules []ruleInfo, field bool) string {
	nullable := strings.HasSuffix(ts, " | null")
	base := strings.TrimSuffix(ts, " | null")
	if base != "string" && base != "number" {
		return ts
	}
	required := false
	for _, r := range rules {
		if r.Name == "required" {
			required = true
		}
	}
	for _, r := range rules {
		if r.Name != "enum" {
			continue
		}
		var literals []string
		for _, v := range strings.Split(r.Arg, "|") {
			if v == "" {
				continue
			}
			if base == "string" {
				literals = append(literals, quote(v))
			} else if n, err := strconv.ParseFloat(v, 64); err == nil {
				literals = append(literals, strconv.FormatFloat(n, 'f', -1, 64))
			} else {
				return ts
			}
		}
		if len(literals) == 0 {
			continue
		}
		if field && !required && !nullable {
			zero := "''"
			if base == "number" {
				zero = "0"
			}
			if !slices.Contains(literals, zero) {
				literals = append([]string{zero}, literals...)
			}
		}
		union := strings.Join(literals, " | ")
		if nullable {
			return union + " | null"
		}
		return union
	}
	return ts
}

// kind is the kind of value a field of TypeScript type ts holds, for a form
// to choose its control.
func kind(ts string) string {
	ts = strings.TrimSuffix(ts, " | null")
	switch {
	case ts == "string", ts == "number", ts == "boolean", ts == "unknown":
		return ts
	case strings.HasSuffix(ts, "[]"):
		return "list"
	case strings.HasPrefix(ts, "Record<"):
		return "record"
	}
	return "object"
}

// camel writes a module or route name in camelCase: the parts between _, -
// and . joined, each after the first with a capital.
func camel(name string) string {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == '-' || r == '.' })
	for i := 1; i < len(parts); i++ {
		r, size := utf8.DecodeRuneInString(parts[i])
		parts[i] = string(unicode.ToUpper(r)) + parts[i][size:]
	}
	return strings.Join(parts, "")
}

// notIdent says why s is not a name in JavaScript, "" when it is one, and
// whether that is because it starts with a digit.
func notIdent(s string) (why string, digit bool) {
	if s == "" {
		return "it is empty", false
	}
	for i, r := range s {
		switch {
		case unicode.IsLetter(r) || r == '_' || r == '$':
		case unicode.IsDigit(r) && i == 0:
			return "it starts with a digit", true
		case unicode.IsDigit(r):
		case r == ' ':
			return "it has a space", false
		default:
			return "it has " + strconv.Quote(string(r)), false
		}
	}
	return "", false
}

// isIdent reports whether s is a name in JavaScript: a letter, _ or $, then
// letters, digits, _ and $. A reserved word is one too, as a property name.
func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if !(unicode.IsLetter(r) || r == '_' || r == '$' || i > 0 && unicode.IsDigit(r)) {
			return false
		}
	}
	return true
}

// key is a property name: as it is when it is a name, quoted otherwise.
func key(s string) string {
	if isIdent(s) {
		return s
	}
	return quote(s)
}

// literalKey is a property name in an object literal: as key writes it,
// and __proto__, which there would set the object's prototype, as a computed
// key.
func literalKey(s string) string {
	if s == "__proto__" {
		return "['__proto__']"
	}
	return key(s)
}

// quote writes s as a TypeScript string in single quotes.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range s {
		switch {
		case r == '\\' || r == '\'':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r < 0x20 || r == 0x2028 || r == 0x2029:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('\'')
	return b.String()
}

// templateText writes s as the text of a template literal.
func templateText(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "`", "\\`")
	return strings.ReplaceAll(s, "${", `\${`)
}

// comment makes s safe inside a /** */ comment.
func comment(s string) string { return strings.ReplaceAll(s, "*/", `*\/`) }
