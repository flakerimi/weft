package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"math"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// weft scaffold <name> <field[:type[:modifier...]]>... [--plural <word>] [--api]
// writes one resource: app/<plural>/ (the model, its six routes through
// data.Resource, and a story test over HTTP), its line in app/modules.go
// and, unless --api, its table and record pages, then runs weft gen.

const scaffoldUsage = "usage is weft scaffold <name> <field[:type[:modifier...]]>... [--plural <word>] [--api]."

// scaffoldHelp is what --help says after the usage line.
const scaffoldHelp = `
Types (written, never guessed; none is string):
  string, text, email, url   text; text is searched only, the rest sorted and searched
  int, float                 int64, float64; sorted
  bool                       sorted and filtered
  enum=a,b                   one of the choices, comma-separated; sorted and filtered
  date, datetime             time.Time, RFC 3339 in JSON, a pointer unless required; sorted
  image, file                *data.File, uploaded to /api/files/<plural>/<field>; image takes PNG, JPEG, GIF and WebP
  belongs_to                 <name>_id (int64, or *int64 with :nullable) + *data.Ref, targeting <plural>;
                             sorted and filtered; required by default
  many_to_many               <singular>_ids ([]int64) + <plural> ([]data.Ref), targeting <plural>
  has_many                   <singular>_ids ([]int64, readonly), targeting <plural>
Modifiers, after the type in any order:
  nullable    a pointer, which may be null (not on has_many or many_to_many)
  required    not on bool, has_many, many_to_many, or with nullable
  unique      not on bool, text, date, datetime, image, file, or relations
  min=N max=N characters for text, the value for int and float, max=5MB or 500KB for image and file
  public      on image and file: served without signing in
  accept=a|b  on file: allowed MIME types, separated by |
Flags:
  --plural <word>  the plural, for the package app/<plural>, the table and /api/<plural>
  --api            write only the Go, not the pages
A wrong argument is one sentence and exit 2; a type of a later release, an
existing file, or an app/modules.go it cannot edit is one sentence and exit 1.
Nothing is written then. https://weft.base.al/docs/reference/scaffold
`

// scaffoldSpec is what the command line asks for.
type scaffoldSpec struct {
	Name, Plural string
	Fields       []scaffoldField
	API          bool
}

// scaffoldField is one field: its snake_case name, its type (string, text,
// email, url, int, float, bool, date, datetime, image, file or enum), whether
// it may be null (the modifier nullable), the enum's choices, and its
// modifiers. Min, Max and Accept are as written, "" when not given.
type scaffoldField struct {
	Name, Type               string
	Null                     bool
	Choices                  []string
	Required, Unique, Public bool
	Min, Max, Accept         string
	TargetTable              string
	HasManyFK                string
}

func (f scaffoldField) targetTable() string {
	if f.TargetTable != "" {
		return f.TargetTable
	}
	if f.Type == "belongs_to" {
		return pluralOf(f.Name)
	}
	return pluralOf(singularOf(f.Name))
}

// scaffoldError is a refusal: one sentence without "weft scaffold: " in
// front, and the exit code.
type scaffoldError struct {
	code int
	msg  string
}

func refuse(code int, format string, args ...any) *scaffoldError {
	return &scaffoldError{code: code, msg: fmt.Sprintf(format, args...)}
}

var (
	snakeName     = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	choiceRe      = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	textTypes     = map[string]bool{"string": true, "text": true, "email": true, "url": true}
	scalarTypes   = []string{"string", "text", "email", "url", "int", "float", "bool", "date", "datetime", "image", "file"}
	relationTypes = map[string]bool{"belongs_to": true, "has_many": true, "many_to_many": true}
	// scaffoldReserved are the names of Weft's own packages and folders in an
	// app, which a resource's package or folder would collide with.
	scaffoldReserved = []string{"data", "auth", "warp", "app", "web", "test", "main"}
	// scaffoldPaths are the last segments of Warp's own routes under /api:
	// the live stream's and the files'. (auth is refused as a name above.)
	scaffoldPaths = []string{"live", "files"}
	// takenTypes are type names Weft's modules or the generated client have,
	// which a resource's type, or its Input twin, would collide with.
	takenTypes = map[string]bool{
		"User": true, "Login": true, "Setup": true, "Record": true, "Query": true, "List": true, "ID": true,
		"Message": true, "ApiError": true, "FieldRules": true, "Partial": true, "Promise": true, "Response": true,
	}
	// storyNames are the identifiers the story test uses, which the package's
	// name would hide.
	storyNames = []string{"http", "filepath", "slices", "strconv", "testing", "time", "authtest", "warptest", "sqlite",
		"start", "idsOf", "idOf", "upload", "c", "t", "l", "tc", "first", "second", "changed", "shown", "left", "anon", "name", "r", "e", "got", "out", "v"}
	// stdlibPackages are standard library packages a resource's package
	// would hide or be mistaken for, in the files weft scaffold writes and
	// in an author's own beside them.
	stdlibPackages = map[string]bool{
		"bytes": true, "context": true, "errors": true, "fmt": true, "io": true, "log": true, "math": true, "net": true,
		"os": true, "path": true, "regexp": true, "sort": true, "strconv": true, "strings": true, "sync": true, "time": true,
		"url": true, "json": true, "sql": true, "embed": true, "maps": true, "unicode": true, "reflect": true, "runtime": true,
		"http": true, "httptest": true, "filepath": true, "slices": true, "testing": true,
	}
	futureTypes = map[string]string{
		"json":       "which lands in Weft 0.6.0 (W7)",
		"translated": "which lands in Weft 0.6.0 (W7)",
	}
)

var irregularSingulars = map[string]string{
	"people":      "person",
	"children":    "child",
	"men":         "man",
	"women":       "woman",
	"quizzes":     "quiz",
	"leaves":      "leaf",
	"knives":      "knife",
	"lives":       "life",
	"wives":       "wife",
	"wolves":      "wolf",
	"series":      "series",
	"news":        "news",
	"equipment":   "equipment",
	"species":     "species",
	"information": "information",
	"staff":       "staff",
}

func singularOf(name string) string {
	head, word := "", name
	if i := strings.LastIndexByte(name, '_'); i >= 0 {
		head, word = name[:i+1], name[i+1:]
	}
	if s, ok := irregularSingulars[word]; ok {
		return head + s
	}
	switch {
	case len(word) > 3 && strings.HasSuffix(word, "ies"):
		return head + word[:len(word)-3] + "y"
	case len(word) > 3 && (strings.HasSuffix(word, "ches") || strings.HasSuffix(word, "shes")):
		return head + word[:len(word)-2]
	case len(word) > 2 && (strings.HasSuffix(word, "ses") || strings.HasSuffix(word, "xes") || strings.HasSuffix(word, "zes")):
		return head + word[:len(word)-2]
	case len(word) > 1 && strings.HasSuffix(word, "s"):
		return head + word[:len(word)-1]
	}
	return name
}

// irregular are the plurals the four rules do not make.
var irregular = map[string]string{
	"person": "people", "child": "children", "man": "men", "woman": "women", "quiz": "quizzes",
	"leaf": "leaves", "knife": "knives", "life": "lives", "wife": "wives", "wolf": "wolves",
	"series": "series", "news": "news", "equipment": "equipment", "species": "species",
	"information": "information", "staff": "staff",
}

// pluralOf is the plural of a snake_case name, made of its last word: the
// table above, then a consonant and y to ies, s, x, z, ch and sh to es, and
// any other with s. It is the same every time; --plural overrides it.
func pluralOf(name string) string {
	head, word := "", name
	if i := strings.LastIndexByte(name, '_'); i >= 0 {
		head, word = name[:i+1], name[i+1:]
	}
	if p, ok := irregular[word]; ok {
		return head + p
	}
	switch {
	case len(word) > 1 && strings.HasSuffix(word, "y") && !strings.ContainsRune("aeiou", rune(word[len(word)-2])):
		return head + word[:len(word)-1] + "ies"
	case strings.HasSuffix(word, "s"), strings.HasSuffix(word, "x"), strings.HasSuffix(word, "z"),
		strings.HasSuffix(word, "ch"), strings.HasSuffix(word, "sh"):
		return head + word + "es"
	}
	return head + word + "s"
}

// initialisms are written in capitals in a Go name, as Go writes them.
var initialisms = map[string]string{"id": "ID", "url": "URL", "api": "API", "http": "HTTP", "ip": "IP", "uuid": "UUID", "html": "HTML", "json": "JSON", "sql": "SQL"}

// pascal is a snake_case name as a Go type or field name: line_item is
// LineItem, site_url SiteURL.
func pascal(name string) string {
	var b strings.Builder
	for _, w := range strings.Split(name, "_") {
		if w == "" {
			continue
		}
		if up, ok := initialisms[w]; ok {
			b.WriteString(up)
			continue
		}
		b.WriteString(strings.ToUpper(w[:1]) + w[1:])
	}
	return b.String()
}

// human is a snake_case name as words: published_at is "published at".
func human(name string) string {
	return strings.Join(strings.FieldsFunc(name, func(r rune) bool { return r == '_' }), " ")
}

// capital is s with its first letter in capitals.
func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func scaffoldCmd(args []string, stdout, stderr io.Writer) int {
	spec, perr := parseScaffold(args)
	if perr != nil {
		if perr.code == 0 { // --help
			fmt.Fprintln(stdout, strings.ToUpper(scaffoldUsage[:1])+scaffoldUsage[1:])
			fmt.Fprint(stdout, scaffoldHelp)
			return 0
		}
		fmt.Fprintf(stderr, "weft scaffold: %s\n", perr.msg)
		return perr.code
	}
	appDir, err := findApp(".")
	if err != nil {
		fmt.Fprintln(stderr, "weft scaffold: "+errNoApp)
		return 1
	}
	plan, err := planScaffold(appDir, spec)
	if err != nil {
		fmt.Fprintf(stderr, "weft scaffold: %s\n", err)
		return 1
	}
	if _, err := ensure(appDir, stdout, stderr); err != nil {
		return fail(stderr, "scaffold", err)
	}
	if err := writePlan(appDir, plan); err != nil {
		fmt.Fprintf(stderr, "weft scaffold: %s\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Scaffolded %s as %s:\n", spec.Name, spec.Plural)
	for _, f := range plan.files {
		if f.note != "" {
			fmt.Fprintf(stdout, "  %s (%s)\n", f.path, f.note)
		} else {
			fmt.Fprintf(stdout, "  %s\n", f.path)
		}
	}
	if !plan.auth {
		fmt.Fprintf(stdout, "weft scaffold: app/modules.go lists no auth module, so the routes of %s are open to anyone; to guard them, add auth.Module() and give data.Resource data.PerAction(auth.Per(%q)).\n", spec.Plural, spec.Plural)
	}
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	defer stop()
	if code := gen(ctx, nil, stdout, stderr); code != 0 {
		fmt.Fprintf(stderr, "weft scaffold: the files above are written, and weft gen did not finish; fix what it says and run weft gen.\n")
		return code
	}
	return 0
}

// parseScaffold reads the command line. A nil error with code 0 is never
// returned; --help is a scaffoldError with code 0.
func parseScaffold(args []string) (scaffoldSpec, *scaffoldError) {
	var spec scaffoldSpec
	fl := flag.NewFlagSet("scaffold", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	plural := fl.String("plural", "", "the plural, when the pluralizer's is not the one")
	api := fl.Bool("api", false, "write only the Go")
	var words []string
	for {
		if err := fl.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return spec, &scaffoldError{}
			}
			return spec, refuse(2, "%v; %s", err, scaffoldUsage)
		}
		if fl.NArg() == 0 {
			break
		}
		words = append(words, fl.Arg(0))
		args = fl.Args()[1:]
	}
	spec.API = *api
	if len(words) == 0 {
		return spec, refuse(2, "give a resource name and at least one field; %s", scaffoldUsage)
	}
	spec.Name = words[0]
	if !snakeName.MatchString(spec.Name) {
		return spec, refuse(2, "%q is not a resource name; use a lowercase letter, then lowercase letters, digits and _, such as line_item.", spec.Name)
	}
	if len(words) == 1 {
		return spec, refuse(2, "give at least one field after %s, such as name:string; %s", spec.Name, scaffoldUsage)
	}
	spec.Plural = pluralOf(spec.Name)
	if *plural != "" {
		if !snakeName.MatchString(*plural) {
			return spec, refuse(2, "--plural %q is not a name; use a lowercase letter, then lowercase letters, digits and _, such as line_items.", *plural)
		}
		spec.Plural = *plural
	}
	for _, n := range []string{spec.Name, spec.Plural} {
		if slices.Contains(scaffoldReserved, n) {
			return spec, refuse(2, "%q is a name Weft uses in an app (%s); choose another.", n, strings.Join(scaffoldReserved, ", "))
		}
	}
	// A resource's routes are under /api/<plural>, where Warp's own are.
	if slices.Contains(scaffoldPaths, spec.Plural) {
		return spec, refuse(2, "a resource named %s would have its routes at /api/%s, which are Warp's own (%s); give another plural with --plural.", spec.Plural, spec.Plural, "/api/"+strings.Join(scaffoldPaths, ", /api/"))
	}
	if pascal(spec.Name) == "Module" {
		return spec, refuse(2, "%q would make the type Module, the name of the func Module() the package has; choose another name, such as unit.", spec.Name)
	}
	if takenTypes[pascal(spec.Name)] {
		return spec, refuse(2, "%q would make the type %s, which Weft's own modules or the generated client use already; choose another name.", spec.Name, pascal(spec.Name))
	}
	if spec.Plural == "users" {
		return spec, refuse(2, "%q is the table auth keeps its users in; give another with --plural.", spec.Plural)
	}
	if token.IsKeyword(spec.Plural) || types.Universe.Lookup(spec.Plural) != nil {
		return spec, refuse(2, "%q is a word Go keeps for itself, so it cannot name the package app/%s; give another with --plural.", spec.Plural, spec.Plural)
	}
	if stdlibPackages[spec.Plural] {
		return spec, refuse(2, "%q is a package of Go's standard library, which the files weft scaffold writes may import; give another with --plural.", spec.Plural)
	}
	if slices.Contains(storyNames, spec.Plural) {
		return spec, refuse(2, "%q is a name the test weft scaffold writes uses for something else; give another with --plural.", spec.Plural)
	}
	goNames := map[string]string{"ID": "id", "CreatedAt": "created_at", "UpdatedAt": "updated_at", "Record": "data.Record"}
	jsonNames := map[string]string{"id": "id", "created_at": "created_at", "updated_at": "updated_at"}
	seen := map[string]bool{}
	hasText := false
	for _, arg := range words[1:] {
		f, err := parseField(arg)
		if err != nil {
			return spec, err
		}
		if seen[f.Name] {
			return spec, refuse(2, "field %q is given twice; give each field once.", f.Name)
		}
		seen[f.Name] = true
		for _, jn := range f.claimedJSONNames() {
			if other, ok := jsonNames[jn]; ok {
				return spec, refuse(2, "fields %q and %q would both use the JSON key %q; rename one.", other, f.Name, jn)
			}
			jsonNames[jn] = f.Name
		}
		for _, gn := range f.claimedGoNames() {
			if other, ok := goNames[gn]; ok {
				return spec, refuse(2, "fields %q and %q would both be the Go field %s; rename one.", other, f.Name, gn)
			}
			goNames[gn] = f.Name
		}
		if textTypes[f.Type] || f.Type == "enum" {
			hasText = true
		}
		spec.Fields = append(spec.Fields, f)
	}
	if !hasText {
		return spec, refuse(2, "resource %q has no text field to name its records in /all; add one, such as name:string.", spec.Name)
	}
	return spec, nil
}

// parseField reads one name[:type[:modifier...]].
func parseField(arg string) (scaffoldField, *scaffoldError) {
	var f scaffoldField
	if strings.Contains(arg, "(") {
		return f, refuse(2, "write enum choices separated by commas after enum=, as in status:enum=draft,live.")
	}
	// A ? is a pattern to zsh, so it only arrives quoted: one form, the modifier.
	if strings.Contains(arg, "?") {
		return f, refuse(2, "write a field that may be null with the modifier nullable, as in sale:float:nullable.")
	}
	parts := strings.Split(arg, ":")
	f.Name, f.Type = parts[0], "string"
	for i, part := range parts {
		if strings.Contains(part, "|") && !(i >= 2 && strings.HasPrefix(part, "accept=")) {
			return f, refuse(2, "write enum choices separated by commas after enum=, as in status:enum=draft,live.")
		}
	}
	if !snakeName.MatchString(f.Name) {
		return f, refuse(2, "%q is not a field name; use a lowercase letter, then lowercase letters, digits and _, such as published_at.", f.Name)
	}
	switch f.Name {
	case "id", "created_at", "updated_at":
		return f, refuse(2, "field %q comes from data.Record, which every model embeds; leave it out.", f.Name)
	case "actions":
		return f, refuse(2, "field %q is the key DataTable gives its column of row actions; rename it.", f.Name)
	case "constructor":
		return f, refuse(2, "field %q has the name of a property every JavaScript object has, which the generated client cannot check; rename it.", f.Name)
	}
	mods := parts[1:]
	if len(parts) > 1 {
		f.Type, mods = parts[1], parts[2:]
		if rest, ok := strings.CutPrefix(f.Type, "enum="); ok {
			f.Type = "enum"
			if rest == "" {
				return f, refuse(2, "field %q has enum= with no choices; write them separated by commas, as in %s:enum=draft,live.", f.Name, f.Name)
			}
			for _, c := range strings.Split(rest, ",") {
				switch {
				case c == "":
					return f, refuse(2, "field %q has an empty choice in enum=%s; write them separated by single commas, as in %s:enum=draft,live.", f.Name, rest, f.Name)
				case !choiceRe.MatchString(c):
					return f, refuse(2, "field %q has the choice %q; write each choice with letters, digits, _, - and . only.", f.Name, c)
				case slices.Contains(f.Choices, c):
					return f, refuse(2, "field %q has the choice %q twice; give each choice once.", f.Name, c)
				}
				f.Choices = append(f.Choices, c)
			}
		} else if why, ok := futureTypes[f.Type]; ok {
			return f, refuse(1, "field %q has type %q, %s; use a scalar type for now.", f.Name, f.Type, why)
		} else if f.Type == "enum" || (!slices.Contains(scalarTypes, f.Type) && !relationTypes[f.Type]) {
			return f, refuse(2, "field %q has the type %q, which weft scaffold does not know; use string, text, email, url, int, float, bool, date, datetime, image, file, enum=a,b, belongs_to, has_many or many_to_many.", f.Name, f.Type)
		}
	}
	a := "a " + f.Type
	if f.Type == "enum" || f.Type == "email" || f.Type == "int" || f.Type == "image" {
		a = "an " + f.Type
	}
	given := map[string]bool{}
	for _, m := range mods {
		name, value, hasValue := strings.Cut(m, "=")
		if given[name] {
			return f, refuse(2, "field %q has the modifier %q twice; give it once.", f.Name, name)
		}
		given[name] = true
		switch {
		case m == "required":
			if f.Type == "bool" {
				return f, refuse(2, "field %q is a bool, which is always true or false, so it cannot be required; remove :required.", f.Name)
			}
			if f.Type == "has_many" || f.Type == "many_to_many" {
				return f, refuse(2, "field %q is %s, and required is not for %s; remove :required.", f.Name, a, f.Type)
			}
			f.Required = true
		case m == "nullable":
			if f.Type == "has_many" || f.Type == "many_to_many" {
				return f, refuse(2, "field %q is %s, which is a list and never null; remove :nullable.", f.Name, a)
			}
			f.Null = true
		case m == "unique":
			if f.Type == "bool" || f.Type == "text" || f.Type == "date" || f.Type == "datetime" || f.isFile() || relationTypes[f.Type] {
				return f, refuse(2, "field %q is %s, and unique is for string, email, url, enum, int and float; remove :unique.", f.Name, a)
			}
			f.Unique = true
		case m == "public":
			if !f.isFile() {
				return f, refuse(2, "field %q is %s, and public is for image and file; remove :public.", f.Name, a)
			}
			f.Public = true
		case name == "accept" && hasValue:
			if f.Type == "image" {
				return f, refuse(2, "field %q is an image, which accepts PNG, JPEG, GIF and WebP; remove :%s or use file.", f.Name, m)
			}
			if f.Type != "file" {
				return f, refuse(2, "field %q is %s, and accept= is for file; remove :%s.", f.Name, a, m)
			}
			if value == "" || strings.Contains(value, ",") {
				return f, refuse(2, "field %q has %s; write MIME types separated by |, such as accept=application/pdf|text/plain.", f.Name, m)
			}
			for item := range strings.SplitSeq(value, "|") {
				item = strings.TrimSpace(item)
				if item == "" || (!strings.Contains(item, "/") && item != "*") {
					return f, refuse(2, "field %q has %s; write a MIME type such as accept=application/pdf.", f.Name, m)
				}
			}
			f.Accept = value
		case (name == "min" || name == "max") && hasValue:
			if f.isFile() {
				if name == "min" {
					return f, refuse(2, "field %q is %s, and min= is for string, text, email, url, int and float; remove :%s.", f.Name, a, m)
				}
				if n, ok := parseFileByteSize(value); !ok || n <= 0 {
					return f, refuse(2, "field %q has %s; for %s, write a positive size in B, KB or MB, such as max=5MB.", f.Name, m, a)
				}
				f.Max = value
				continue
			}
			if f.Type == "bool" || f.Type == "date" || f.Type == "datetime" || f.Type == "enum" || relationTypes[f.Type] {
				return f, refuse(2, "field %q is %s, and %s= is for string, text, email, url, int and float; remove :%s.", f.Name, a, name, m)
			}
			switch {
			case textTypes[f.Type]:
				if n, err := strconv.ParseUint(value, 10, 31); err != nil {
					return f, refuse(2, "field %q has %s; for text, write a whole number of characters, 0 or more, as in %s=120.", f.Name, m, name)
				} else if n == 0 && name == "max" {
					return f, refuse(2, "field %q has max=0, which holds no text; write max=1 or more.", f.Name)
				}
			case f.Type == "int":
				if _, err := strconv.ParseInt(value, 10, 53); err != nil {
					return f, refuse(2, "field %q has %s; for an int, write a whole number, as in %s=0.", f.Name, m, name)
				}
			default:
				if v, err := strconv.ParseFloat(value, 64); err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
					return f, refuse(2, "field %q has %s; for a float, write a number, as in %s=0.5.", f.Name, m, name)
				}
			}
			if name == "min" {
				f.Min = value
			} else {
				f.Max = value
			}
		default:
			return f, refuse(2, "field %q has the modifier %q; use required, nullable, unique, min=N or max=N.", f.Name, m)
		}
	}
	if f.Required && f.Null {
		return f, refuse(2, "field %q is nullable, which may be empty, so it cannot be required; remove :nullable or :required.", f.Name)
	}
	if f.Type == "belongs_to" && !f.Null {
		f.Required = true
	}
	// A time that is not required is a pointer, so an emptied control
	// clears it, rather than sending year 1. An image or file is always
	// *data.File.
	if (f.isTime() || f.isFile()) && !f.Required {
		f.Null = true
	}
	if f.Type == "enum" && f.Unique && len(f.Choices) < 2 {
		return f, refuse(2, "field %q is a unique enum with one choice, so only one record could have it; give two choices or more, or remove :unique.", f.Name)
	}
	if !f.isFile() && f.Min != "" && f.Max != "" {
		lo, _ := strconv.ParseFloat(f.Min, 64)
		hi, _ := strconv.ParseFloat(f.Max, 64)
		if lo > hi {
			return f, refuse(2, "field %q has min=%s above max=%s; make min the smaller.", f.Name, f.Min, f.Max)
		}
	}
	// The story test uploads a file to the field: there must be one it takes.
	if f.isFile() {
		_, _, size, ok := f.fileSample()
		if !ok {
			return f, refuse(2, "field %q accepts %s, a type weft scaffold has no sample file of for the story test; scaffold it without accept= and add the tag in model.go, or write the model by hand.", f.Name, f.Accept)
		}
		if f.Max != "" {
			if n, _ := parseFileByteSize(f.Max); n < int64(size) {
				return f, refuse(2, "field %q has max=%s, below the %d B of the smallest sample file the story test uploads; scaffold it without max= and add the tag in model.go, or write the model by hand.", f.Name, f.Max, size)
			}
		}
	}
	// The story test makes records of the field: there must be values to.
	if _, ok := f.samples(); !ok {
		switch {
		case f.Type == "email":
			return f, refuse(2, "field %q is an email with max=%s, which no address fits; raise max.", f.Name, f.Max)
		case f.Type == "url":
			return f, refuse(2, "field %q is a url with max=%s, which no web address fits; raise max.", f.Name, f.Max)
		case f.Unique:
			return f, refuse(2, "field %q is unique between min=%s and max=%s, which leaves too few values for two records; widen them.", f.Name, f.Min, f.Max)
		default:
			return f, refuse(2, "field %q is required between min=%s and max=%s, where 0 counts as empty; widen them.", f.Name, f.Min, f.Max)
		}
	}
	return f, nil
}

// isTime reports whether the field is a date or a datetime.
func (f scaffoldField) isTime() bool { return f.Type == "date" || f.Type == "datetime" }

// isFile reports whether the field is an image or a file.
func (f scaffoldField) isFile() bool { return f.Type == "image" || f.Type == "file" }

func parseFileByteSize(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	upper := strings.ToUpper(s)
	mult := int64(1)
	switch {
	case strings.HasSuffix(upper, "MB"):
		mult = 1 << 20
		s = strings.TrimSpace(s[:len(s)-2])
	case strings.HasSuffix(upper, "KB"):
		mult = 1 << 10
		s = strings.TrimSpace(s[:len(s)-2])
	case strings.HasSuffix(upper, "B"):
		s = strings.TrimSpace(s[:len(s)-1])
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 || n > (1<<62)/mult {
		return 0, false
	}
	return n * mult, true
}

// goType is the field's Go type.
func (f scaffoldField) goType() string {
	switch f.Type {
	case "image", "file":
		return "*data.File"
	case "belongs_to":
		if f.Null {
			return "*int64"
		}
		return "int64"
	case "many_to_many", "has_many":
		return "[]int64"
	}
	t := map[string]string{"int": "int64", "float": "float64", "bool": "bool", "date": "time.Time", "datetime": "time.Time"}[f.Type]
	if t == "" {
		t = "string"
	}
	if f.Null {
		return "*" + t
	}
	return t
}

func (f scaffoldField) jsonName() string {
	switch f.Type {
	case "belongs_to":
		return f.Name + "_id"
	case "many_to_many", "has_many":
		return singularOf(f.Name) + "_ids"
	}
	return f.Name
}

func (f scaffoldField) goName() string {
	switch f.Type {
	case "belongs_to":
		return pascal(f.Name) + "ID"
	case "many_to_many", "has_many":
		return pascal(singularOf(f.Name)) + "IDs"
	}
	return pascal(f.Name)
}

func (f scaffoldField) claimedGoNames() []string {
	switch f.Type {
	case "belongs_to":
		return []string{pascal(f.Name) + "ID", pascal(f.Name)}
	case "many_to_many":
		return []string{pascal(singularOf(f.Name)) + "IDs", pascal(pluralOf(singularOf(f.Name)))}
	case "has_many":
		return []string{pascal(singularOf(f.Name)) + "IDs"}
	}
	return []string{pascal(f.Name)}
}

func (f scaffoldField) claimedJSONNames() []string {
	switch f.Type {
	case "belongs_to":
		return []string{f.Name + "_id", f.Name}
	case "many_to_many":
		return []string{singularOf(f.Name) + "_ids", pluralOf(singularOf(f.Name))}
	case "has_many":
		return []string{singularOf(f.Name) + "_ids"}
	}
	return []string{f.Name}
}

// rules is the field's warp tag: required, date, email or url, enum, min,
// max and unique, in that order (or readonly for has_many). For image and
// file fields, max= lives in the data tag rather than the warp tag.
func (f scaffoldField) rules() []string {
	if f.Type == "has_many" {
		return []string{"readonly"}
	}
	var r []string
	if f.Required {
		r = append(r, "required")
	}
	if f.Type == "date" {
		r = append(r, "date")
	}
	if f.Type == "email" || f.Type == "url" {
		r = append(r, f.Type)
	}
	if f.Type == "enum" {
		r = append(r, "enum="+strings.Join(f.Choices, "|"))
	}
	if !f.isFile() {
		if f.Min != "" {
			r = append(r, "min="+f.Min)
		}
		if f.Max != "" {
			r = append(r, "max="+f.Max)
		}
	}
	if f.Unique {
		r = append(r, "unique")
	}
	return r
}

// listTags is the field's data tag: every scalar but text is sorted on, text
// is searched, enum and bool are filtered on, and image and file carry their
// accept=, max= and public options.
func (f scaffoldField) listTags() string {
	switch f.Type {
	case "image", "file":
		parts := []string{f.Type}
		if f.Accept != "" {
			parts = append(parts, "accept="+f.Accept)
		}
		if f.Max != "" {
			parts = append(parts, "max="+f.Max)
		}
		if f.Public {
			parts = append(parts, "public")
		}
		return strings.Join(parts, ",")
	case "belongs_to":
		return "sort,filter,belongs_to=" + f.targetTable()
	case "many_to_many":
		return "many_to_many=" + f.targetTable()
	case "has_many":
		tag := "has_many=" + f.targetTable()
		if f.HasManyFK != "" {
			tag += ":" + f.HasManyFK
		}
		return tag
	case "string", "email", "url":
		return "sort,search"
	case "text":
		return "search"
	case "enum", "bool":
		return "sort,filter"
	}
	return "sort"
}

// tag is the field's struct tag.
func (f scaffoldField) tag() string {
	tag := fmt.Sprintf("json:%q", f.jsonName())
	if r := f.rules(); len(r) > 0 {
		tag += fmt.Sprintf(" warp:%q", strings.Join(r, ","))
	}
	return tag + fmt.Sprintf(" data:%q", f.listTags())
}

// sample is one value of a field the story test sends: its Go literal in a
// body, as it is written in a query, and the Go condition, over expr, that is
// true when a record's field is not it.
type sample struct {
	lit, query string
	differs    func(expr string) string
}

var sampleWords = []string{"alpha", "bravo", "charlie"}

// samples are three values of the field for the story test: the first two
// records, and the change to the first. They keep its rules; a unique field's
// first two differ. ok is false when its rules leave too few.
func (f scaffoldField) samples() ([3]sample, bool) {
	var out [3]sample
	deref := func(expr string) string {
		if f.Null {
			return "*" + expr
		}
		return expr
	}
	isNil := func(expr string) string {
		if f.Null {
			return expr + " == nil || "
		}
		return ""
	}
	switch {
	case textTypes[f.Type] || f.Type == "enum":
		for i := range out {
			var s string
			if f.Type == "enum" {
				// The third, the change to the first record, is never the first.
				s = f.Choices[min(i, len(f.Choices)-1)]
			} else {
				var ok bool
				if s, ok = f.text(i); !ok {
					return out, false
				}
			}
			lit := strconv.Quote(s)
			out[i] = sample{lit: lit, query: s, differs: func(expr string) string { return isNil(expr) + deref(expr) + " != " + lit }}
		}
	case f.Type == "bool":
		for i, v := range []bool{false, true, true} {
			lit := strconv.FormatBool(v)
			out[i] = sample{lit: lit, query: lit, differs: func(expr string) string { return isNil(expr) + deref(expr) + " != " + lit }}
		}
	case f.Type == "date" || f.Type == "datetime":
		for i := range out {
			h, m, s := 0, 0, 0
			if f.Type == "datetime" {
				h, m, s = 3+i, 4, 5
			}
			text := fmt.Sprintf("2026-01-%02dT%02d:%02d:%02dZ", 2+i, h, m, s)
			goTime := fmt.Sprintf("time.Date(2026, 1, %d, %d, %d, %d, 0, time.UTC)", 2+i, h, m, s)
			out[i] = sample{lit: strconv.Quote(text), query: text, differs: func(expr string) string { return isNil(expr) + "!" + expr + ".Equal(" + goTime + ")" }}
		}
	case f.Type == "belongs_to":
		for i := range out {
			out[i] = sample{lit: "1", query: "1", differs: func(expr string) string { return isNil(expr) + deref(expr) + " != 1" }}
		}
	case f.Type == "many_to_many" || f.Type == "has_many":
		for i := range out {
			out[i] = sample{lit: "[]int64{}", query: "", differs: func(expr string) string { return "len(" + expr + ") != 0" }}
		}
	case f.isFile():
		for i := range out {
			v := fmt.Sprintf("up%d_%s", i, f.Name)
			out[i] = sample{
				lit:     fmt.Sprintf("map[string]any{\"id\": %s.ID}", v),
				query:   "",
				differs: func(expr string) string { return expr + " == nil || " + expr + ".ID != " + v + ".ID" },
			}
		}
	default:
		nums := f.numbers()
		if len(nums) == 0 || f.Unique && len(nums) < 2 {
			return out, false
		}
		for i := range out {
			lit := strconv.FormatFloat(nums[i%len(nums)], 'g', -1, 64)
			out[i] = sample{lit: lit, query: lit, differs: func(expr string) string { return isNil(expr) + deref(expr) + " != " + lit }}
		}
	}
	return out, true
}

// text is the i-th text value of a text field within its min and max: a
// word, or an email or web address made from it, each starting with its own
// letter, so the three differ and none holds another's.
func (f scaffoldField) text(i int) (string, bool) {
	w := sampleWords[i]
	var forms []string
	switch f.Type {
	case "email":
		forms = []string{w + "@example.com", w[:1] + "@x.io", w[:1] + "@x"}
	case "url":
		forms = []string{"https://example.com/" + w, "http://x.io/" + w[:1], "http://" + w[:1]}
	default:
		forms = []string{w}
		if f.Max != "" {
			if n, _ := strconv.Atoi(f.Max); n < len(w) {
				forms = []string{w[:n]}
			}
		}
	}
	for _, s := range forms {
		if f.Max != "" {
			if n, _ := strconv.Atoi(f.Max); len(s) > n {
				continue
			}
		}
		if f.Min != "" {
			if n, _ := strconv.Atoi(f.Min); len(s) < n {
				pad := strings.Repeat("x", n-len(s))
				if at := strings.IndexByte(s, '@'); at >= 0 {
					s = s[:at] + pad + s[at:]
				} else {
					s += pad
				}
			}
		}
		return s, true
	}
	return "", false
}

// numbers are the values a number field's samples take, in order: from its
// min, small whole ones, and down from its max, kept within both, without 0
// when it is required (0 is empty), and once each.
func (f scaffoldField) numbers() []float64 {
	lo, hi := math.Inf(-1), math.Inf(1)
	var cands []float64
	if f.Min != "" {
		lo, _ = strconv.ParseFloat(f.Min, 64)
		cands = append(cands, lo, lo+1, lo+2)
	}
	cands = append(cands, 1, 2, 3)
	if f.Max != "" {
		hi, _ = strconv.ParseFloat(f.Max, 64)
		cands = append(cands, hi, hi-1, hi-2)
	}
	if f.Type == "float" && f.Min != "" && f.Max != "" {
		cands = append(cands, (lo+hi)/2, lo+(hi-lo)/4)
	}
	var out []float64
	for _, v := range cands {
		if v < lo || v > hi || f.Required && v == 0 || slices.Contains(out, v) {
			continue
		}
		if f.Type == "int" && v != math.Trunc(v) {
			continue
		}
		out = append(out, v)
	}
	return out
}

// plannedFile is one file weft scaffold writes, with what is said of it.
type plannedFile struct {
	path string // slash-separated, from the app's folder
	data []byte
	note string
}

// scaffoldPlan is everything weft scaffold writes, made and checked before
// any of it is.
type scaffoldPlan struct {
	spec  scaffoldSpec
	files []plannedFile
	auth  bool // app/modules.go lists auth.Module()
}

// planScaffold checks the app and makes every file: nothing is written. It
// refuses a resource whose package, pages or islands are there already, and
// an app/modules.go it cannot add the module to.
func planScaffold(appDir string, s scaffoldSpec) (*scaffoldPlan, error) {
	p := &scaffoldPlan{spec: s}
	pkg := "app/" + s.Plural
	if _, err := os.Stat(filepath.Join(appDir, filepath.FromSlash(pkg))); err == nil {
		return nil, fmt.Errorf("%s already exists; remove it by hand or choose another resource name.", pkg)
	}
	r := newResource(s)
	if !s.API {
		for _, rel := range []string{"web/pages/" + s.Plural, "web/pages/" + s.Plural + ".vue", "web/components/" + r.Table + ".vue", "web/components/" + r.View + ".vue"} {
			if _, err := os.Stat(filepath.Join(appDir, filepath.FromSlash(rel))); err == nil {
				return nil, fmt.Errorf("%s already exists; move it away, choose another resource name, or give --api to write only the Go.", rel)
			}
		}
	}
	module, err := appModule(appDir)
	if err != nil {
		return nil, err
	}
	r.Module = module
	src, err := os.ReadFile(filepath.Join(appDir, "app", "modules.go"))
	if err != nil {
		return nil, errors.New("app/modules.go is missing; make it as weft create does, with a func Modules() []warp.Module, then run weft scaffold again.")
	}
	modules, hasAuth, used, err := addModule(src, module+"/"+pkg, s.Plural)
	if err != nil {
		return nil, err
	}
	r.ModuleName = used
	r.TargetAPIs = namedModules(appDir)
	r.API = camel(used) // weft gen names the client's group by the module
	if err := checkRelationTargets(appDir, src, &s, r); err != nil {
		return nil, err
	}
	p.spec = s
	p.auth, r.Auth = hasAuth, hasAuth

	for _, f := range []struct {
		name string
		make func() ([]byte, error)
	}{
		{"model.go", r.model},
		{"routes.go", r.routes},
		{s.Plural + "_test.go", r.story},
	} {
		b, err := f.make()
		if err != nil {
			return nil, fmt.Errorf("the %s it would write does not format (%v); this is a bug in weft, so report it with the command you ran.", f.name, err)
		}
		p.files = append(p.files, plannedFile{path: pkg + "/" + f.name, data: b})
	}
	p.files = append(p.files, plannedFile{path: "app/modules.go", data: modules, note: used + ".Module() added"})
	if !s.API {
		p.files = append(p.files,
			plannedFile{path: "web/components/" + r.Table + ".vue", data: []byte(r.tableVue())},
			plannedFile{path: "web/components/" + r.View + ".vue", data: []byte(r.viewVue())},
			plannedFile{path: "web/pages/" + s.Plural + "/index.vue", data: []byte(r.indexVue())},
			plannedFile{path: "web/pages/" + s.Plural + "/[id].vue", data: []byte(r.recordVue())},
		)
	}
	return p, nil
}

// writePlan writes the plan's files: the new ones first, app/modules.go
// last, so an app is never left listing a module that is not there.
func writePlan(appDir string, p *scaffoldPlan) error {
	var modules *plannedFile
	for i, f := range p.files {
		if f.path == "app/modules.go" {
			modules = &p.files[i]
			continue
		}
		target := filepath.Join(appDir, filepath.FromSlash(f.path))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("cannot make the folder of %s (%v); make the app's folder writable and run weft scaffold again.", f.path, err)
		}
		if err := os.WriteFile(target, f.data, 0o644); err != nil {
			return fmt.Errorf("cannot write %s (%v); make the app's folder writable and run weft scaffold again.", f.path, err)
		}
	}
	if modules != nil {
		file := filepath.Join(appDir, "app", "modules.go")
		info, err := os.Stat(file)
		if err != nil {
			return fmt.Errorf("app/modules.go went missing while weft scaffold ran (%v); put it back and add %s.Module() to it by hand.", err, p.spec.Plural)
		}
		if err := os.WriteFile(file, modules.data, info.Mode().Perm()); err != nil {
			return fmt.Errorf("cannot write app/modules.go (%v); add %s.Module() to it by hand.", err, p.spec.Plural)
		}
	}
	return nil
}

var moduleLine = regexp.MustCompile(`(?m)^module\s+("[^"]+"|\S+)`)

// appModule is the module path go.mod names.
func appModule(appDir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(appDir, "go.mod"))
	if err != nil {
		return "", errors.New("go.mod is missing; run weft scaffold in an app weft create made.")
	}
	m := moduleLine.FindSubmatch(b)
	if m == nil {
		return "", errors.New("go.mod has no module line; write one, as in module myapp, then run weft scaffold again.")
	}
	return strings.Trim(string(m[1]), `"`), nil
}

const (
	authPackage = "github.com/flakerimi/weft/warp/auth"
	dataPackage = "github.com/flakerimi/weft/warp/data"
)

// addModule returns app/modules.go with the import of importPath and
// name.Module() at the end of the list Modules returns, the rest of the file
// as it was, and whether the list has auth.Module(). The edit is made in the
// text, at the places the syntax tree gives, and formatted, so every comment
// stays where it was.
func addModule(src []byte, importPath, name string) (out []byte, hasAuth bool, used string, err error) {
	const noList = "app/modules.go has no func Modules() []warp.Module returning a []warp.Module{...} list; write the modules as weft create does, then run weft scaffold again."
	fset := token.NewFileSet()
	f, perr := parser.ParseFile(fset, "app/modules.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if perr != nil {
		return nil, false, "", fmt.Errorf("app/modules.go does not parse (%v); fix it, then run weft scaffold again.", perr)
	}
	local := map[string]string{} // import path to the name the file uses
	taken := map[string]bool{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		n := path.Base(p)
		if imp.Name != nil {
			n = imp.Name.Name
		}
		taken[n] = true
		local[p] = n
	}
	// A resource may share its name with a package the file imports already
	// (events, live, mail and the other modules of Warp, for one): its own
	// package is then imported as <name>app.
	alias := ""
	if taken[name] {
		alias = name + "app"
		if taken[alias] {
			return nil, false, "", fmt.Errorf("app/modules.go imports packages named %s and %s already; choose another resource name, or give another with --plural.", name, alias)
		}
		name = alias
	}
	list := moduleList(f, local[warpPackage])
	if list == nil {
		return nil, false, "", errors.New(noList)
	}
	lists := func(pkg string) bool {
		return slices.ContainsFunc(list.Elts, func(e ast.Expr) bool { return isModuleCall(e, local[pkg]) })
	}
	if !lists(dataPackage) {
		return nil, false, "", errors.New("app/modules.go does not list data.Module(), which keeps the records; add it first in Modules(), import a database driver in main.go as weft create's template does, then run weft scaffold again.")
	}

	// The edits, by byte offset, made from the last to the first.
	type edit struct {
		at   int
		text string
	}
	var edits []edit
	off := func(p token.Pos) int { return fset.Position(p).Offset }
	line := func(p token.Pos) int { return fset.Position(p).Line }
	call := name + ".Module()"
	rbrace := off(list.Rbrace)
	switch {
	case len(list.Elts) == 0:
		edits = append(edits, edit{rbrace, call})
	case line(list.Elts[len(list.Elts)-1].End()) == line(list.Rbrace):
		end := off(list.Elts[len(list.Elts)-1].End())
		if i := bytes.IndexByte(src[end:rbrace], ','); i >= 0 {
			edits = append(edits, edit{end + i + 1, " " + call})
		} else {
			edits = append(edits, edit{end, ", " + call})
		}
	default:
		start := bytes.LastIndexByte(src[:rbrace], '\n') + 1
		edits = append(edits, edit{start, "\t\t" + call + ",\n"})
	}
	quoted := strconv.Quote(importPath)
	if alias != "" {
		quoted = alias + " " + quoted
	}
	var last *ast.GenDecl
	for _, d := range f.Decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.IMPORT {
			last = g
		}
	}
	switch {
	case last == nil:
		edits = append(edits, edit{off(f.Name.End()), "\n\nimport " + quoted})
	case last.Lparen.IsValid():
		start := bytes.LastIndexByte(src[:off(last.Rparen)], '\n') + 1
		if line(last.Rparen) == line(last.Lparen) {
			edits = append(edits, edit{off(last.Rparen), "; " + quoted})
		} else {
			edits = append(edits, edit{start, "\t" + quoted + "\n"})
		}
	default:
		// import "x" // a comment: into a group, the comment kept on its line.
		end := off(last.End())
		eol := bytes.IndexByte(src[end:], '\n')
		if eol < 0 {
			eol = len(src) - end
		}
		edits = append(edits, edit{end + eol, "\n\t" + quoted + "\n)"}, edit{off(last.Specs[0].Pos()), "(\n\t"})
	}
	slices.SortFunc(edits, func(a, b edit) int { return b.at - a.at })
	out = slices.Clone(src)
	for _, e := range edits {
		out = slices.Insert(out, e.at, []byte(e.text)...)
	}
	formatted, err := format.Source(out)
	if err != nil {
		return nil, false, "", fmt.Errorf("app/modules.go could not take %s (%v); add it to the list by hand, then run weft gen.", call, err)
	}
	return formatted, lists(authPackage), name, nil
}

// isModuleList says whether lit is []warp.Module{...}, warp under the name
// the file imports it by.
func isModuleList(lit *ast.CompositeLit, warpName string) bool {
	arr, ok := lit.Type.(*ast.ArrayType)
	if !ok || arr.Len != nil {
		return false
	}
	sel, ok := arr.Elt.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && warpName != "" && x.Name == warpName && sel.Sel.Name == "Module"
}

type targetSampleField struct {
	name string
	lit  string
}

func checkRelationTargets(appDir string, modulesSrc []byte, s *scaffoldSpec, r *resource) error {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "app/modules.go", modulesSrc, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	local := map[string]string{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		n := path.Base(p)
		if imp.Name != nil {
			n = imp.Name.Name
		}
		local[n] = p
	}
	listed := map[string]bool{}
	hasAuth := false
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != "Modules" || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Module" {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); ok && local[x.Name] != "" {
				listed[x.Name] = true
				if local[x.Name] == authPackage {
					hasAuth = true
				}
			}
			return true
		})
	}
	// Map singular and default-plural names to listed module packages so resources
	// scaffolded with --plural (e.g. brand --plural makers) resolve properly.
	bySingular := map[string]string{}
	for pkg := range listed {
		if pkg == "data" || pkg == "auth" {
			continue
		}
		if sing := inspectModelSingular(appDir, pkg); sing != "" {
			bySingular[sing] = pkg
			bySingular[pluralOf(sing)] = pkg
		}
	}
	resolveTarget := func(defaultTarget, singular string) (string, bool) {
		if listed[defaultTarget] {
			return defaultTarget, true
		}
		if pkg, ok := bySingular[singular]; ok && listed[pkg] {
			return pkg, true
		}
		if pkg, ok := bySingular[defaultTarget]; ok && listed[pkg] {
			return pkg, true
		}
		return defaultTarget, false
	}

	r.TargetBodies = map[string]string{}
	r.SeedOrder = nil
	seenSeed := map[string]bool{}
	visitingSeed := map[string]bool{}
	for i := range s.Fields {
		fld := &s.Fields[i]
		switch fld.Type {
		case "belongs_to":
			if fld.Name == "user" || pluralOf(fld.Name) == "users" {
				if !hasAuth {
					return fmt.Errorf("field %q belongs_to users, which warp/auth keeps; add auth.Module() to app/modules.go first.", fld.Name)
				}
				fld.TargetTable = "users"
				r.Fields[i].TargetTable = "users"
				if !seenSeed["users"] {
					seenSeed["users"] = true
					r.SeedOrder = append(r.SeedOrder, "users")
				}
				continue
			}
			target, ok := resolveTarget(pluralOf(fld.Name), fld.Name)
			if !ok {
				return fmt.Errorf("field %q belongs_to %s, which app/modules.go does not list; run weft scaffold %s name:string first.",
					fld.Name, target, singularOf(target))
			}
			fld.TargetTable = target
			r.Fields[i].TargetTable = target
			if err := resolveTargetSeeds(appDir, target, hasAuth, seenSeed, visitingSeed, &r.SeedOrder, r.TargetBodies); err != nil {
				return err
			}
		case "many_to_many":
			sing := singularOf(fld.Name)
			target, ok := resolveTarget(pluralOf(sing), sing)
			if !ok {
				return fmt.Errorf("field %q is many_to_many with %s, which app/modules.go does not list; run weft scaffold %s name:string first.",
					fld.Name, target, singularOf(target))
			}
			fld.TargetTable = target
			r.Fields[i].TargetTable = target
			if err := resolveTargetSeeds(appDir, target, hasAuth, seenSeed, visitingSeed, &r.SeedOrder, r.TargetBodies); err != nil {
				return err
			}
		case "has_many":
			sing := singularOf(fld.Name)
			target, ok := resolveTarget(pluralOf(sing), sing)
			fld.TargetTable = target
			r.Fields[i].TargetTable = target
			fkCol := s.Name + "_id"
			if singularOf(s.Plural) != s.Name {
				fld.HasManyFK = fkCol
				r.Fields[i].HasManyFK = fkCol
			}
			line := fmt.Sprintf("%s %s `%s`", fld.goName(), fld.goType(), fld.tag())
			if !ok {
				return fmt.Errorf("field %q is has_many with %s, which app/modules.go does not list; scaffold %s without %s:has_many first, then run weft scaffold %s name:string %s:belongs_to, then add %s to app/%s/model.go.",
					fld.Name, target, s.Name, fld.Name, singularOf(target), s.Name, line, s.Plural)
			}
			if !childModelHasFK(appDir, target, fkCol) {
				return fmt.Errorf("field %q is has_many with %s, and app/%s/model.go has no %s field; add %s:belongs_to to %s, or add %s to app/%s/model.go after %s has %s.",
					fld.Name, target, target, fkCol, s.Name, singularOf(target), line, s.Plural, target, fkCol)
			}
		}
	}
	return nil
}

func embedsDataRecord(st *ast.StructType) bool {
	if st == nil || st.Fields == nil {
		return false
	}
	for _, sf := range st.Fields.List {
		if len(sf.Names) != 0 {
			continue
		}
		sel, ok := sf.Type.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		if x, ok := sel.X.(*ast.Ident); ok && x.Name == "data" && (sel.Sel.Name == "Record" || sel.Sel.Name == "SoftRecord") {
			return true
		}
	}
	return false
}

func inspectModelSingular(appDir, pkg string) string {
	modelPath := filepath.Join(appDir, "app", pkg, "model.go")
	src, err := os.ReadFile(modelPath)
	if err != nil {
		return ""
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, modelPath, src, parser.SkipObjectResolution)
	if err != nil {
		return ""
	}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, sp := range gd.Specs {
			ts, ok := sp.(*ast.TypeSpec)
			if !ok {
				continue
			}
			if st, ok := ts.Type.(*ast.StructType); ok && ts.Name != nil && embedsDataRecord(st) {
				return toSnakeCase(ts.Name.Name)
			}
		}
	}
	return ""
}

func toSnakeCase(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(r + ('a' - 'A'))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func childModelHasFK(appDir, target, fkCol string) bool {
	modelPath := filepath.Join(appDir, "app", target, "model.go")
	src, err := os.ReadFile(modelPath)
	if err != nil {
		return true // custom module layout without app/<target>/model.go
	}
	return strings.Contains(string(src), `json:"`+fkCol+`"`)
}

func resolveTargetSeeds(appDir, target string, hasAuth bool, seen, visiting map[string]bool, order *[]string, bodies map[string]string) error {
	if seen[target] || visiting[target] {
		return nil
	}
	if target == "users" {
		if hasAuth {
			seen["users"] = true
			*order = append(*order, "users")
		}
		return nil
	}
	visiting[target] = true
	fields, err := parseTargetModelFields(appDir, target)
	if err != nil {
		return err
	}
	for _, sf := range fields {
		if sf.Type == "belongs_to" && !sf.Null && sf.TargetTable != "" {
			if err := resolveTargetSeeds(appDir, sf.TargetTable, hasAuth, seen, visiting, order, bodies); err != nil {
				return err
			}
		}
	}
	delete(visiting, target)
	if seen[target] {
		return nil
	}
	seen[target] = true
	*order = append(*order, target)
	bodies[target] = buildTargetSampleBody(fields)
	return nil
}

func buildTargetSampleBody(fields []scaffoldField) string {
	var parts []string
	hasText := false
	for _, sf := range fields {
		if sf.Type == "has_many" || sf.Type == "many_to_many" {
			continue
		}
		if sf.Type == "belongs_to" {
			if !sf.Null && sf.TargetTable != "" {
				parts = append(parts, fmt.Sprintf("%q: seed_%s.ID", sf.jsonName(), sf.TargetTable))
			}
			continue
		}
		isText := textTypes[sf.Type] || sf.Type == "enum"
		if sf.Required || (isText && !hasText) {
			samps, ok := sf.samples()
			if ok {
				parts = append(parts, fmt.Sprintf("%q: %s", sf.jsonName(), samps[0].lit))
				if isText {
					hasText = true
				}
			}
		}
	}
	if len(parts) == 0 {
		return `map[string]any{"name": "alpha"}`
	}
	return "map[string]any{" + strings.Join(parts, ", ") + "}"
}

func parseTargetModelFields(appDir, target string) ([]scaffoldField, error) {
	relPath := "app/" + target + "/model.go"
	modelPath := filepath.Join(appDir, "app", target, "model.go")
	src, err := os.ReadFile(modelPath)
	if err != nil {
		return nil, nil
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, modelPath, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, nil
	}
	var out []scaffoldField
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, sp := range gd.Specs {
			ts, ok := sp.(*ast.TypeSpec)
			if !ok || ts.Name == nil {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok || st.Fields == nil || !embedsDataRecord(st) {
				continue
			}
			typeName := ts.Name.Name
			for _, sf := range st.Fields.List {
				if len(sf.Names) == 0 || sf.Tag == nil {
					continue
				}
				goFieldName := sf.Names[0].Name
				rawTag, err := strconv.Unquote(sf.Tag.Value)
				if err != nil {
					continue
				}
				stTag := reflectStructTag(rawTag)
				jsonTag := stTag.Get("json")
				jsonName, _, _ := strings.Cut(jsonTag, ",")
				if jsonName == "" || jsonName == "-" {
					continue
				}
				warpTag := stTag.Get("warp")
				if strings.Contains(","+warpTag+",", ",readonly,") {
					continue
				}
				dataTag := stTag.Get("data")
				fld := scaffoldField{Name: jsonName}
				if _, isStar := sf.Type.(*ast.StarExpr); isStar {
					fld.Null = true
				}
				baseExpr := sf.Type
				if star, ok := baseExpr.(*ast.StarExpr); ok {
					baseExpr = star.X
				}
				switch expr := baseExpr.(type) {
				case *ast.Ident:
					switch expr.Name {
					case "string":
						fld.Type = "string"
					case "int64", "int":
						fld.Type = "int"
					case "float64":
						fld.Type = "float"
					case "bool":
						fld.Type = "bool"
					}
				case *ast.SelectorExpr:
					if x, ok := expr.X.(*ast.Ident); ok && x.Name == "time" && expr.Sel.Name == "Time" {
						fld.Type = "datetime"
					}
				}
				for part := range strings.SplitSeq(dataTag, ",") {
					part = strings.TrimSpace(part)
					if tbl, ok := strings.CutPrefix(part, "belongs_to="); ok && tbl != "" {
						fld.Type = "belongs_to"
						fld.Name = strings.TrimSuffix(jsonName, "_id")
						fld.TargetTable = tbl
					}
				}
				for part := range strings.SplitSeq(warpTag, ",") {
					part = strings.TrimSpace(part)
					switch {
					case part == "required":
						fld.Required = true
					case part == "unique":
						fld.Unique = true
					case part == "email":
						fld.Type = "email"
					case part == "url":
						fld.Type = "url"
					case strings.HasPrefix(part, "enum="):
						fld.Type = "enum"
						fld.Choices = strings.Split(strings.TrimPrefix(part, "enum="), "|")
					case strings.HasPrefix(part, "min="):
						fld.Min = strings.TrimPrefix(part, "min=")
					case strings.HasPrefix(part, "max="):
						fld.Max = strings.TrimPrefix(part, "max=")
					}
				}
				if fld.Required {
					if fld.Type == "" {
						return nil, fmt.Errorf("%s: %s.%s is required and has a type weft scaffold cannot make a sample for; remove required while scaffolding, or write the relation in model.go by hand.", relPath, typeName, goFieldName)
					}
					if fld.Type != "belongs_to" {
						if _, ok := fld.samples(); !ok {
							return nil, fmt.Errorf("%s: %s.%s is required and has rules weft scaffold cannot make a sample for; loosen them while scaffolding, or write the relation in model.go by hand.", relPath, typeName, goFieldName)
						}
					}
				}
				if fld.Type != "" {
					out = append(out, fld)
				}
			}
			return out, nil
		}
	}
	return out, nil
}

type reflectStructTag string

func (tag reflectStructTag) Get(key string) string {
	v, _ := tag.Lookup(key)
	return v
}

func (tag reflectStructTag) Lookup(key string) (value string, ok bool) {
	for tag != "" {
		i := 0
		for i < len(tag) && tag[i] == ' ' {
			i++
		}
		tag = tag[i:]
		if tag == "" {
			break
		}
		i = 0
		for i < len(tag) && tag[i] > ' ' && tag[i] != ':' && tag[i] != '"' && tag[i] != 0x7f {
			i++
		}
		if i == 0 || i+1 >= len(tag) || tag[i] != ':' || tag[i+1] != '"' {
			break
		}
		name := string(tag[:i])
		tag = tag[i+1:]
		i = 1
		for i < len(tag) && tag[i] != '"' {
			if tag[i] == '\\' {
				i++
			}
			i++
		}
		if i >= len(tag) {
			break
		}
		qvalue := string(tag[:i+1])
		tag = tag[i+1:]
		if key == name {
			value, err := strconv.Unquote(qvalue)
			if err != nil {
				break
			}
			return value, true
		}
	}
	return "", false
}

// moduleNameRe finds what a module's Name returns, as weft scaffold writes it.
var moduleNameRe = regexp.MustCompile(`(?m)^func \([^)]*\) Name\(\) string \{\s*return "([^"]+)"\s*\}`)

// namedModules gives, for each package folder under app/ whose module names
// itself otherwise than its folder (events as eventsapp), the folder and the
// client's group of that name. weft gen names a group by the module's own
// Name, whatever app/modules.go imports the package as, so a relation to
// such a resource reads api.eventsapp.
func namedModules(appDir string) map[string]string {
	out := map[string]string{}
	folders, _ := os.ReadDir(filepath.Join(appDir, "app"))
	for _, d := range folders {
		if !d.IsDir() {
			continue
		}
		files, _ := filepath.Glob(filepath.Join(appDir, "app", d.Name(), "*.go"))
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			src, err := os.ReadFile(file)
			if err != nil {
				continue
			}
			if m := moduleNameRe.FindSubmatch(src); m != nil && string(m[1]) != d.Name() {
				out[d.Name()] = camel(string(m[1]))
			}
		}
	}
	return out
}
