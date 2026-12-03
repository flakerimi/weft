package main

import (
	"bytes"
	"fmt"
	"go/format"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func scaffold(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(append([]string{"scaffold"}, args...), &out, &errb)
	return code, out.String(), errb.String()
}

// The pluralizer is a table and four rules, the same every time; the last
// word of a snake_case name is the one made plural.
func TestPluralOf(t *testing.T) {
	for in, want := range map[string]string{
		"product": "products", "person": "people", "child": "children", "category": "categories",
		"status": "statuses", "address": "addresses", "box": "boxes", "bus": "buses", "quiz": "quizzes",
		"leaf": "leaves", "knife": "knives", "life": "lives", "series": "series", "news": "news",
		"equipment": "equipment", "day": "days", "key": "keys", "story": "stories", "church": "churches",
		"wish": "wishes", "buzz": "buzzes", "line_item": "line_items", "sales_person": "sales_people",
		"order_category": "order_categories", "note": "notes", "y": "ys",
	} {
		if got := pluralOf(in); got != want {
			t.Errorf("pluralOf(%q) = %q, want %q", in, got, want)
		}
	}
}

// The spec's example: each field's Go type and its three tags, the data tag
// from the type alone.
func TestScaffoldParsesFields(t *testing.T) {
	s, err := parseScaffold([]string{"product", "name:string:required:max=120:unique", "price:float:min=0", "sale:float:nullable", "status:enum=draft,live:required"})
	if err != nil {
		t.Fatalf("parseScaffold: %v", err.msg)
	}
	if s.Name != "product" || s.Plural != "products" || s.API {
		t.Errorf("spec = %+v", s)
	}
	want := []struct{ goType, tag string }{
		{"string", `json:"name" warp:"required,max=120,unique" data:"sort,search"`},
		{"float64", `json:"price" warp:"min=0" data:"sort"`},
		{"*float64", `json:"sale" data:"sort"`},
		{"string", `json:"status" warp:"required,enum=draft|live" data:"sort,filter"`},
	}
	if len(s.Fields) != len(want) {
		t.Fatalf("fields = %+v", s.Fields)
	}
	for i, f := range s.Fields {
		if f.goType() != want[i].goType || f.tag() != want[i].tag {
			t.Errorf("field %s: %s `%s`, want %s `%s`", f.Name, f.goType(), f.tag(), want[i].goType, want[i].tag)
		}
	}
}

// Every type, nullable or not, and a field with no type, which is a string.
func TestScaffoldTypes(t *testing.T) {
	for arg, want := range map[string]struct{ goType, tag string }{
		"title":                       {"string", `json:"title" data:"sort,search"`},
		"title:string:nullable":       {"*string", `json:"title" data:"sort,search"`},
		"body:text":                   {"string", `json:"body" data:"search"`},
		"body:text:nullable:max=5000": {"*string", `json:"body" warp:"max=5000" data:"search"`},
		"body:text:max=5000:nullable": {"*string", `json:"body" warp:"max=5000" data:"search"`},
		"mail:email:required":         {"string", `json:"mail" warp:"required,email" data:"sort,search"`},
		"site:url:nullable":           {"*string", `json:"site" warp:"url" data:"sort,search"`},
		"count:int:min=-3":            {"int64", `json:"count" warp:"min=-3" data:"sort"`},
		"count:int:nullable":          {"*int64", `json:"count" data:"sort"`},
		"score:float:max=9.5":         {"float64", `json:"score" warp:"max=9.5" data:"sort"`},
		"live:bool":                   {"bool", `json:"live" data:"sort,filter"`},
		"live:bool:nullable":          {"*bool", `json:"live" data:"sort,filter"`},
		// A date or datetime that is not required is a pointer, so emptied it is null.
		"on:date":                   {"*time.Time", `json:"on" warp:"date" data:"sort"`},
		"on:date:required":          {"time.Time", `json:"on" warp:"required,date" data:"sort"`},
		"at:datetime":               {"*time.Time", `json:"at" data:"sort"`},
		"at:datetime:nullable":      {"*time.Time", `json:"at" data:"sort"`},
		"at:datetime:required":      {"time.Time", `json:"at" warp:"required" data:"sort"`},
		"kind:enum=a,b,c":           {"string", `json:"kind" warp:"enum=a|b|c" data:"sort,filter"`},
		"kind:enum=a,b:nullable":    {"*string", `json:"kind" warp:"enum=a|b" data:"sort,filter"`},
		"code:string:unique":        {"string", `json:"code" warp:"unique" data:"sort,search"`},
		"n:int:unique:min=1":        {"int64", `json:"n" warp:"min=1,unique" data:"sort"`},
		"category:belongs_to":       {"int64", `json:"category_id" warp:"required" data:"sort,filter,belongs_to=categories"`},
		"brand:belongs_to:nullable": {"*int64", `json:"brand_id" data:"sort,filter,belongs_to=brands"`},
		"tags:many_to_many":         {"[]int64", `json:"tag_ids" data:"many_to_many=tags"`},
		"products:has_many":         {"[]int64", `json:"product_ids" warp:"readonly" data:"has_many=products"`},
		"cover:image":               {"*data.File", `json:"cover" data:"image"`},
		"cover:image:required":      {"*data.File", `json:"cover" warp:"required" data:"image"`},
		"cover:image:nullable":      {"*data.File", `json:"cover" data:"image"`},
		"cover:image:public":        {"*data.File", `json:"cover" data:"image,public"`},
		"cover:image:max=5MB":       {"*data.File", `json:"cover" data:"image,max=5MB"`},
		"cv:file":                   {"*data.File", `json:"cv" data:"file"`},
		"cv:file:required:public":   {"*data.File", `json:"cv" warp:"required" data:"file,public"`},
		"cv:file:accept=application/pdf|text/plain:max=500KB:public": {"*data.File", `json:"cv" data:"file,accept=application/pdf|text/plain,max=500KB,public"`},
	} {
		s, err := parseScaffold([]string{"thing", "name", arg, "--api"})
		if err != nil {
			t.Errorf("%s: %s", arg, err.msg)
			continue
		}
		if f := s.Fields[1]; f.goType() != want.goType || f.tag() != want.tag {
			t.Errorf("%s: %s `%s`, want %s `%s`", arg, f.goType(), f.tag(), want.goType, want.tag)
		}
	}
}

// Every refusal is one sentence naming what is wrong, with the code, and is
// said before anything is looked at: here no app is anywhere.
func TestScaffoldRefuses(t *testing.T) {
	t.Chdir(t.TempDir())
	usage := "usage is weft scaffold <name> <field[:type[:modifier...]]>... [--plural <word>] [--api]."
	types := "use string, text, email, url, int, float, bool, date, datetime, image, file, enum=a,b, belongs_to, has_many or many_to_many"
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 2, "weft scaffold: give a resource name and at least one field; " + usage},
		{[]string{"product"}, 2, "weft scaffold: give at least one field after product, such as name:string; " + usage},
		{[]string{"Product", "name"}, 2, `weft scaffold: "Product" is not a resource name; use a lowercase letter, then lowercase letters, digits and _, such as line_item.`},
		{[]string{"product", "name", "--plural", "Goods"}, 2, `weft scaffold: --plural "Goods" is not a name; use a lowercase letter, then lowercase letters, digits and _, such as line_items.`},
		{[]string{"data", "name"}, 2, `weft scaffold: "data" is a name Weft uses in an app (data, auth, warp, app, web, test, main); choose another.`},
		{[]string{"thing", "name", "--plural", "main"}, 2, `weft scaffold: "main" is a name Weft uses in an app (data, auth, warp, app, web, test, main); choose another.`},
		{[]string{"stream", "title", "--plural", "live"}, 2, `weft scaffold: a resource named live would have its routes at /api/live, which are Warp's own (/api/live, /api/files); give another plural with --plural.`},
		{[]string{"file", "name"}, 2, `weft scaffold: a resource named files would have its routes at /api/files, which are Warp's own (/api/live, /api/files); give another plural with --plural.`},
		{[]string{"thing", "name", "--plural", "type"}, 2, `weft scaffold: "type" is a word Go keeps for itself, so it cannot name the package app/type; give another with --plural.`},
		// The package's own names: the type would be the func Module routes.go has.
		{[]string{"module", "name"}, 2, `weft scaffold: "module" would make the type Module, the name of the func Module() the package has; choose another name, such as unit.`},
		{[]string{"thing", "name", "--plural", "out"}, 2, `weft scaffold: "out" is a name the test weft scaffold writes uses for something else; give another with --plural.`},
		{[]string{"thing", "name", "--plural", "fmt"}, 2, `weft scaffold: "fmt" is a package of Go's standard library, which the files weft scaffold writes may import; give another with --plural.`},
		{[]string{"thing", "name", "--plural", "strings"}, 2, `weft scaffold: "strings" is a package of Go's standard library, which the files weft scaffold writes may import; give another with --plural.`},
		// A one-choice unique enum holds one record: the story makes two.
		{[]string{"thing", "kind:enum=a:unique"}, 2, `weft scaffold: field "kind" is a unique enum with one choice, so only one record could have it; give two choices or more, or remove :unique.`},
		{[]string{"user", "name"}, 2, `weft scaffold: "user" would make the type User, which Weft's own modules or the generated client use already; choose another name.`},
		{[]string{"thing", "name", "--plural", "users"}, 2, `weft scaffold: "users" is the table auth keeps its users in; give another with --plural.`},
		{[]string{"product", "status:enum(draft|live)"}, 2, "weft scaffold: write enum choices separated by commas after enum=, as in status:enum=draft,live."},
		{[]string{"product", "status:enum=draft|live"}, 2, "weft scaffold: write enum choices separated by commas after enum=, as in status:enum=draft,live."},
		{[]string{"product", "Name"}, 2, `weft scaffold: "Name" is not a field name; use a lowercase letter, then lowercase letters, digits and _, such as published_at.`},
		{[]string{"product", "id:int"}, 2, `weft scaffold: field "id" comes from data.Record, which every model embeds; leave it out.`},
		{[]string{"product", "created_at:datetime"}, 2, `weft scaffold: field "created_at" comes from data.Record, which every model embeds; leave it out.`},
		{[]string{"product", "updated_at"}, 2, `weft scaffold: field "updated_at" comes from data.Record, which every model embeds; leave it out.`},
		{[]string{"product", "name", "price:float", "name:text"}, 2, `weft scaffold: field "name" is given twice; give each field once.`},
		{[]string{"product", "site_url", "site_u_r_l"}, 2, `weft scaffold: fields "site_url" and "site_u_r_l" would both be the Go field SiteURL; rename one.`},
		{[]string{"product", "actions:string"}, 2, `weft scaffold: field "actions" is the key DataTable gives its column of row actions; rename it.`},
		{[]string{"product", "constructor"}, 2, `weft scaffold: field "constructor" has the name of a property every JavaScript object has, which the generated client cannot check; rename it.`},
		{[]string{"product", "price:money"}, 2, `weft scaffold: field "price" has the type "money", which weft scaffold does not know; ` + types + "."},
		{[]string{"product", "price:"}, 2, `weft scaffold: field "price" has the type "", which weft scaffold does not know; ` + types + "."},
		{[]string{"product", "price:float:big"}, 2, `weft scaffold: field "price" has the modifier "big"; use required, nullable, unique, min=N or max=N.`},
		{[]string{"product", "price:float:required:required"}, 2, `weft scaffold: field "price" has the modifier "required" twice; give it once.`},
		{[]string{"product", "live:bool:required"}, 2, `weft scaffold: field "live" is a bool, which is always true or false, so it cannot be required; remove :required.`},
		{[]string{"product", "sale:float:nullable:required"}, 2, `weft scaffold: field "sale" is nullable, which may be empty, so it cannot be required; remove :nullable or :required.`},
		{[]string{"product", "sale:float:required:nullable"}, 2, `weft scaffold: field "sale" is nullable, which may be empty, so it cannot be required; remove :nullable or :required.`},
		{[]string{"product", "live:bool:nullable:required"}, 2, `weft scaffold: field "live" is a bool, which is always true or false, so it cannot be required; remove :required.`},
		{[]string{"product", "sale:float:nullable:nullable"}, 2, `weft scaffold: field "sale" has the modifier "nullable" twice; give it once.`},
		// ? is a pattern in zsh: one form, a modifier.
		{[]string{"product", "sale:float?"}, 2, "weft scaffold: write a field that may be null with the modifier nullable, as in sale:float:nullable."},
		{[]string{"product", "sale?:float"}, 2, "weft scaffold: write a field that may be null with the modifier nullable, as in sale:float:nullable."},
		{[]string{"product", "kind:enum=a,b?"}, 2, "weft scaffold: write a field that may be null with the modifier nullable, as in sale:float:nullable."},
		{[]string{"product", "live:bool:unique"}, 2, `weft scaffold: field "live" is a bool, and unique is for string, email, url, enum, int and float; remove :unique.`},
		{[]string{"product", "body:text:unique"}, 2, `weft scaffold: field "body" is a text, and unique is for string, email, url, enum, int and float; remove :unique.`},
		{[]string{"product", "on:date:unique"}, 2, `weft scaffold: field "on" is a date, and unique is for string, email, url, enum, int and float; remove :unique.`},
		{[]string{"product", "at:datetime:unique"}, 2, `weft scaffold: field "at" is a datetime, and unique is for string, email, url, enum, int and float; remove :unique.`},
		{[]string{"product", "live:bool:min=1"}, 2, `weft scaffold: field "live" is a bool, and min= is for string, text, email, url, int and float; remove :min=1.`},
		{[]string{"product", "on:date:max=3"}, 2, `weft scaffold: field "on" is a date, and max= is for string, text, email, url, int and float; remove :max=3.`},
		{[]string{"product", "kind:enum=a,b:min=1"}, 2, `weft scaffold: field "kind" is an enum, and min= is for string, text, email, url, int and float; remove :min=1.`},
		{[]string{"product", "name:string:max=-1"}, 2, `weft scaffold: field "name" has max=-1; for text, write a whole number of characters, 0 or more, as in max=120.`},
		{[]string{"product", "name:string:max=1.5"}, 2, `weft scaffold: field "name" has max=1.5; for text, write a whole number of characters, 0 or more, as in max=120.`},
		{[]string{"product", "name:string:max=0"}, 2, `weft scaffold: field "name" has max=0, which holds no text; write max=1 or more.`},
		{[]string{"product", "count:int:min=1.5"}, 2, `weft scaffold: field "count" has min=1.5; for an int, write a whole number, as in min=0.`},
		{[]string{"product", "price:float:min=cheap"}, 2, `weft scaffold: field "price" has min=cheap; for a float, write a number, as in min=0.5.`},
		{[]string{"product", "price:float:min=5:max=1"}, 2, `weft scaffold: field "price" has min=5 above max=1; make min the smaller.`},
		{[]string{"product", "n:int:unique:min=5:max=5"}, 2, `weft scaffold: field "n" is unique between min=5 and max=5, which leaves too few values for two records; widen them.`},
		{[]string{"product", "mail:email:max=2"}, 2, `weft scaffold: field "mail" is an email with max=2, which no address fits; raise max.`},
		{[]string{"product", "kind:enum="}, 2, `weft scaffold: field "kind" has enum= with no choices; write them separated by commas, as in kind:enum=draft,live.`},
		{[]string{"product", "kind:enum=a,,b"}, 2, `weft scaffold: field "kind" has an empty choice in enum=a,,b; write them separated by single commas, as in kind:enum=draft,live.`},
		{[]string{"product", "kind:enum=a,b,a"}, 2, `weft scaffold: field "kind" has the choice "a" twice; give each choice once.`},
		{[]string{"product", "kind:enum=a b,c"}, 2, `weft scaffold: field "kind" has the choice "a b"; write each choice with letters, digits, _, - and . only.`},
		{[]string{"product", "name", "--nope"}, 2, "weft scaffold: flag provided but not defined: -nope; " + usage},
		{[]string{"product", "name", "--plural"}, 2, "weft scaffold: flag needs an argument: -plural; " + usage},
		// Types of later milestones: exit 1, and the milestone named.
		{[]string{"product", "extra:json"}, 1, `weft scaffold: field "extra" has type "json", which lands in Weft 0.6.0 (W7); use a scalar type for now.`},
		{[]string{"product", "title:translated"}, 1, `weft scaffold: field "title" has type "translated", which lands in Weft 0.6.0 (W7); use a scalar type for now.`},
		// Image and file modifier refusals: exit 2 before writing any file.
		{[]string{"product", "name", "cover:image:unique"}, 2, `weft scaffold: field "cover" is an image, and unique is for string, email, url, enum, int and float; remove :unique.`},
		{[]string{"product", "name", "cv:file:unique"}, 2, `weft scaffold: field "cv" is a file, and unique is for string, email, url, enum, int and float; remove :unique.`},
		{[]string{"product", "name", "cover:image:min=1"}, 2, `weft scaffold: field "cover" is an image, and min= is for string, text, email, url, int and float; remove :min=1.`},
		{[]string{"product", "name", "cover:image:max=0"}, 2, `weft scaffold: field "cover" has max=0; for an image, write a positive size in B, KB or MB, such as max=5MB.`},
		{[]string{"product", "name", "cover:image:accept=image/png"}, 2, `weft scaffold: field "cover" is an image, which accepts PNG, JPEG, GIF and WebP; remove :accept=image/png or use file.`},
		{[]string{"product", "name:string:public"}, 2, `weft scaffold: field "name" is a string, and public is for image and file; remove :public.`},
		{[]string{"product", "name:string:accept=text/plain"}, 2, `weft scaffold: field "name" is a string, and accept= is for file; remove :accept=text/plain.`},
		{[]string{"product", "name", "cv:file:accept=application/pdf,text/plain"}, 2, `weft scaffold: field "cv" has accept=application/pdf,text/plain; write MIME types separated by |, such as accept=application/pdf|text/plain.`},
		{[]string{"product", "name", "cv:file:accept=pdf"}, 2, `weft scaffold: field "cv" has accept=pdf; write a MIME type such as accept=application/pdf.`},
		// Relation JSON-key collisions and resources with no text field: exit 2 before writing any file.
		{[]string{"ticket", "title:string", "tag_ids:string", "tags:many_to_many", "--api"}, 2, `weft scaffold: fields "tag_ids" and "tags" would both use the JSON key "tag_ids"; rename one.`},
		{[]string{"ticket", "title:string", "category_id:int", "category:belongs_to", "--api"}, 2, `weft scaffold: fields "category_id" and "category" would both use the JSON key "category_id"; rename one.`},
		{[]string{"counter", "n:int", "--api"}, 2, `weft scaffold: resource "counter" has no text field to name its records in /all; add one, such as name:string.`},
		{[]string{"team", "tickets:has_many", "--api"}, 2, `weft scaffold: resource "team" has no text field to name its records in /all; add one, such as name:string.`},
	} {
		code, out, errs := scaffold(t, c.args...)
		if code != c.code || errs != c.want+"\n" || out != "" {
			t.Errorf("weft scaffold %q: exit %d, stdout %q, stderr %q; want exit %d, %q", c.args, code, out, errs, c.code, c.want)
		}
	}
	if entries, _ := os.ReadDir("."); len(entries) != 0 {
		t.Errorf("a refused weft scaffold wrote %v", entries)
	}
}

// --help says the types, the modifiers and the exit codes, for an agent
// with no site at hand.
func TestScaffoldHelp(t *testing.T) {
	code, out, errs := scaffold(t, "--help")
	if code != 0 || errs != "" || !strings.HasPrefix(out, "Usage is weft scaffold <name>") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errs)
	}
	for _, want := range []string{"string", "text", "email", "url", "int", "float", "bool", "date", "datetime", "enum=a,b", "nullable", "required", "unique", "min=N", "max=N", "--plural", "--api", "exit 2", "exit 1"} {
		if !strings.Contains(out, want) {
			t.Errorf("--help does not say %q:\n%s", want, out)
		}
	}
}

// With --api, date and datetime are a time.Time, RFC 3339 in JSON, as with
// the pages: a pointer unless required.
func TestScaffoldDatesWithAPI(t *testing.T) {
	s, err := parseScaffold([]string{"event", "title", "starts_on:date:required", "seen_at:datetime:nullable", "--api"})
	if err != nil {
		t.Fatal(err.msg)
	}
	if s.Fields[1].goType() != "time.Time" || s.Fields[2].goType() != "*time.Time" {
		t.Errorf("fields = %+v", s.Fields)
	}
}

// A date and a datetime in the pages: no refusal; the model has the rule
// date, a pointer for one not required; the table writes each as text in
// its column, and the record's page too.
func TestScaffoldDateFieldsWritePages(t *testing.T) {
	files, _ := planned(t, templateModules, true, "event", "title:string:required", "due:date", "starts:datetime:required", "seen:datetime", "held:date:required")
	model := files["app/events/model.go"]
	for _, want := range []string{
		"\t\"time\"\n",
		"Due    *time.Time `json:\"due\" warp:\"date\" data:\"sort\"`",
		"Starts time.Time  `json:\"starts\" warp:\"required\" data:\"sort\"`",
		"Seen   *time.Time `json:\"seen\" data:\"sort\"`",
		"Held   time.Time  `json:\"held\" warp:\"required,date\" data:\"sort\"`",
	} {
		if !strings.Contains(model, want) {
			t.Errorf("model.go lacks %q:\n%s", want, model)
		}
	}
	table := files["web/components/EventsTable.vue"]
	for _, want := range []string{
		"import { sessionEnded, useDateFields, wireTimeText, type EntityFieldConfig, type TableColumn } from '@weft/ui'",
		"\nuseDateFields()\n",
		"{ key: 'due', label: 'Due', sortable: true, format: (v) => wireTimeText(v, 'date') },",
		"{ key: 'starts', label: 'Starts', sortable: true, format: (v) => wireTimeText(v, 'datetime') },",
		"{ key: 'held', label: 'Held', sortable: true, format: (v) => wireTimeText(v, 'date') },",
		"{ name: 'due', label: 'Due' },",
		"{ name: 'starts', label: 'Starts' },",
	} {
		if !strings.Contains(table, want) {
			t.Errorf("EventsTable.vue lacks %q:\n%s", want, table)
		}
	}
	view := files["web/components/EventView.vue"]
	for _, want := range []string{
		"import { entityProblem, requireSession, sessionEnded, useParams, wireTimeText } from '@weft/ui'",
		"<span>Due: {{ wireTimeText(record.due, 'date') }}</span>",
		"<span>Starts: {{ wireTimeText(record.starts, 'datetime') }}</span>",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("EventView.vue lacks %q:\n%s", want, view)
		}
	}
	// A resource with no time imports nothing for one.
	files, _ = planned(t, templateModules, true, "note", "title")
	if src := files["web/components/NotesTable.vue"]; strings.Contains(src, "wireTimeText") || strings.Contains(src, "useDateFields") {
		t.Errorf("NotesTable.vue imports wireTimeText:\n%s", src)
	}
	if src := files["web/components/NoteView.vue"]; strings.Contains(src, "wireTimeText") {
		t.Errorf("NoteView.vue imports wireTimeText:\n%s", src)
	}
}

// In a created app, a resource with a date and a datetime, pages and all:
// its story passes, the pages typecheck against the generated client, and
// weft build builds it.
func TestScaffoldDateAppBuilds(t *testing.T) {
	if testing.Short() {
		t.Skip("creates an app and builds it")
	}
	app := scaffoldedApp(t)
	if code, out, errs := scaffold(t, "event", "title", "due:date", "starts:datetime:required"); code != 0 {
		t.Fatalf("weft scaffold: exit %d: %s%s", code, out, errs)
	}
	// events is a module of Warp the template lists: a resource of that
	// name is its own module, eventsapp, and builds. So is one named for
	// another package the file imports, as storage.
	if code, out, errs := scaffold(t, "bin", "title", "--plural", "storage"); code != 0 {
		t.Fatalf("weft scaffold bin --plural storage: exit %d: %s%s", code, out, errs)
	}
	// A relation to it reads the client's group by the module's own name,
	// whatever app/modules.go imports the package as.
	modPath := filepath.Join(app, "app", "modules.go")
	renamed, _ := os.ReadFile(modPath)
	if err := os.WriteFile(modPath, bytes.ReplaceAll(renamed, []byte("eventsapp"), []byte("calendarpkg")), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := scaffold(t, "ticket", "title:string:required", "event:belongs_to:nullable"); code != 0 {
		t.Fatalf("weft scaffold ticket event:belongs_to: exit %d: %s%s", code, out, errs)
	}
	if table, _ := os.ReadFile(filepath.Join(app, "web", "components", "TicketsTable.vue")); !strings.Contains(string(table), "await api.eventsapp.all()") || strings.Contains(string(table), "api.events.") {
		t.Errorf("TicketsTable.vue does not ask api.eventsapp for the events:\n%s", table)
	}
	if routes, _ := os.ReadFile(filepath.Join(app, "app", "events", "routes.go")); !strings.Contains(string(routes), `data.PerAction(auth.Per("events")), data.ByAction())`) || !strings.Contains(string(routes), `return "eventsapp"`) {
		t.Errorf("app/events/routes.go is not the module eventsapp with data.ByAction():\n%s", routes)
	}
	modules, _ := os.ReadFile(filepath.Join(app, "app", "modules.go"))
	for _, want := range []string{"calendarpkg \"myapp/app/events\"", "calendarpkg.Module(),", "storageapp \"myapp/app/storage\"", "storageapp.Module(),"} {
		if !strings.Contains(string(modules), want) {
			t.Errorf("app/modules.go lacks %q:\n%s", want, modules)
		}
	}
	test := goIn(t, app, "test", "-count=1", "-tags", "dev", "./...")
	for _, want := range []string{"ok  \tmyapp/app/events", "ok  \tmyapp/app/storage"} {
		if !strings.Contains(test, want) {
			t.Errorf("go test did not run the story (%s):\n%s", want, test)
		}
	}
	api, err := os.ReadFile(filepath.Join(app, "web", ".weft-types", "api.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"due: { kind: 'string', format: 'date', nullable: true },", "starts: { kind: 'string', format: 'datetime', required: true },"} {
		if !strings.Contains(string(api), want) {
			t.Errorf("the client's schema lacks %q:\n%s", want, api)
		}
	}
	if out, err := exec.Command("pnpm", "typecheck").CombinedOutput(); err != nil {
		t.Fatalf("pnpm typecheck: %v\n%s", err, out)
	}
	if code, out, errs := build(t); code != 0 {
		t.Fatalf("weft build: exit %d: %s%s", code, out, errs)
	}
}

// Image and file fields: the model has *data.File with data:"image..." and
// data:"file...", the table calls useFileFields(), adds non-sortable columns
// and live="<plural>", the view shows the file's name, and in a created app
// the story test uploads a 1x1 PNG and passes.
func TestScaffoldImageAndFileFields(t *testing.T) {
	files, _ := planned(t, templateModules, true, "product", "name:string:required", "cover:image:max=5MB", "cv:file:public:accept=application/pdf|image/png")
	model := files["app/products/model.go"]
	for _, want := range []string{
		"Cover *data.File `json:\"cover\" data:\"image,max=5MB\"`",
		"Cv    *data.File `json:\"cv\" data:\"file,accept=application/pdf|image/png,public\"`",
	} {
		if !strings.Contains(model, want) {
			t.Errorf("model.go lacks %q:\n%s", want, model)
		}
	}
	table := files["web/components/ProductsTable.vue"]
	for _, want := range []string{
		"import { sessionEnded, useFileFields, type EntityFieldConfig, type TableColumn } from '@weft/ui'",
		"\nuseFileFields()\n",
		"{ key: 'cover', label: 'Cover' },",
		"{ key: 'cv', label: 'Cv' },",
		"{ name: 'cover', label: 'Cover' },",
		"{ name: 'cv', label: 'Cv' },",
		"live=\"products\"",
	} {
		if !strings.Contains(table, want) {
			t.Errorf("ProductsTable.vue lacks %q:\n%s", want, table)
		}
	}
	view := files["web/components/ProductView.vue"]
	for _, want := range []string{
		"<span>Cover: {{ record.cover?.name ?? '' }}</span>",
		"<span>Cv: {{ record.cv?.name ?? '' }}</span>",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("ProductView.vue lacks %q:\n%s", want, view)
		}
	}
	story := files["app/products/products_test.go"]
	for _, want := range []string{
		"var samplePNG = []byte{",
		"func upload(t *testing.T, c *warptest.Client, path, name string, content []byte) data.File",
		`up0_cover := upload(t, c, "/api/files/products/cover", "sample.png", samplePNG)`,
		`up0_cv := upload(t, c, "/api/files/products/cv", "sample.pdf", samplePDF)`,
		`c.Get(first.Cover.URL).Want(http.StatusOK)`,
		`anon.Get(first.Cv.URL).Want(http.StatusOK)`,
		`anon.Get(first.Cover.URL).Want(http.StatusUnauthorized)`,
	} {
		if !strings.Contains(story, want) {
			t.Errorf("products_test.go lacks %q:\n%s", want, story)
		}
	}

	if testing.Short() {
		return
	}
	app := scaffoldedApp(t)
	if code, out, errs := scaffold(t, "product", "name:string:required", "cover:image:max=5MB", "cv:file:public"); code != 0 {
		t.Fatalf("weft scaffold: exit %d: %s%s", code, out, errs)
	}
	// Each sample is of its field's own first type and within its size, and
	// a resource named multipart does not collide with the story's import.
	if code, out, errs := scaffold(t, "part", "title", "photo:file:accept=image/jpeg", "anim:file:accept=image/gif", "pic:file:accept=image/webp|image/png", "note:file:accept=text/plain:max=1B", "--plural", "multipart", "--api"); code != 0 {
		t.Fatalf("weft scaffold part --plural multipart: exit %d: %s%s", code, out, errs)
	}
	// Nor does one named mp, which the import is named for otherwise.
	if code, out, errs := scaffold(t, "piece", "name:string:required", "attachment:file", "--plural", "mp", "--api"); code != 0 {
		t.Fatalf("weft scaffold piece --plural mp: exit %d: %s%s", code, out, errs)
	}
	test := goIn(t, app, "test", "-count=1", "-tags", "dev", "./...")
	for _, want := range []string{"ok  \tmyapp/app/products", "ok  \tmyapp/app/multipart", "ok  \tmyapp/app/mp"} {
		if !strings.Contains(test, want) {
			t.Errorf("go test did not run the story (%s):\n%s", want, test)
		}
	}
	if out, err := exec.Command("pnpm", "typecheck").CombinedOutput(); err != nil {
		t.Fatalf("pnpm typecheck: %v\n%s", err, out)
	}
}

// A file field the story test has no sample for, or whose limit is below the
// smallest sample, is refused before anything is written.
func TestScaffoldFileFieldsNeedASample(t *testing.T) {
	for arg, want := range map[string]string{
		"sheet:file:accept=text/csv":               `field "sheet" accepts text/csv, a type weft scaffold has no sample file of for the story test; scaffold it without accept= and add the tag in model.go, or write the model by hand.`,
		"doc:file:accept=application/zip":          `field "doc" accepts application/zip, a type weft scaffold has no sample file of for the story test; scaffold it without accept= and add the tag in model.go, or write the model by hand.`,
		"cover:image:max=10B":                      `field "cover" has max=10B, below the 67 B of the smallest sample file the story test uploads; scaffold it without max= and add the tag in model.go, or write the model by hand.`,
		"doc:file:accept=application/pdf:max=305B": `field "doc" has max=305B, below the 306 B of the smallest sample file the story test uploads; scaffold it without max= and add the tag in model.go, or write the model by hand.`,
	} {
		if _, err := parseField(arg); err == nil || err.msg != want {
			t.Errorf("parseField(%q) = %v, want %s", arg, err, want)
		}
	}
	for _, arg := range []string{"note:file:accept=text/plain:max=1B", "photo:file:accept=image/jpeg:max=375B", "doc:file", "cover:image:max=67B"} {
		if _, err := parseField(arg); err != nil {
			t.Errorf("parseField(%q) is refused: %s", arg, err.msg)
		}
	}
}

// A two-choice enum's change in the story is to a value the record does not
// have, so the PATCH proves something.
func TestScaffoldEnumSamplesChange(t *testing.T) {
	f, err := parseField("kind:enum=a,b")
	if err != nil {
		t.Fatal(err.msg)
	}
	got, _ := f.samples()
	if got[0].lit != `"a"` || got[1].lit != `"b"` || got[2].lit != `"b"` {
		t.Errorf("samples = %s, %s, %s; want a, b, b", got[0].lit, got[1].lit, got[2].lit)
	}
	files, _ := planned(t, templateModules, true, "thing", "kind:enum=a,b", "--api")
	if story := files["app/things/things_test.go"]; !strings.Contains(story, `map[string]any{"kind": "b"}).Want(http.StatusOK)`) {
		t.Errorf("the PATCH does not change kind:\n%s", story)
	}
}

// --plural is taken as it is, and --api anywhere among the fields.
func TestScaffoldFlags(t *testing.T) {
	s, err := parseScaffold([]string{"--api", "person", "name", "--plural", "staff", "age:int"})
	if err != nil {
		t.Fatal(err.msg)
	}
	if s.Name != "person" || s.Plural != "staff" || !s.API || len(s.Fields) != 2 || s.Fields[1].Name != "age" {
		t.Errorf("spec = %+v", s)
	}
	if s, _ := parseScaffold([]string{"person", "name"}); s.Plural != "people" {
		t.Errorf("plural of person = %q", s.Plural)
	}
}

// templateModules is app/modules.go as weft create writes it for myapp.
const templateModules = `// Package app lists the modules of the app.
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
		hello.Module(), // the public route
	}
}
`

// fakeApp writes the files weft scaffold reads into a new folder: a
// package.json with a "weft" object, go.mod, app/modules.go and, with
// old, a web/session.ts of its own, as an app made before 0.2.0 has. It
// returns the folder.
func fakeApp(t *testing.T, modules string, old bool) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "myapp")
	files := map[string]string{
		"package.json":        `{"name": "myapp", "weft": {"version": "0.0.0-dev", "theme": "neutral"}}` + "\n",
		"go.mod":              "module myapp\n\ngo 1.26.0\n",
		"app/modules.go":      modules,
		"web/pages/index.vue": "<template><p>hi</p></template>\n",
	}
	if old {
		files["web/session.ts"] = "export {}\n"
	}
	for name, text := range files {
		writeFile(t, dir, name, text)
	}
	return dir
}

// tree is every file under dir with its bytes, and every folder.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		b, _ := os.ReadFile(p)
		out[rel] = string(b)
		return nil
	})
	return out
}

// Before writing anything weft scaffold checks every path it would write and
// app/modules.go; a refusal leaves the app's files exactly as they were.
func TestScaffoldPreflight(t *testing.T) {
	product := []string{"product", "name:string:required", "price:float"}
	for _, c := range []struct {
		name    string
		modules string
		make    string // a file that is there already
		args    []string
		want    string
	}{
		{"the package is there", templateModules, "app/products/old.go", nil, "weft scaffold: app/products already exists; remove it by hand or choose another resource name."},
		{"the pages are there", templateModules, "web/pages/products/index.vue", nil, "weft scaffold: web/pages/products already exists; move it away, choose another resource name, or give --api to write only the Go."},
		{"the table is there", templateModules, "web/components/ProductsTable.vue", nil, "weft scaffold: web/components/ProductsTable.vue already exists; move it away, choose another resource name, or give --api to write only the Go."},
		{"a page of that path is there", templateModules, "web/pages/products.vue", nil, "weft scaffold: web/pages/products.vue already exists; move it away, choose another resource name, or give --api to write only the Go."},
		{"the view is there", templateModules, "web/components/ProductView.vue", nil, "weft scaffold: web/components/ProductView.vue already exists; move it away, choose another resource name, or give --api to write only the Go."},
		{"no Modules", "package app\n", "", nil, "weft scaffold: app/modules.go has no func Modules() []warp.Module returning a []warp.Module{...} list; write the modules as weft create does, then run weft scaffold again."},
		{"Modules built another way", "package app\n\nimport \"github.com/flakerimi/weft/warp\"\n\nfunc Modules() []warp.Module {\n\tvar m []warp.Module\n\treturn m\n}\n", "", nil, "weft scaffold: app/modules.go has no func Modules() []warp.Module returning a []warp.Module{...} list; write the modules as weft create does, then run weft scaffold again."},
		{"modules.go does not parse", "package app\n\nfunc Modules( {\n", "", nil, "weft scaffold: app/modules.go does not parse (app/modules.go:3:15: expected ')', found '{'); fix it, then run weft scaffold again."},
		{"no data module", strings.Replace(templateModules, "\t\tdata.Module(),\n", "", 1), "", nil, "weft scaffold: app/modules.go does not list data.Module(), which keeps the records; add it first in Modules(), import a database driver in main.go as weft create's template does, then run weft scaffold again."},
		{"packages of that name and its alias are imported", strings.Replace(templateModules, "\"myapp/app/hello\"", "\"myapp/app/hello\"\n\t\"example.com/products\"\n\t\"example.com/productsapp\"", 1), "", nil, "weft scaffold: app/modules.go imports packages named products and productsapp already; choose another resource name, or give another with --plural."},
		{"belongs_to target not scaffolded yet", templateModules, "", []string{"category:belongs_to"}, `weft scaffold: field "category" belongs_to categories, which app/modules.go does not list; run weft scaffold category name:string first.`},
		{"belongs_to user without auth module", strings.Replace(strings.Replace(templateModules, "\t\"github.com/flakerimi/weft/warp/auth\"\n", "", 1), "\t\tauth.Module(),\n", "", 1), "", []string{"user:belongs_to"}, `weft scaffold: field "user" belongs_to users, which warp/auth keeps; add auth.Module() to app/modules.go first.`},
		{"many_to_many target not scaffolded yet", templateModules, "", []string{"tags:many_to_many"}, `weft scaffold: field "tags" is many_to_many with tags, which app/modules.go does not list; run weft scaffold tag name:string first.`},
		{"has_many target not scaffolded yet", templateModules, "", []string{"items:has_many"}, "weft scaffold: field \"items\" is has_many with items, which app/modules.go does not list; scaffold product without items:has_many first, then run weft scaffold item name:string product:belongs_to, then add ItemIDs []int64 `json:\"item_ids\" warp:\"readonly\" data:\"has_many=items\"` to app/products/model.go."},
	} {
		t.Run(c.name, func(t *testing.T) {
			app := fakeApp(t, c.modules, true)
			if c.make != "" {
				writeFile(t, app, c.make, "keep\n")
			}
			t.Chdir(app)
			before := tree(t, app)
			code, out, errs := scaffold(t, append(product, c.args...)...)
			if code != 1 || errs != c.want+"\n" || out != "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want exit 1, %q", code, out, errs, c.want)
			}
			if after := tree(t, app); !mapsEqual(before, after) {
				t.Errorf("the refusal changed the app:\nbefore %v\nafter  %v", keysOf(before), keysOf(after))
			}
		})
	}
	// app/modules.go missing is its own sentence.
	app := fakeApp(t, templateModules, true)
	os.Remove(filepath.Join(app, "app", "modules.go"))
	t.Chdir(app)
	if code, _, errs := scaffold(t, product...); code != 1 || errs != "weft scaffold: app/modules.go is missing; make it as weft create does, with a func Modules() []warp.Module, then run weft scaffold again.\n" {
		t.Errorf("no app/modules.go: exit %d, stderr %q", code, errs)
	}
	// Outside an app, the sentence every command says.
	t.Chdir(t.TempDir())
	if code, _, errs := scaffold(t, product...); code != 1 || errs != "weft scaffold: "+errNoApp+"\n" {
		t.Errorf("outside an app: exit %d, stderr %q", code, errs)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

func keysOf(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// With --api the pages may be there: only the Go is planned.
func TestScaffoldAPIOnlyPlansNoPages(t *testing.T) {
	app := fakeApp(t, templateModules, true)
	writeFile(t, app, "web/pages/products/index.vue", "keep\n")
	s, perr := parseScaffold([]string{"product", "name", "--api"})
	if perr != nil {
		t.Fatal(perr.msg)
	}
	p, err := planScaffold(app, s)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range p.files {
		paths = append(paths, f.path)
	}
	if want := []string{"app/products/model.go", "app/products/routes.go", "app/products/products_test.go", "app/modules.go"}; !slices.Equal(paths, want) {
		t.Errorf("--api plans %v, want %v", paths, want)
	}
}

// planned returns the plan of args in a fake app made from modules.
func planned(t *testing.T, modules string, session bool, args ...string) (map[string]string, *scaffoldPlan) {
	t.Helper()
	app := fakeApp(t, modules, session)
	s, perr := parseScaffold(args)
	if perr != nil {
		t.Fatal(perr.msg)
	}
	p, err := planScaffold(app, s)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range p.files {
		files[f.path] = string(f.data)
	}
	return files, p
}

// The Go weft scaffold writes is gofmt's, and says what the spec says.
func TestScaffoldWritesGo(t *testing.T) {
	files, p := planned(t, templateModules, true, "product", "name:string:required:max=120:unique", "price:float:min=0", "sale:float:nullable", "status:enum=draft,live:required", "published_at:datetime:nullable", "--api")
	if !p.auth {
		t.Error("the plan does not see auth.Module() in app/modules.go")
	}
	for _, name := range []string{"app/products/model.go", "app/products/routes.go", "app/products/products_test.go", "app/modules.go"} {
		src, ok := files[name]
		if !ok {
			t.Errorf("%s is not planned", name)
			continue
		}
		if formatted, err := format.Source([]byte(src)); err != nil || string(formatted) != src {
			t.Errorf("%s is not gofmt's (%v):\n%s", name, err, src)
		}
	}
	model := files["app/products/model.go"]
	for _, want := range []string{
		"package products\n",
		"\t\"time\"\n",
		"\t\"github.com/flakerimi/weft/warp/data\"\n",
		"type Product struct {\n\tdata.Record\n",
		"\tName        string     `json:\"name\" warp:\"required,max=120,unique\" data:\"sort,search\"`\n",
		"\tPrice       float64    `json:\"price\" warp:\"min=0\" data:\"sort\"`\n",
		"\tSale        *float64   `json:\"sale\" data:\"sort\"`\n",
		"\tStatus      string     `json:\"status\" warp:\"required,enum=draft|live\" data:\"sort,filter\"`\n",
		"\tPublishedAt *time.Time `json:\"published_at\" data:\"sort\"`\n",
	} {
		if !strings.Contains(model, want) {
			t.Errorf("model.go lacks %q:\n%s", want, model)
		}
	}
	routes := files["app/products/routes.go"]
	for _, want := range []string{
		"func (module) Name() string { return \"products\" }\n",
		"\tstore := data.NewStore[Product](data.For(app), \"products\")\n",
		"\tdata.Resource(app, \"/products\", store, data.PerAction(auth.Per(\"products\")))\n",
		"func Module() warp.Module { return module{} }\n",
	} {
		if !strings.Contains(routes, want) {
			t.Errorf("routes.go lacks %q:\n%s", want, routes)
		}
	}
	story := files["app/products/products_test.go"]
	for _, want := range []string{
		"package products_test\n",
		"\t\"myapp/app\"\n\t\"myapp/app/products\"\n",
		"\t_ \"modernc.org/sqlite\"\n",
		"authtest.Owner(t, c)",
		"\"AUTH_SECRET\":",
		"c.Post(\"/api/products\", ",
		"Want(http.StatusCreated)",
		"?sort=-id",
		"?q=",
		"?filter%5Bstatus%5D=live",
		"c.Patch(\"/api/products/\"",
		"c.Delete(\"/api/products/\" + idOf(second)).Want(http.StatusNoContent)",
		"Want(http.StatusNotFound)",
		"Want(http.StatusUnauthorized)",
	} {
		if !strings.Contains(story, want) {
			t.Errorf("products_test.go lacks %q:\n%s", want, story)
		}
	}
	wantModules := strings.Replace(strings.Replace(templateModules,
		"\t\"myapp/app/hello\"\n", "\t\"myapp/app/hello\"\n\t\"myapp/app/products\"\n", 1),
		"\t\thello.Module(), // the public route\n", "\t\thello.Module(), // the public route\n\t\tproducts.Module(),\n", 1)
	if got := files["app/modules.go"]; got != wantModules {
		t.Errorf("app/modules.go =\n%s\nwant\n%s", got, wantModules)
	}
}

func TestScaffoldWritesRelationFields(t *testing.T) {
	relModules := strings.Replace(strings.Replace(templateModules,
		"\t\"myapp/app/hello\"\n", "\t\"myapp/app/hello\"\n\t\"myapp/app/brands\"\n\t\"myapp/app/categories\"\n\t\"myapp/app/tags\"\n", 1),
		"\t\thello.Module(), // the public route\n", "\t\thello.Module(), // the public route\n\t\tbrands.Module(),\n\t\tcategories.Module(),\n\t\ttags.Module(),\n", 1)
	files, _ := planned(t, relModules, true, "product", "name:string:required:unique", "category:belongs_to", "brand:belongs_to:nullable", "tags:many_to_many", "--api")
	model := files["app/products/model.go"]
	for _, want := range []string{
		"\tCategoryID int64      `json:\"category_id\" warp:\"required\" data:\"sort,filter,belongs_to=categories\"`\n",
		"\tCategory   *data.Ref  `json:\"category,omitempty\" warp:\"readonly\"`\n",
		"\tBrandID    *int64     `json:\"brand_id\" data:\"sort,filter,belongs_to=brands\"`\n",
		"\tBrand      *data.Ref  `json:\"brand,omitempty\" warp:\"readonly\"`\n",
		"\tTagIDs     []int64    `json:\"tag_ids\" data:\"many_to_many=tags\"`\n",
		"\tTags       []data.Ref `json:\"tags\" warp:\"readonly\"`\n",
	} {
		if !strings.Contains(model, want) {
			t.Errorf("product model.go lacks %q:\n%s", want, model)
		}
	}

	catModules := strings.Replace(strings.Replace(templateModules,
		"\t\"myapp/app/hello\"\n", "\t\"myapp/app/hello\"\n\t\"myapp/app/products\"\n", 1),
		"\t\thello.Module(), // the public route\n", "\t\thello.Module(), // the public route\n\t\tproducts.Module(),\n", 1)
	catFiles, _ := planned(t, catModules, true, "category", "name:string:required:unique", "products:has_many", "--api")
	catModel := catFiles["app/categories/model.go"]
	wantHM := "\tProductIDs []int64 `json:\"product_ids\" warp:\"readonly\" data:\"has_many=products\"`\n"
	if !strings.Contains(catModel, wantHM) {
		t.Errorf("category model.go lacks %q:\n%s", wantHM, catModel)
	}
}

// With no auth in app/modules.go the routes are open, and the plan says so.
func TestScaffoldWithoutAuth(t *testing.T) {
	modules := strings.Replace(strings.Replace(templateModules, "\t\"github.com/flakerimi/weft/warp/auth\"\n", "", 1), "\t\tauth.Module(),\n", "", 1)
	files, p := planned(t, modules, false, "note", "title:string:required", "--api")
	if p.auth {
		t.Error("the plan sees auth where there is none")
	}
	routes := files["app/notes/routes.go"]
	if strings.Contains(routes, "auth") || !strings.Contains(routes, "\tdata.Resource(app, \"/notes\", store)\n") {
		t.Errorf("routes.go without auth:\n%s", routes)
	}
	story := files["app/notes/notes_test.go"]
	if strings.Contains(story, "auth") || strings.Contains(story, "Unauthorized") {
		t.Errorf("notes_test.go without auth names auth:\n%s", story)
	}
	if !strings.Contains(files["app/modules.go"], "\t\tnotes.Module(),\n\t}\n") {
		t.Errorf("app/modules.go:\n%s", files["app/modules.go"])
	}
}

// The edit of app/modules.go keeps every comment and the author's layout,
// however the list and the imports are written.
func TestScaffoldEditsModules(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"one line, no import group",
			"package app\n\nimport \"github.com/flakerimi/weft/warp\"\nimport \"github.com/flakerimi/weft/warp/data\" // the records\n\n// Modules lists them.\nfunc Modules() []warp.Module { return []warp.Module{data.Module()} }\n",
			"package app\n\nimport \"github.com/flakerimi/weft/warp\"\nimport (\n\t\"github.com/flakerimi/weft/warp/data\" // the records\n\t\"myapp/app/notes\"\n)\n\n// Modules lists them.\nfunc Modules() []warp.Module { return []warp.Module{data.Module(), notes.Module()} }\n"},
		{"a trailing comma on one line",
			"package app\n\nimport (\n\t\"github.com/flakerimi/weft/warp\"\n\t\"github.com/flakerimi/weft/warp/data\"\n)\n\nfunc Modules() []warp.Module {\n\treturn []warp.Module{data.Module(),}\n}\n",
			"package app\n\nimport (\n\t\"github.com/flakerimi/weft/warp\"\n\t\"github.com/flakerimi/weft/warp/data\"\n\t\"myapp/app/notes\"\n)\n\nfunc Modules() []warp.Module {\n\treturn []warp.Module{data.Module(), notes.Module()}\n}\n"},
		{"a comment after the last module",
			"package app\n\nimport (\n\t\"github.com/flakerimi/weft/warp\"\n\twd \"github.com/flakerimi/weft/warp/data\"\n)\n\nfunc Modules() []warp.Module {\n\treturn []warp.Module{\n\t\twd.Module(),\n\t\t// more go here\n\t}\n}\n",
			"package app\n\nimport (\n\t\"github.com/flakerimi/weft/warp\"\n\twd \"github.com/flakerimi/weft/warp/data\"\n\t\"myapp/app/notes\"\n)\n\nfunc Modules() []warp.Module {\n\treturn []warp.Module{\n\t\twd.Module(),\n\t\t// more go here\n\t\tnotes.Module(),\n\t}\n}\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			files, _ := planned(t, c.in, false, "note", "title", "--api")
			if got := files["app/modules.go"]; got != c.want {
				t.Errorf("app/modules.go =\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

// Without --api, the islands and the two pages, against DataTable's props
// and the generated client; with auth listed, they show by permission.
func TestScaffoldWritesPages(t *testing.T) {
	files, _ := planned(t, templateModules, true, "line_item", "name:string:required", "body:text", "qty:int:min=1", "price:float:nullable", "live:bool", "kind:enum=a,b_c")
	table := files["web/components/LineItemsTable.vue"]
	for _, want := range []string{
		"<script setup vapor lang=\"ts\">",
		"import { sessionEnded, type DataTableFilter, type EntityFieldConfig, type TableColumn } from '@weft/ui'",
		"import { api, ApiError, schema, type LineItem } from '../.weft-types/api.ts'",
		"const columns: TableColumn<LineItem>[] = [",
		"{ key: 'name', label: 'Name', sortable: true, rowHeader: true },",
		"{ key: 'qty', label: 'Qty', sortable: true, align: 'end', format: number },",
		"{ key: 'kind', label: 'Kind', items: [{ label: 'A', value: 'a' }, { label: 'B c', value: 'b_c' }] },",
		"{ key: 'live', label: 'Live', items: [{ label: 'Yes', value: 'true' }, { label: 'No', value: 'false' }] },",
		"{ name: 'body', label: 'Body', control: 'textarea' },",
		"{ name: 'qty', label: 'Qty', step: 1 },",
		"<Guard perm=\"line_items:read\">\n    <DataTable\n",
		":resource=\"api.lineItems\"",
		"perm=\"line_items\"",
		":schema=\"schema.LineItemInput\"",
		":columns=\"columns\"",
		":filter-defs=\"filterDefs\"",
		":fields=\"fields\"",
		"name=\"line item\"",
		"caption=\"Line items\"",
		"empty-title=\"No line items\"",
		"@error=\"listFailed\"",
		"<template #name-cell=\"{ row }\">\n        <Link :to=\"`/line_items/${row.id}`\">{{ row.name }}</Link>",
		"<template #kind-cell=\"{ row }\">",
		"<template #live-cell=\"{ row }\">",
	} {
		if !strings.Contains(table, want) {
			t.Errorf("LineItemsTable.vue lacks %q:\n%s", want, table)
		}
	}
	if strings.Contains(table, "{ key: 'body'") {
		t.Errorf("LineItemsTable.vue has a column for the text field body:\n%s", table)
	}
	view := files["web/components/LineItemView.vue"]
	for _, want := range []string{
		"<script setup vapor lang=\"ts\">",
		"import { entityProblem, requireSession, sessionEnded, useParams } from '@weft/ui'",
		"else if (e instanceof ApiError && e.status === 401) void sessionEnded()",
		// A failure is said as the components say it: a non-Warp answer
		// (code http) the unavailable sentence, no reach the unreachable one.
		"else problem.value = entityProblem(e, new Set()).message",
		"import { api, ApiError, type LineItem } from '../.weft-types/api.ts'",
		"if (!(await requireSession({ perm: 'line_items:read' }))) return",
		"<Guard perm=\"line_items:read\">",
		"useParams('/line_items/:id').id",
		"await api.lineItems.show(id)",
		"<Link to=\"/line_items\">Back to the line items</Link>",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("LineItemView.vue lacks %q:\n%s", want, view)
		}
	}
	index := files["web/pages/line_items/index.vue"]
	if !strings.Contains(index, "import LineItemsTable from '../../components/LineItemsTable.vue'") || !strings.Contains(index, "<Island when=\"load\" :component=\"LineItemsTable\" />") {
		t.Errorf("index.vue:\n%s", index)
	}
	one := files["web/pages/line_items/[id].vue"]
	if !strings.Contains(one, "export const runtime = true") || !strings.Contains(one, "<Island when=\"load\" :component=\"LineItemView\" />") {
		t.Errorf("[id].vue:\n%s", one)
	}
	for name, src := range files {
		if strings.HasSuffix(name, ".vue") && strings.Contains(src, "fetch(") {
			t.Errorf("%s calls fetch, not the generated client:\n%s", name, src)
		}
	}

}

// The plan's TestScaffoldPagesUsePerm: with auth in app/modules.go, the table
// is in a Guard for <plural>:read and its DataTable has perm="<plural>", and
// the record's view is in a Guard too; without auth, as the routes have no
// permission, neither. An app made before 0.2.0 may still have its own
// web/session.ts, which no page imports.
func TestScaffoldPagesUsePerm(t *testing.T) {
	for _, old := range []bool{false, true} {
		files, _ := planned(t, templateModules, old, "note", "title")
		table, view := files["web/components/NotesTable.vue"], files["web/components/NoteView.vue"]
		for _, want := range []string{"<Guard perm=\"notes:read\">", "perm=\"notes\"", "@error=\"listFailed\"", "if (e instanceof ApiError && e.status === 401) void sessionEnded()"} {
			if !strings.Contains(table, want) {
				t.Errorf("NotesTable.vue lacks %q:\n%s", want, table)
			}
		}
		for _, want := range []string{"<Guard perm=\"notes:read\">", "requireSession({ perm: 'notes:read' })", "if (e instanceof ApiError && e.status === 401) void sessionEnded()"} {
			if !strings.Contains(view, want) {
				t.Errorf("NoteView.vue lacks %q:\n%s", want, view)
			}
		}
		for _, unused := range []string{"const yesNo", "const number"} {
			if strings.Contains(view, unused) {
				t.Errorf("NoteView.vue has unused helper %q:\n%s", unused, view)
			}
		}
		for name, src := range map[string]string{"NotesTable.vue": table, "NoteView.vue": view} {
			if strings.Contains(src, "session.ts") || strings.Contains(src, "requireUser") {
				t.Errorf("%s imports the app's own session:\n%s", name, src)
			}
		}
	}

	noAuth := strings.Replace(strings.Replace(templateModules, "\t\"github.com/flakerimi/weft/warp/auth\"\n", "", 1), "\t\tauth.Module(),\n", "", 1)
	files, _ := planned(t, noAuth, true, "note", "title")
	for _, name := range []string{"web/components/NotesTable.vue", "web/components/NoteView.vue"} {
		if src := files[name]; strings.Contains(src, "Guard") || strings.Contains(src, "perm") || strings.Contains(src, "ession") {
			t.Errorf("%s shows by permission in an app without auth:\n%s", name, src)
		}
	}
	if src := files["web/components/NotesTable.vue"]; !strings.Contains(src, "<DataTable\n    :resource=\"api.notes\"") {
		t.Errorf("NotesTable.vue:\n%s", src)
	}
	// A resource with a bool field emits yesNo; one with an int/float emits number.
	files, _ = planned(t, templateModules, false, "task", "title", "done:bool")
	if view := files["web/components/TaskView.vue"]; !strings.Contains(view, "const yesNo = ") || !strings.Contains(view, "yesNo(record.done)") || strings.Contains(view, "const number = ") {
		t.Errorf("TaskView.vue:\n%s", view)
	}
}

// A model with no string field (only text) links its rows from the id.
// A table with relations is guarded as any other, asks for its choices only
// once the session may read it, and its many_to_many gets a field slot of its
// own, so EntityDialog draws every other field, its dates with useDateFields.
func TestScaffoldRelationPagesUsePermAndDates(t *testing.T) {
	s, err := parseScaffold([]string{"product", "name", "category:belongs_to", "tags:many_to_many", "on:date", "at:datetime:required"})
	if err != nil {
		t.Fatal(err.msg)
	}
	r := newResource(s)
	r.Auth = true
	table, view := r.tableVue(), r.viewVue()
	for _, want := range []string{
		"<Guard perm=\"products:read\">", "perm=\"products\"", "@error=\"listFailed\"",
		"import { requireSession, sessionEnded, useDateFields, wireTimeText, type EntityFieldConfig, type TableColumn } from '@weft/ui'",
		"  if (!(await requireSession({ perm: 'products:read' }))) return\n  categoriesOptions.value = (await api.categories.all())",
		"\nuseDateFields()\n",
		"  { name: 'tag_ids', label: 'Tags' },\n",
		`<template #tag_ids-field="{ state, record }">
      <Select v-if="bindRecord(record)" v-model="state.tag_ids" :items="tagsOptions" multiple placeholder="Tags" />
    </template>`,
	} {
		if !strings.Contains(unindented(table), unindented(want)) {
			t.Errorf("ProductsTable.vue lacks %q:\n%s", want, table)
		}
	}
	// No copy of EntityDialog's date handling, and no form of its own.
	for _, copied := range []string{"#dialog", "setDate", "setLocal", "localOf", "halves", "reactive", "<DatePicker", "<InputTime", "wireToLocal", "localToWire", "wireToDate", "dateToWire"} {
		if strings.Contains(table, copied) {
			t.Errorf("ProductsTable.vue has %q:\n%s", copied, table)
		}
	}
	// Never the browser's own controls, which a Weft component replaces.
	for _, raw := range []string{"<input", `type="date"`, `type="datetime-local"`, "datetime-local"} {
		if strings.Contains(table, raw) {
			t.Errorf("ProductsTable.vue has %q:\n%s", raw, table)
		}
	}
	for _, want := range []string{"<Guard perm=\"products:read\">", "Category: {{ record.category?.name ?? '' }}", "Tags: {{ record.tags.map((r) => r.name).join(', ') }}", "On: {{ wireTimeText(record.on, 'date') }}"} {
		if !strings.Contains(view, want) {
			t.Errorf("ProductView.vue lacks %q:\n%s", want, view)
		}
	}
	r.Auth = false
	if table := r.tableVue(); strings.Contains(table, "ession") || strings.Contains(table, "Guard") || !strings.Contains(table, "onMounted(async () => {\n  categoriesOptions.value") {
		t.Errorf("ProductsTable.vue without auth:\n%s", table)
	}
}

// A user:belongs_to is named by the user's name or, when it is empty, their
// email, in the table and on the record's page; the dialog's field is a Select
// of the users when the session may read them, and the user, read-only,
// otherwise, with the visitor as the new record's user.
func TestScaffoldUserBelongsToPages(t *testing.T) {
	s, err := parseScaffold([]string{"note", "title", "user:belongs_to:nullable"})
	if err != nil {
		t.Fatal(err.msg)
	}
	r := newResource(s)
	r.Auth = true
	table, view := r.tableVue(), r.viewVue()
	for _, want := range []string{
		"import { computed, onMounted, ref } from 'vue'",
		"import { requireSession, sessionEnded, useSession, type EntityFieldConfig, type TableColumn } from '@weft/ui'",
		"  const visitor = await requireSession({ perm: 'notes:read' })\n  if (!visitor) return\n",
		"  canReadUsers.value = useSession().can('users:read')\n",
		"  usersOptions.value = canReadUsers.value ? await allUsers() : [{ label: visitor.name || visitor.email, value: visitor.id }]\n",
		"const l = await api.auth.users({ page, per_page: 100, sort: 'email' })",
		"for (const u of l.items) out.push({ label: u.name || u.email, value: u.id })",
		"{ key: 'user_id', label: 'User', sortable: true, format: (_, row) => userLabel(row.user_id, row.user?.name) },",
		"  { name: 'user_id', label: 'User' },\n",
		"const userDefaults = () => ({ user_id: me.value ?? undefined })",
		":defaults=\"userDefaults\"",
		`<template #user_id-field="{ state, record }">
      <Select v-if="canReadUsers" v-model="state.user_id" :items="usersOptions" placeholder="User" />
      <Input v-else :model-value="userLabel(state.user_id, record?.user?.name)" readonly />
    </template>`,
	} {
		if !strings.Contains(unindented(table), unindented(want)) {
			t.Errorf("NotesTable.vue lacks %q:\n%s", want, table)
		}
	}
	for _, gone := range []string{"InputNumber", "step: 1", "row.user?.name ?? ''"} {
		if strings.Contains(table, gone) {
			t.Errorf("NotesTable.vue has %q:\n%s", gone, table)
		}
	}
	for _, want := range []string{
		"import { entityProblem, requireSession, sessionEnded, useParams, useSession, type SessionUser } from '@weft/ui'",
		"    const visitor = await requireSession({ perm: 'notes:read' })\n    if (!visitor) return\n",
		"      userName.value = await userNameOf(record.value.user_id, record.value.user?.name, visitor)\n",
		"  if (id === visitor.id) return visitor.email\n",
		"  if (useSession().can('users:read')) {\n",
		"<span>User: {{ userName }}</span>",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("NoteView.vue lacks %q:\n%s", want, view)
		}
	}
}

// data.Resource registers six routes, and the generated comments say so,
// with all among the routes :read opens.
func TestScaffoldCommentsSaySixRoutes(t *testing.T) {
	s, err := parseScaffold([]string{"product", "name"})
	if err != nil {
		t.Fatal(err.msg)
	}
	r := newResource(s)
	model, err2 := r.model()
	if err2 != nil {
		t.Fatal(err2)
	}
	if got := strings.Join(strings.Fields(strings.ReplaceAll(string(model), "//", "")), " "); !strings.Contains(got, "its six routes under /api/products") {
		t.Errorf("model.go:\n%s", model)
	}
	for _, auth := range []bool{true, false} {
		r.Auth = auth
		routes, err := r.routes()
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Join(strings.Fields(strings.ReplaceAll(string(routes), "//", "")), " ")
		want := "Register adds the six routes of the products, open to anyone"
		if auth {
			want = "Register adds the six routes of the products, each behind its permission: products:read to list, all and show,"
		}
		if !strings.Contains(got, want) {
			t.Errorf("routes.go with auth %v lacks %q:\n%s", auth, want, routes)
		}
	}
}

// unindented is text with each line's leading spaces taken away.
func unindented(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimLeft(l, " ")
	}
	return strings.Join(lines, "\n")
}

func TestScaffoldLinksFromTheID(t *testing.T) {
	files, _ := planned(t, templateModules, true, "reading", "notes:text", "value:float:required")
	table := files["web/components/ReadingsTable.vue"]
	if !strings.Contains(table, "{ key: 'id', label: 'Id', sortable: true, rowHeader: true },") || !strings.Contains(table, "<template #id-cell=\"{ row }\">") || !strings.Contains(table, "label-key=\"id\"") {
		t.Errorf("ReadingsTable.vue:\n%s", table)
	}
}

// scaffoldedApp is a copy of the installed app, the shop's frame.
func scaffoldedApp(t *testing.T) string {
	t.Helper()
	inTempDir(t, "work")
	app := copyApp(t, ".")
	t.Chdir(app)
	return app
}

// goIn runs go with args in dir and fails the test with its output.
func goIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// In a created app: weft scaffold writes the resource, its Go vets and its
// story test passes over SQLite, weft gen has run, and the client has the
// six routes and the schema.
func TestScaffoldInACreatedApp(t *testing.T) {
	app := scaffoldedApp(t)
	code, out, errs := scaffold(t, "product", "name:string:required:max=120:unique", "price:float:min=0", "sale:float:nullable", "status:enum=draft,live:required")
	if code != 0 {
		t.Fatalf("exit %d: %s%s", code, out, errs)
	}
	wantOut := "Scaffolded product as products:\n" +
		"  app/products/model.go\n  app/products/routes.go\n  app/products/products_test.go\n  app/modules.go (products.Module() added)\n" +
		"  web/components/ProductsTable.vue\n  web/components/ProductView.vue\n  web/pages/products/index.vue\n  web/pages/products/[id].vue\n"
	if !strings.HasPrefix(out, wantOut) || !strings.HasSuffix(out, "Wrote web/.weft-types/api.ts\n") {
		t.Errorf("stdout = %q, want it to start %q and end with weft gen's line", out, wantOut)
	}
	goIn(t, app, "vet", "-tags", "dev", "./...")
	if test := goIn(t, app, "test", "-count=1", "-tags", "dev", "./..."); !strings.Contains(test, "ok  \tmyapp/app/products") {
		t.Errorf("go test did not run the story:\n%s", test)
	}
	src, err := os.ReadFile(filepath.Join(app, "web", ".weft-types", "api.ts"))
	if err != nil {
		t.Fatal(err)
	}
	api := string(src)
	block := apiBlock(api, "products")
	for _, fn := range []string{"list", "show", "create", "update", "remove"} {
		if !regexp.MustCompile(`\basync ` + fn + `\(`).MatchString(block) {
			t.Errorf("api.products has no %s: %q", fn, block)
		}
	}
	if !regexp.MustCompile(`(?m)^  ProductInput: \{$`).MatchString(api) {
		t.Errorf("the client has no schema.ProductInput:\n%s", api)
	}
	// weft routes shows the permission per action.
	var rout, rerr bytes.Buffer
	if code := run([]string{"routes"}, &rout, &rerr); code != 0 || !strings.Contains(rout.String(), "products:delete") {
		t.Errorf("weft routes: exit %d: %s%s", code, &rout, &rerr)
	}
	// A second scaffold of the same name is refused, and changes nothing.
	before := tree(t, filepath.Join(app, "app"))
	if code, _, errs := scaffold(t, "product", "name"); code != 1 || !strings.Contains(errs, "app/products already exists") {
		t.Errorf("a second weft scaffold product: exit %d, %q", code, errs)
	}
	if after := tree(t, filepath.Join(app, "app")); !mapsEqual(before, after) {
		t.Error("the refused second scaffold changed app/")
	}
}

// Every type at once, with --api: only Go is written, it vets, and the
// story passes, the pointers sent and the times kept.
func TestScaffoldEveryTypeAPI(t *testing.T) {
	app := scaffoldedApp(t)
	code, out, errs := scaffold(t, "entry", "title", "body:text:nullable:max=500", "mail:email:required:unique", "site:url:nullable", "count:int:min=1:max=9", "score:float:nullable:min=-1.5", "live:bool", "seen:bool:nullable", "on:date", "at:datetime:nullable", "kind:enum=a,b,c:required", "mood:enum=up,down:nullable", "--api", "--plural", "journal")
	if code != 0 {
		t.Fatalf("exit %d: %s%s", code, out, errs)
	}
	if !strings.HasPrefix(out, "Scaffolded entry as journal:\n") || strings.Contains(out, "web/") && !strings.Contains(out, "web/.weft-types/api.ts") {
		t.Errorf("stdout = %q", out)
	}
	if exists(t, filepath.Join(app, "web", "pages", "journal")) || exists(t, filepath.Join(app, "web", "components", "JournalTable.vue")) {
		t.Error("--api wrote pages")
	}
	goIn(t, app, "vet", "-tags", "dev", "./...")
	if test := goIn(t, app, "test", "-count=1", "-tags", "dev", "./app/journal"); !strings.Contains(test, "ok  \tmyapp/app/journal") {
		t.Errorf("go test:\n%s", test)
	}
}

func TestScaffoldRelationsInACreatedApp(t *testing.T) {
	app := scaffoldedApp(t)

	// 1. Both out-of-order attempts on a fresh app refuse before writing anything.
	before := tree(t, filepath.Join(app, "app"))
	if code, _, errs := scaffold(t, "category", "name:string:required:unique", "products:has_many"); code != 1 ||
		!strings.Contains(errs, "weft scaffold: field \"products\" is has_many with products, which app/modules.go does not list; scaffold category without products:has_many first, then run weft scaffold product name:string category:belongs_to, then add ProductIDs []int64 `json:\"product_ids\" warp:\"readonly\" data:\"has_many=products\"` to app/categories/model.go.") {
		t.Fatalf("out-of-order category has_many: exit %d, %q", code, errs)
	}
	if code, _, errs := scaffold(t, "product", "name:string:required:unique", "category:belongs_to"); code != 1 ||
		!strings.Contains(errs, `weft scaffold: field "category" belongs_to categories, which app/modules.go does not list; run weft scaffold category name:string first.`) {
		t.Fatalf("out-of-order product belongs_to: exit %d, %q", code, errs)
	}
	if after := tree(t, filepath.Join(app, "app")); !mapsEqual(before, after) {
		t.Fatal("refused relation scaffolds changed app/")
	}

	// 2. Working order: three-level belongs_to chain (section -> category -> product),
	// custom --plural (brand --plural makers), user:belongs_to (targeting auth's users),
	// and target with min constraints (team name:string:required:min=8 rank:int:required:min=10 -> ticket).
	if code, out, errs := scaffold(t, "section", "name:string:required:unique"); code != 0 {
		t.Fatalf("scaffold section: exit %d: %s%s", code, out, errs)
	}
	if code, out, errs := scaffold(t, "category", "name:string:required:unique", "section:belongs_to"); code != 0 {
		t.Fatalf("scaffold category: exit %d: %s%s", code, out, errs)
	}
	if code, out, errs := scaffold(t, "tag", "name:string:required:unique"); code != 0 {
		t.Fatalf("scaffold tag: exit %d: %s%s", code, out, errs)
	}
	if code, out, errs := scaffold(t, "brand", "name:string:required:unique", "--plural", "makers"); code != 0 {
		t.Fatalf("scaffold brand --plural makers: exit %d: %s%s", code, out, errs)
	}
	// R4-M4: Put a helper struct ABOVE Brand in app/makers/model.go and verify inspectModelSingular still resolves brand:belongs_to to makers.
	makerModelPath := filepath.Join(app, "app", "makers", "model.go")
	makerModelBytes, err := os.ReadFile(makerModelPath)
	if err != nil {
		t.Fatal(err)
	}
	makerWithHelper := strings.Replace(string(makerModelBytes),
		"type Brand struct {\n",
		"type MakerMeta struct {\n\tNote string `json:\"note\"`\n}\n\ntype Brand struct {\n",
		1)
	if err := os.WriteFile(makerModelPath, []byte(makerWithHelper), 0o644); err != nil {
		t.Fatal(err)
	}
	// The dates beside many_to_many: the dialog the table draws itself has date and time controls too.
	if code, out, errs := scaffold(t, "product", "name:string:required:unique", "category:belongs_to", "brand:belongs_to:nullable", "user:belongs_to:nullable", "tags:many_to_many", "launch_on:date", "ends_at:datetime:required"); code != 0 {
		t.Fatalf("scaffold product: exit %d: %s%s", code, out, errs)
	}
	// R3-I1: --plural parent with has_many (vendor --plural suppliers -> item vendor:belongs_to -> paste printed ItemIDs line with :vendor_id).
	if code, _, errs := scaffold(t, "vendor", "name:string:required:unique", "items:has_many", "--plural", "suppliers", "--api"); code != 1 ||
		!strings.Contains(errs, `ItemIDs []int64 `+"`"+`json:"item_ids" warp:"readonly" data:"has_many=items:vendor_id"`+"`") {
		t.Fatalf("out-of-order --plural vendor has_many: exit %d, %q", code, errs)
	}
	if code, out, errs := scaffold(t, "vendor", "name:string:required:unique", "--plural", "suppliers", "--api"); code != 0 {
		t.Fatalf("scaffold vendor --plural suppliers: exit %d: %s%s", code, out, errs)
	}
	if code, out, errs := scaffold(t, "item", "name:string:required:unique", "vendor:belongs_to", "--api"); code != 0 {
		t.Fatalf("scaffold item: exit %d: %s%s", code, out, errs)
	}
	supModelPath := filepath.Join(app, "app", "suppliers", "model.go")
	supModelBytes, err := os.ReadFile(supModelPath)
	if err != nil {
		t.Fatal(err)
	}
	updatedSupModel := strings.Replace(string(supModelBytes),
		"\tName string `json:\"name\" warp:\"required,unique\" data:\"sort,search\"`\n}",
		"\tName    string  `json:\"name\" warp:\"required,unique\" data:\"sort,search\"`\n\tItemIDs []int64 `json:\"item_ids\" warp:\"readonly\" data:\"has_many=items:vendor_id\"`\n}",
		1)
	if err := os.WriteFile(supModelPath, []byte(updatedSupModel), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := scaffold(t, "team", "name:string:required:min=8", "rank:int:required:min=10", "--api"); code != 0 {
		t.Fatalf("scaffold team: exit %d: %s%s", code, out, errs)
	}
	// R3-M1: A helper struct in app/teams/model.go is ignored by parseTargetModelFields,
	// whereas a required field on Team with an unsamplable type (such as int32) refuses up front naming the file and field.
	teamModelPath := filepath.Join(app, "app", "teams", "model.go")
	teamModelOrig, err := os.ReadFile(teamModelPath)
	if err != nil {
		t.Fatal(err)
	}
	teamWithUnsamplable := strings.Replace(string(teamModelOrig),
		"type Team struct {\n\tdata.Record\n",
		"type TeamStats struct {\n\tCount int64 `json:\"count\" warp:\"required\"`\n}\n\ntype Team struct {\n\tdata.Record\n\tSize int32 `json:\"size\" warp:\"required\"`\n",
		1)
	if err := os.WriteFile(teamModelPath, []byte(teamWithUnsamplable), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := scaffold(t, "ticket", "name:string:required", "team:belongs_to", "user:belongs_to", "--api"); code != 1 ||
		!strings.Contains(errs, "app/teams/model.go") || !strings.Contains(errs, "Team.Size") {
		t.Fatalf("unsamplable required field on target Team: exit %d, %q", code, errs)
	}
	teamWithHelperOnly := strings.Replace(string(teamModelOrig),
		"type Team struct {\n\tdata.Record\n",
		"type TeamStats struct {\n\tCount int64 `json:\"count\" warp:\"required\"`\n}\n\ntype Team struct {\n\tdata.Record\n",
		1)
	if err := os.WriteFile(teamModelPath, []byte(teamWithHelperOnly), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := scaffold(t, "ticket", "name:string:required", "team:belongs_to", "user:belongs_to", "--api"); code != 0 {
		t.Fatalf("scaffold ticket with helper struct in teams/model.go: exit %d: %s%s", code, out, errs)
	}

	// Verify ProductsTable.vue renders the many_to_many picker in DataTable's #tag_ids-field slot (never #toolbar)
	// and does not override resource.update with a toolbar ref that wipes tags on edit.
	prodTableBytes, err := os.ReadFile(filepath.Join(app, "web", "components", "ProductsTable.vue"))
	if err != nil {
		t.Fatal(err)
	}
	prodTable := string(prodTableBytes)
	if strings.Contains(prodTable, "#toolbar") || strings.Contains(prodTable, "selectedM2M") || !strings.Contains(prodTable, "<template #tag_ids-field=\"{ state, record }\">") || !strings.Contains(prodTable, "v-model=\"state.tag_ids\"") || !strings.Contains(prodTable, "delete patch.tag_ids") {
		t.Fatalf("ProductsTable.vue must bind state.tag_ids in #tag_ids-field and omit unchanged tag_ids on update:\n%s", prodTable)
	}

	// 3. Step 3 of the documented sequence: add the printed ProductIDs line to app/categories/model.go, and regenerate types.
	catModelPath := filepath.Join(app, "app", "categories", "model.go")
	catModelBytes, err := os.ReadFile(catModelPath)
	if err != nil {
		t.Fatal(err)
	}
	updatedCatModel := strings.Replace(string(catModelBytes),
		"\tSection   *data.Ref `json:\"section,omitempty\" warp:\"readonly\"`\n}",
		"\tSection    *data.Ref `json:\"section,omitempty\" warp:\"readonly\"`\n\tProductIDs []int64   `json:\"product_ids\" warp:\"readonly\" data:\"has_many=products\"`\n}",
		1)
	if err := os.WriteFile(catModelPath, []byte(updatedCatModel), 0o644); err != nil {
		t.Fatal(err)
	}
	var gout, gerr bytes.Buffer
	if code := run([]string{"gen"}, &gout, &gerr); code != 0 {
		t.Fatalf("weft gen after adding ProductIDs: exit %d: %s%s", code, &gout, &gerr)
	}

	// 4. Verify Go vet, all story tests (including real target seeding, min constraints, 3-level chain, user:belongs_to, and relation assertions), and pnpm typecheck on the generated relation pages!
	goIn(t, app, "vet", "-tags", "dev", "./...")
	for _, pkg := range []string{"./app/sections", "./app/categories", "./app/tags", "./app/makers", "./app/products", "./app/suppliers", "./app/items", "./app/teams", "./app/tickets"} {
		if test := goIn(t, app, "test", "-count=1", "-tags", "dev", pkg); !strings.Contains(test, "ok  \t") {
			t.Errorf("go test %s:\n%s", pkg, test)
		}
	}
	cmd := exec.Command("pnpm", "typecheck")
	cmd.Dir = app
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("pnpm typecheck on relation pages: %v\n%s", err, out)
	}
}

// An app whose modules have no auth gets open routes, a one-line note, and
// a story with no login in it, which passes.
func TestScaffoldWithoutAuthInACreatedApp(t *testing.T) {
	app := scaffoldedApp(t)
	file := filepath.Join(app, "app", "modules.go")
	src, _ := os.ReadFile(file)
	open := strings.Replace(strings.Replace(string(src), "\t\"github.com/flakerimi/weft/warp/auth\"\n", "", 1), "\t\tauth.Module(),\n", "", 1)
	os.WriteFile(file, []byte(open), 0o644)
	code, out, errs := scaffold(t, "note", "title:string:required", "--api")
	if code != 0 {
		t.Fatalf("exit %d: %s%s", code, out, errs)
	}
	if note := "weft scaffold: app/modules.go lists no auth module, so the routes of notes are open to anyone; to guard them, add auth.Module() and give data.Resource data.PerAction(auth.Per(\"notes\")).\n"; !strings.Contains(out, note) {
		t.Errorf("stdout = %q, want the note %q", out, note)
	}
	goIn(t, app, "vet", "-tags", "dev", "./...")
	if test := goIn(t, app, "test", "-count=1", "-tags", "dev", "./app/notes"); !strings.Contains(test, "ok  \tmyapp/app/notes") {
		t.Errorf("go test:\n%s", test)
	}
}

// The whole way, as a person goes it: weft create, weft scaffold with the
// pages, weft build, the type check, and the pages driven in a browser.
func TestScaffoldedPagesInBrowser(t *testing.T) {
	app := scaffoldedApp(t)
	if code, out, errs := scaffold(t, "tag", "name:string:required:unique"); code != 0 {
		t.Fatalf("weft scaffold tag: exit %d: %s%s", code, out, errs)
	}
	if code, out, errs := scaffold(t, "product", "name:string:required:unique", "price:float:min=0", "sale:float:nullable", "status:enum=draft,live:required", "tags:many_to_many", "launch_on:date", "ends_at:datetime", "user:belongs_to:nullable", "cover:image:max=5MB"); code != 0 {
		t.Fatalf("weft scaffold product: exit %d: %s%s", code, out, errs)
	}
	if out, err := exec.Command("pnpm", "typecheck").CombinedOutput(); err != nil {
		t.Fatalf("pnpm typecheck: %v\n%s", err, out)
	}
	if code, out, errs := build(t); code != 0 {
		t.Fatalf("weft build: exit %d: %s%s", code, out, errs)
	}
	bin := filepath.Join(app, "myapp"+exeSuffix(runtime.GOOS))
	url, token, _ := startApp(t, bin, app)
	for path, want := range map[string]string{
		"/products":    `<weft-island data-id="ProductsTable"`,
		"/products/42": `data-weft-route="/products/:id"`,
	} {
		if code, body := get(t, url+path); code != 200 || !strings.Contains(body, want) {
			t.Errorf("GET %s = %d, want 200 with %q: %s", path, code, want, body)
		}
	}
	browser := browserPath()
	if browser == "" {
		t.Skip("no Chrome or Chromium is installed; set WEFT_BROWSER to drive the pages in one")
	}
	// The script is the test's own, kept beside it in cmd/weft/testdata.
	script := filepath.Join(repoCmdWeft, "testdata", "scaffold-browser.mjs")
	cmd := exec.Command("node", script, browser, url, url+"/setup#token="+token, t.TempDir(), bin)
	cmd.Dir = app
	t.Logf("drove the scaffolded pages:\n%s", driveBrowser(t, cmd, "the scaffolded pages in "+browser))
}

// repoCmdWeft is cmd/weft, found while the test binary still runs there.
var repoCmdWeft = func() string {
	wd, _ := os.Getwd()
	return wd
}()

// A resource named as a package app/modules.go imports already (events, as
// Warp's own module is) is imported as <name>app, and listed by that name.
func TestAddModuleAliasesANameTaken(t *testing.T) {
	src := strings.Replace(templateModules, "\"github.com/flakerimi/weft/warp/data\"", "\"github.com/flakerimi/weft/warp/data\"\n\t\"github.com/flakerimi/weft/warp/events\"", 1)
	out, _, used, err := addModule([]byte(src), "myapp/app/events", "events")
	if used != "eventsapp" {
		t.Errorf("used = %q, want eventsapp", used)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\teventsapp \"myapp/app/events\"\n", "\t\teventsapp.Module(),\n", "\t\"github.com/flakerimi/weft/warp/events\"\n"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("modules.go lacks %q:\n%s", want, out)
		}
	}
	// A name not taken is imported plainly, as before.
	out, _, _, err = addModule([]byte(templateModules), "myapp/app/events", "events")
	if err != nil || !strings.Contains(string(out), "\t\"myapp/app/events\"\n") || strings.Contains(string(out), "eventsapp") {
		t.Errorf("a free name: %v\n%s", err, out)
	}
}

// The story's samples are files a reader opens, not only signatures the
// upload's check takes: each image is one pixel, and the PDF has its
// cross-reference table and trailer.
func TestScaffoldSamplesAreRealFiles(t *testing.T) {
	for name, lit := range map[string]string{"jpeg": sampleJPEGLit, "gif": sampleGIFLit} {
		cfg, format, err := image.DecodeConfig(strings.NewReader(lit))
		if err != nil || format != name || cfg.Width != 1 || cfg.Height != 1 {
			t.Errorf("the %s sample decodes as %s %dx%d (%v), want 1x1", name, format, cfg.Width, cfg.Height, err)
		}
	}
	// RIFF's length is that of what follows it, and the lossless chunk's its own.
	if w := sampleWebPLit; len(w) != 34 || w[:4] != "RIFF" || int(w[4]) != len(w)-8 || w[8:16] != "WEBPVP8L" || int(w[16]) != len(w)-20-1 {
		t.Errorf("the WebP sample is not a whole lossless file: %q", w)
	}
	pdf := samplePDFLit
	at := strings.LastIndex(pdf, "startxref\n")
	var xref int
	if _, err := fmt.Sscanf(pdf[at:], "startxref\n%d", &xref); err != nil || !strings.HasPrefix(pdf[xref:], "xref\n0 4\n") || !strings.Contains(pdf, "trailer\n<</Size 4/Root 1 0 R>>") || !strings.HasSuffix(pdf, "%%EOF\n") {
		t.Errorf("the PDF sample has no cross-reference table where startxref says (%d, %v)", xref, err)
	}
	for kind, size := range map[string]int{"image/jpeg": len(sampleJPEGLit), "image/gif": len(sampleGIFLit), "image/webp": len(sampleWebPLit), "application/pdf": len(samplePDFLit)} {
		if _, _, got, ok := (scaffoldField{Type: "file", Accept: kind}).fileSample(); !ok || got != size {
			t.Errorf("fileSample(%s) says %d B, and the sample is %d B", kind, got, size)
		}
	}
}
