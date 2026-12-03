package main

import (
	"fmt"
	"go/format"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// resource is a scaffoldSpec with every name weft scaffold writes.
type resource struct {
	scaffoldSpec
	Module       string            // the app's module path
	TargetAPIs   map[string]string // a relation's target plural to its group in the client, when its module is named otherwise (events to eventsapp)
	ModuleName   string            // the name of the resource's own module; the plural, or <plural>app when app/modules.go imports a package of that name
	Type         string            // Product
	API          string            // products, as weft gen names api.products
	Table, View  string            // ProductsTable, ProductView
	Auth         bool              // app/modules.go lists auth.Module(): the pages show by permission
	SeedOrder    []string          // target plurals in topological dependency order for story()
	TargetBodies map[string]string // target plural -> Go literal for seeding a target record in story()
}

func newResource(s scaffoldSpec) *resource {
	return &resource{scaffoldSpec: s, Type: pascal(s.Name), API: camel(s.Plural), Table: pascal(s.Plural) + "Table", View: pascal(s.Name) + "View"}
}

// labelField is the field that names a record (its link in the table, its
// title on its page): the first string field, or id when there is none.
func (r *resource) labelField() string {
	for _, f := range r.Fields {
		if f.Type == "string" {
			return f.Name
		}
	}
	return "id"
}

func (r *resource) usesTime() bool {
	for _, f := range r.Fields {
		if f.Type == "date" || f.Type == "datetime" {
			return true
		}
	}
	return false
}

func (r *resource) usesFile() bool {
	for _, f := range r.Fields {
		if f.isFile() {
			return true
		}
	}
	return false
}

// fileSample is the smallest file the story uploads to an image or file
// field: one of the field's first accepted type, as the server will sniff it.
// ok is false when weft scaffold has no sample of that type.
func (f scaffoldField) fileSample() (name, dataExpr string, size int, ok bool) {
	kind := "image/png"
	if f.Type == "file" {
		kind = "text/plain" // a file field without accept= takes any type
		if f.Accept != "" {
			first, _, _ := strings.Cut(f.Accept, "|")
			kind = strings.ToLower(strings.TrimSpace(first))
		}
	}
	switch {
	case kind == "image/png":
		return "sample.png", "samplePNG", 67, true
	case kind == "image/jpeg":
		return "sample.jpg", "sampleJPEG", 375, true
	case kind == "image/gif":
		return "sample.gif", "sampleGIF", 35, true
	case kind == "image/webp":
		return "sample.webp", "sampleWebP", 34, true
	case kind == "application/pdf":
		return "sample.pdf", "samplePDF", 306, true
	case kind == "text/plain": // what the server sniffs any text as: text/csv has no sample
		return "sample.txt", `[]byte("a")`, 1, true
	}
	return "", "", 0, false
}

func (f scaffoldField) sampleUploadBytes() (name, dataExpr string) {
	name, dataExpr, _, _ = f.fileSample()
	return name, dataExpr
}

func (r *resource) model() ([]byte, error) {
	var b strings.Builder
	b.WriteString(wrap("// ", fmt.Sprintf("Package %s keeps the %s: the model, kept in the %s table, and its six routes under /api/%s. weft scaffold wrote it; it is yours to change.", r.Plural, human(r.Plural), r.Plural, r.Plural)))
	fmt.Fprintf(&b, "package %s\n\n", r.Plural)
	if r.usesTime() {
		b.WriteString("import (\n\t\"time\"\n\n\t\"github.com/flakerimi/weft/warp/data\"\n)\n\n")
	} else {
		b.WriteString("import \"github.com/flakerimi/weft/warp/data\"\n\n")
	}
	b.WriteString(wrap("// ", fmt.Sprintf("%s is one %s. Its id and two times come from data.Record and are set by the store.", r.Type, human(r.Name))))
	fmt.Fprintf(&b, "type %s struct {\n\tdata.Record\n", r.Type)
	for _, f := range r.Fields {
		fmt.Fprintf(&b, "\t%s %s `%s`\n", f.goName(), f.goType(), f.tag())
		switch f.Type {
		case "belongs_to":
			fmt.Fprintf(&b, "\t%s *data.Ref `json:%q warp:\"readonly\"`\n", pascal(f.Name), f.Name+",omitempty")
		case "many_to_many":
			plural := pluralOf(singularOf(f.Name))
			fmt.Fprintf(&b, "\t%s []data.Ref `json:%q warp:\"readonly\"`\n", pascal(plural), plural)
		}
	}
	b.WriteString("}\n")
	return format.Source([]byte(b.String()))
}

func (r *resource) routes() ([]byte, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "package %s\n\nimport (\n\t\"github.com/flakerimi/weft/warp\"\n", r.Plural)
	if r.Auth {
		b.WriteString("\t\"github.com/flakerimi/weft/warp/auth\"\n")
	}
	b.WriteString("\t\"github.com/flakerimi/weft/warp/data\"\n)\n\ntype module struct{}\n\n")
	fmt.Fprintf(&b, "func (module) Name() string { return %q }\n\n", r.moduleName())
	if r.Auth {
		b.WriteString(wrap("// ", fmt.Sprintf("Register adds the six routes of the %[1]s, each behind its permission: %[2]s:read to list, all and show, %[2]s:create, %[2]s:edit and %[2]s:delete.", human(r.Plural), r.Plural)))
	} else {
		b.WriteString(wrap("// ", fmt.Sprintf("Register adds the six routes of the %s, open to anyone, since app/modules.go lists no login module.", human(r.Plural))))
	}
	fmt.Fprintf(&b, "func (module) Register(app *warp.App) error {\n\tstore := data.NewStore[%s](data.For(app), %q)\n", r.Type, r.Plural)
	// A module under another name than its resource's names its routes by
	// the action alone, as one named for it does.
	byAction := ""
	if r.moduleName() != r.Plural {
		byAction = ", data.ByAction()"
	}
	if r.Auth {
		fmt.Fprintf(&b, "\tdata.Resource(app, %q, store, data.PerAction(auth.Per(%q))%s)\n", "/"+r.Plural, r.Plural, byAction)
	} else {
		fmt.Fprintf(&b, "\tdata.Resource(app, %q, store%s)\n", "/"+r.Plural, byAction)
	}
	b.WriteString("\treturn nil\n}\n\n// Module returns the module, for app/modules.go to list.\nfunc Module() warp.Module { return module{} }\n")
	return format.Source([]byte(b.String()))
}

// body is the Go literal of a record's body: every field at sample i.
func (r *resource) body(all [][3]sample, i int) string {
	var parts []string
	for k, f := range r.Fields {
		if f.Type == "has_many" {
			continue
		}
		parts = append(parts, fmt.Sprintf("%q: %s", f.jsonName(), all[k][i].lit))
	}
	return "map[string]any{" + strings.Join(parts, ", ") + "}"
}

// story is the resource's test over HTTP: two records made, listed sorted,
// searched and filtered, one field changed, one record deleted, and, behind
// auth, every route refused without a session. What each list holds is
// worked out here, from the values sent.
func (r *resource) story() ([]byte, error) {
	all := make([][3]sample, len(r.Fields))
	for k, f := range r.Fields {
		all[k], _ = f.samples() // parseField has checked there are some
	}
	// The field the PATCH changes: the first whose third value differs from
	// the first record's and, when unique, from the second's.
	patch := -1
	for k, f := range r.Fields {
		if relationTypes[f.Type] {
			continue
		}
		s := all[k]
		if s[2].lit != s[0].lit && (!f.Unique || s[2].lit != s[1].lit) {
			patch = k
			break
		}
	}
	if patch < 0 {
		for k, f := range r.Fields {
			if !relationTypes[f.Type] {
				patch = k
				break
			}
		}
	}
	if patch < 0 {
		patch = 0
	}
	pf := r.Fields[patch]
	usesTime := pf.Type == "date" || pf.Type == "datetime"
	usesFile := r.usesFile()
	pkg, typ, api := r.Plural, r.Plural+"."+r.Type, "/api/"+r.Plural

	seedTargets := r.SeedOrder
	if len(seedTargets) == 0 {
		seenSeed := map[string]bool{}
		for _, f := range r.Fields {
			switch f.Type {
			case "belongs_to", "many_to_many":
				target := f.targetTable()
				if !seenSeed[target] {
					seenSeed[target] = true
					seedTargets = append(seedTargets, target)
				}
			}
		}
	}
	for k, f := range r.Fields {
		if f.Type == "belongs_to" {
			target := f.targetTable()
			v := "seed_" + target + ".ID"
			for i := range all[k] {
				all[k][i].lit = v
			}
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "package %s_test\n\nimport (\n", pkg)
	if usesFile {
		fmt.Fprintf(&b, "\t\"bytes\"\n\t%s \"mime/multipart\"\n", r.multipartName())
	}
	b.WriteString("\t\"net/http\"\n")
	if usesFile {
		b.WriteString("\t\"net/http/httptest\"\n")
	}
	b.WriteString("\t\"path/filepath\"\n\t\"slices\"\n\t\"strconv\"\n\t\"testing\"\n")
	if usesTime {
		b.WriteString("\t\"time\"\n")
	}
	b.WriteString("\n")
	if r.Auth {
		b.WriteString("\t\"github.com/flakerimi/weft/warp/auth/authtest\"\n")
	}
	fmt.Fprintf(&b, "\t\"github.com/flakerimi/weft/warp/data\"\n\t\"github.com/flakerimi/weft/warp/warptest\"\n\n\t%q\n\t%q\n\n\t_ \"modernc.org/sqlite\"\n)\n\n", r.Module+"/app", r.Module+"/app/"+pkg)
	if usesFile {
		b.WriteString("// samplePNG is a 1x1 PNG for testing image and file fields.\nvar samplePNG = []byte{\n\t0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a,\n\t0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',\n\t0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89,\n\t0x00, 0x00, 0x00, 0x0a, 'I', 'D', 'A', 'T', 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00, 0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4,\n\t0x00, 0x00, 0x00, 0x00, 'I', 'E', 'N', 'D', 0xae, 0x42, 0x60, 0x82,\n}\n\n")
		// The other samples the fields use, each declared once.
		for _, v := range []struct{ name, lit string }{{"sampleJPEG", sampleJPEGLit}, {"sampleGIF", sampleGIFLit}, {"sampleWebP", sampleWebPLit}, {"samplePDF", samplePDFLit}} {
			if slices.ContainsFunc(r.Fields, func(f scaffoldField) bool {
				_, expr := f.sampleUploadBytes()
				return f.isFile() && expr == v.name
			}) {
				fmt.Fprintf(&b, "// %s is a one-pixel image, or a one-page document, for the story's uploads.\nvar %s = []byte(%q)\n\n", v.name, v.name, v.lit)
			}
		}
		b.WriteString(strings.Replace("// upload sends one file to path as multipart/form-data and returns the pending data.File.\nfunc upload(t *testing.T, c *warptest.Client, path, name string, content []byte) data.File {\n\tt.Helper()\n\tvar buf bytes.Buffer\n\tmw := MP.NewWriter(&buf)\n\tpart, err := mw.CreateFormFile(\"file\", name)\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n\tif _, err := part.Write(content); err != nil {\n\t\tt.Fatal(err)\n\t}\n\tif err := mw.Close(); err != nil {\n\t\tt.Fatal(err)\n\t}\n\treq := httptest.NewRequest(http.MethodPost, \"http://warptest.local\"+path, &buf)\n\treq.Header.Set(\"Origin\", \"http://warptest.local\")\n\treq.Header.Set(\"Content-Type\", mw.FormDataContentType())\n\tvar out data.File\n\tc.Do(req).Want(http.StatusCreated).JSON(&out)\n\treturn out\n}\n\n", "MP.", r.multipartName()+".", 1))
	}
	b.WriteString("// start starts the app's modules over a database file of the test's own.\nfunc start(t *testing.T) *warptest.Client {\n\tt.Helper()\n\treturn warptest.New(t, map[string]string{\n")
	b.WriteString("\t\t\"DB_DRIVER\": \"sqlite\",\n\t\t\"DB_URL\": \"file:\" + filepath.Join(t.TempDir(), \"data\", \"test.db\"),\n")
	if usesFile {
		b.WriteString("\t\t\"STORAGE_DIR\": filepath.Join(t.TempDir(), \"data\", \"files\"),\n")
	}
	if r.Auth {
		b.WriteString("\t\t\"AUTH_SECRET\": \"a secret for tests that is long enough to sign\",\n\t\t\"AUTH_OWNER_EMAIL\": \"owner@example.com\",\n")
	}
	b.WriteString("\t}, app.Modules()...)\n}\n\n")
	fmt.Fprintf(&b, "// idsOf lists the ids of a page of %s, in order.\nfunc idsOf(l data.List[%s]) []int64 {\n\tout := []int64{}\n\tfor _, v := range l.Items {\n\t\tout = append(out, v.ID)\n\t}\n\treturn out\n}\n\n", human(r.Plural), typ)
	fmt.Fprintf(&b, "// idOf is the %s's id as a path segment.\nfunc idOf(v %s) string { return strconv.FormatInt(v.ID, 10) }\n\n", human(r.Name), typ)

	story := fmt.Sprintf("The story over HTTP, as weft scaffold wrote it: two %s are made, listed sorted, searched and filtered; one field of one changes, and the other is deleted.", human(r.Plural))
	if r.Auth {
		story = fmt.Sprintf("The story over HTTP, as weft scaffold wrote it: the owner signs in and makes two %s, lists them sorted, searched and filtered, changes one field of one and deletes the other; with no session every route is refused.", human(r.Plural))
	}
	b.WriteString(wrap("// ", story))
	b.WriteString("func TestStory(t *testing.T) {\n\tc := start(t)\n")
	if r.Auth {
		b.WriteString("\tauthtest.Owner(t, c)\n")
	}
	for _, target := range seedTargets {
		v := "seed_" + target
		if target == "users" {
			fmt.Fprintf(&b, "\t%s := data.Ref{ID: 1}\n", v)
			continue
		}
		seedBody := r.TargetBodies[target]
		if seedBody == "" {
			seedBody = `map[string]any{"name": "alpha"}`
		}
		fmt.Fprintf(&b, "\tvar %s data.Ref\n", v)
		fmt.Fprintf(&b, "\tc.Post(%q, %s).Want(http.StatusCreated).JSON(&%s)\n", "/api/"+target, seedBody, v)
	}
	fmt.Fprintf(&b, "\n\tvar first, second %s\n", typ)
	for _, f := range r.Fields {
		if f.isFile() {
			name, dataExpr := f.sampleUploadBytes()
			upPath := "/api/files/" + r.Plural + "/" + f.jsonName()
			fmt.Fprintf(&b, "\tup0_%s := upload(t, c, %q, %q, %s)\n", f.Name, upPath, name, dataExpr)
			fmt.Fprintf(&b, "\tup1_%s := upload(t, c, %q, %q, %s)\n", f.Name, upPath, name, dataExpr)
		}
	}
	fmt.Fprintf(&b, "\tc.Post(%q, %s).Want(http.StatusCreated).JSON(&first)\n", api, r.body(all, 0))
	fmt.Fprintf(&b, "\tc.Post(%q, %s).Want(http.StatusCreated).JSON(&second)\n", api, r.body(all, 1))
	b.WriteString("\tif first.ID == 0 || second.ID == 0 || first.ID == second.ID || first.CreatedAt.IsZero() {\n\t\tt.Fatalf(\"POST answered %+v and %+v\", first, second)\n\t}\n")
	for _, f := range r.Fields {
		switch f.Type {
		case "belongs_to":
			target := f.targetTable()
			refGo := pascal(f.Name)
			fmt.Fprintf(&b, "\tif first.%s == nil || first.%s.ID != seed_%s.ID {\n\t\tt.Fatalf(\"first.%s = %%+v, want id %%d\", first.%s, seed_%s.ID)\n\t}\n", refGo, refGo, target, refGo, refGo, target)
		case "has_many":
			fmt.Fprintf(&b, "\tif first.%s == nil || len(first.%s) != 0 {\n\t\tt.Fatalf(\"first.%s = %%v, want []\", first.%s)\n\t}\n", f.goName(), f.goName(), f.goName(), f.goName())
		case "image", "file":
			fmt.Fprintf(&b, "\tif first.%s == nil || first.%s.ID != up0_%s.ID || first.%s.URL == \"\" {\n\t\tt.Fatalf(\"first.%s = %%+v, want id %%d with a URL\", first.%s, up0_%s.ID)\n\t}\n", f.goName(), f.goName(), f.Name, f.goName(), f.goName(), f.goName(), f.Name)
			fmt.Fprintf(&b, "\tc.Get(first.%s.URL).Want(http.StatusOK)\n", f.goName())
		}
	}
	b.WriteString("\n")

	// The lists: by id both ways, then the first search field's and the
	// first filter field's value of the second record.
	type list struct{ query, want string }
	ids := func(match func(i int) bool) string {
		var w []string
		for i, n := range []string{"first.ID", "second.ID"} {
			if match(i) {
				w = append(w, n)
			}
		}
		return "[]int64{" + strings.Join(w, ", ") + "}"
	}
	lists := []list{{"?sort=id", "[]int64{first.ID, second.ID}"}, {"?sort=-id", "[]int64{second.ID, first.ID}"}}
	for k, f := range r.Fields {
		if relationTypes[f.Type] || f.isFile() || f.listTags() == "sort" || f.Type == "enum" || f.Type == "bool" {
			continue
		}
		q := all[k][1].query
		lists = append(lists, list{"?q=" + url.QueryEscape(q) + "&sort=id", ids(func(i int) bool {
			for j, g := range r.Fields {
				if textTypes[g.Type] && strings.Contains(strings.ToLower(all[j][i].query), strings.ToLower(q)) {
					return true
				}
			}
			return false
		})})
		break
	}
	for k, f := range r.Fields {
		if f.Type != "enum" && f.Type != "bool" {
			continue
		}
		v := all[k][1].query
		lists = append(lists, list{"?" + url.QueryEscape("filter["+f.Name+"]") + "=" + url.QueryEscape(v) + "&sort=id", ids(func(i int) bool { return all[k][i].query == v })})
		break
	}
	b.WriteString("\tfor _, tc := range []struct {\n\t\tquery string\n\t\twant  []int64\n\t}{\n")
	for _, l := range lists {
		fmt.Fprintf(&b, "\t\t{%q, %s},\n", l.query, l.want)
	}
	fmt.Fprintf(&b, "\t} {\n\t\tvar l data.List[%s]\n\t\tc.Get(%q + tc.query).Want(http.StatusOK).JSON(&l)\n", typ, api)
	fmt.Fprintf(&b, "\t\tif got := idsOf(l); !slices.Equal(got, tc.want) || l.Total != len(tc.want) {\n\t\t\tt.Errorf(\"GET %s%%s = %%v of %%d, want %%v\", tc.query, got, l.Total, tc.want)\n\t\t}\n\t}\n\n", api)

	field := "changed." + pf.goName()
	fmt.Fprintf(&b, "\t// Only %s changes.\n\tvar changed %s\n", pf.jsonName(), typ)
	if pf.isFile() {
		name, dataExpr := pf.sampleUploadBytes()
		upPath := "/api/files/" + r.Plural + "/" + pf.jsonName()
		fmt.Fprintf(&b, "\tup2_%s := upload(t, c, %q, %q, %s)\n", pf.Name, upPath, name, dataExpr)
	}
	fmt.Fprintf(&b, "\tc.Patch(%q+idOf(first), map[string]any{%q: %s}).Want(http.StatusOK).JSON(&changed)\n", api+"/", pf.jsonName(), all[patch][2].lit)
	fmt.Fprintf(&b, "\tif %s || changed.ID != first.ID || !changed.CreatedAt.Equal(first.CreatedAt) {\n\t\tt.Errorf(\"PATCH %s answered %%+v\", changed)\n\t}\n", all[patch][2].differs(field), pf.jsonName())
	fmt.Fprintf(&b, "\tvar shown %s\n\tc.Get(%q + idOf(first)).Want(http.StatusOK).JSON(&shown)\n", typ, api+"/")
	fmt.Fprintf(&b, "\tif %s {\n\t\tt.Errorf(\"GET after the PATCH = %%+v\", shown)\n\t}\n", all[patch][2].differs("shown."+pf.goName()))
	for _, f := range r.Fields {
		if f.Type == "many_to_many" {
			target := f.targetTable()
			idsGo := f.goName()
			refsGo := pascal(pluralOf(singularOf(f.Name)))
			fmt.Fprintf(&b, "\tc.Patch(%q+idOf(first), map[string]any{%q: []int64{seed_%s.ID}}).Want(http.StatusOK).JSON(&changed)\n", api+"/", f.jsonName(), target)
			fmt.Fprintf(&b, "\tif !slices.Equal(changed.%s, []int64{seed_%s.ID}) || len(changed.%s) != 1 || changed.%s[0].ID != seed_%s.ID {\n\t\tt.Errorf(\"PATCH %s answered %%+v\", changed)\n\t}\n", idsGo, target, refsGo, refsGo, target, f.jsonName())
		}
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "\tc.Delete(%q + idOf(second)).Want(http.StatusNoContent)\n", api+"/")
	fmt.Fprintf(&b, "\tc.Get(%q + idOf(second)).Want(http.StatusNotFound)\n", api+"/")
	fmt.Fprintf(&b, "\tvar left data.List[%s]\n\tc.Get(%q).Want(http.StatusOK).JSON(&left)\n", typ, api)
	b.WriteString("\tif got := idsOf(left); !slices.Equal(got, []int64{first.ID}) {\n\t\tt.Errorf(\"after the DELETE the list is %v, want only %d\", got, first.ID)\n\t}\n")

	if r.Auth {
		b.WriteString("\n\t// No session: every route is refused.\n\tanon := c.Fork()\n\tfor name, r := range map[string]*warptest.Response{\n")
		fmt.Fprintf(&b, "\t\t\"list\": anon.Get(%q),\n", api)
		fmt.Fprintf(&b, "\t\t\"show\": anon.Get(%q + idOf(first)),\n", api+"/")
		fmt.Fprintf(&b, "\t\t\"create\": anon.Post(%q, %s),\n", api, r.body(all, 1))
		fmt.Fprintf(&b, "\t\t\"update\": anon.Patch(%q+idOf(first), map[string]any{%q: %s}),\n", api+"/", pf.jsonName(), all[patch][0].lit)
		fmt.Fprintf(&b, "\t\t\"remove\": anon.Delete(%q + idOf(first)),\n", api+"/")
		b.WriteString("\t} {\n\t\tif e := r.Want(http.StatusUnauthorized).Error(); e.Code != \"unauthorized\" {\n\t\t\tt.Errorf(\"%s without a session: %+v\", name, e)\n\t\t}\n\t}\n")
		for _, f := range r.Fields {
			if f.isFile() {
				if f.Public {
					fmt.Fprintf(&b, "\tanon.Get(first.%s.URL).Want(http.StatusOK)\n", f.goName())
				} else {
					fmt.Fprintf(&b, "\tif e := anon.Get(first.%s.URL).Want(http.StatusUnauthorized).Error(); e.Code != \"unauthorized\" {\n\t\tt.Errorf(\"GET %s without a session: %%+v\", e)\n\t}\n", f.goName(), f.jsonName())
				}
			}
		}
	}
	b.WriteString("}\n")
	return format.Source([]byte(b.String()))
}

// wrap is text as comment lines of at most 78 characters, each starting
// with prefix, and a line end after the last.
func wrap(prefix, text string) string {
	var b strings.Builder
	line := prefix
	for _, w := range strings.Fields(text) {
		if line != prefix && len(line)+1+len(w) > 78 {
			b.WriteString(line + "\n")
			line = prefix
		}
		if line != prefix {
			line += " "
		}
		line += w
	}
	b.WriteString(line + "\n")
	return b.String()
}

// ts is s as a TypeScript string in single quotes.
func ts(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

func (r *resource) tableVue() string {
	label := r.labelField()
	var columns, filters, fields []string
	var relTargets []string
	seenRelTarget := map[string]bool{}
	hasM2M := false
	used := map[string]bool{}
	times := false // a column is a date or a datetime, written with wireTimeText
	files := false // a field is an image or a file, drawn with FileUpload
	// A belongs_to warp/auth's users, named by name or email, which the
	// session may or may not read.
	var userField *scaffoldField
	for i, f := range r.Fields {
		if r.Auth && f.Type == "belongs_to" && f.targetTable() == "users" {
			userField = &r.Fields[i]
		}
	}
	if label == "id" {
		columns = append(columns, "{ key: 'id', label: 'Id', sortable: true, rowHeader: true },")
	}
	for _, f := range r.Fields {
		if f.Type == "has_many" {
			continue
		}
		if f.isFile() {
			files = true
		}
		if f.Type == "belongs_to" || f.Type == "many_to_many" {
			target := f.targetTable()
			if f.Type == "many_to_many" {
				hasM2M = true
			}
			if target != "users" && !seenRelTarget[target] {
				seenRelTarget[target] = true
				relTargets = append(relTargets, target)
			}
		}
		name := ts(f.jsonName())
		lbl := ts(capital(human(f.Name)))
		if f.Type == "many_to_many" {
			// A list of ids, which EntityDialog draws only through its slot.
			fields = append(fields, "{ name: "+name+", label: "+lbl+" },")
			continue
		}
		cfg := "{ name: " + name + ", label: " + lbl
		switch f.Type {
		case "text":
			cfg += ", control: 'textarea'"
		case "int":
			cfg += ", step: 1"
		case "belongs_to":
			target := f.targetTable()
			if target != "users" {
				cfg += ", control: 'select', items: " + camel(target) + "Options.value"
			}
		}
		fields = append(fields, cfg+" },")
		if f.Type == "text" {
			continue // long text is read on the record's page
		}
		col := "{ key: " + name + ", label: " + lbl
		if !f.isFile() {
			col += ", sortable: true"
		}
		switch f.Type {
		case "int", "float":
			col += ", align: 'end', format: number"
			used["number"] = true
		case "belongs_to":
			if userField != nil && f.Name == userField.Name {
				col += ", format: (_, row) => userLabel(row." + f.jsonName() + ", row." + f.Name + "?.name)"
			} else {
				col += ", format: (_, row) => row." + f.Name + "?.name ?? ''"
			}
		case "date", "datetime":
			col += ", format: (v) => wireTimeText(v, '" + f.Type + "')"
			times = true
		}
		if f.Name == label {
			col += ", rowHeader: true"
		}
		columns = append(columns, col+" },")
		switch f.Type {
		case "enum":
			var opts []string
			for _, c := range f.Choices {
				opts = append(opts, "{ label: "+ts(capital(human(c)))+", value: "+ts(c)+" }")
			}
			filters = append(filters, "{ key: "+name+", label: "+lbl+", items: ["+strings.Join(opts, ", ")+"] },")
		case "bool":
			filters = append(filters, "{ key: "+name+", label: "+lbl+", items: [{ label: 'Yes', value: 'true' }, { label: 'No', value: 'false' }] },")
		}
	}

	var b strings.Builder
	b.WriteString("<script setup vapor lang=\"ts\">\n")
	b.WriteString(wrap("// ", fmt.Sprintf("An island on /%s: the %s from the server, searched, sorted, filtered and paged there, through DataTable, which makes, changes and deletes them in its dialog with the rules the server has. weft scaffold wrote it; it is yours to change.", r.Plural, human(r.Plural))))
	mounts := len(relTargets) > 0 || userField != nil // asks the server once mounted
	if mounts {
		b.WriteString("import { computed, onMounted, ref } from 'vue'\n")
	}
	imports := "TableColumn"
	if len(filters) > 0 {
		imports = "DataTableFilter, EntityFieldConfig, TableColumn"
	} else {
		imports = "EntityFieldConfig, TableColumn"
	}
	var values []string
	if r.Auth && mounts {
		values = append(values, "requireSession")
	}
	if r.Auth {
		values = append(values, "sessionEnded")
	}
	if times {
		values = append(values, "useDateFields")
	}
	if files {
		values = append(values, "useFileFields")
	}
	if userField != nil {
		values = append(values, "useSession")
	}
	if times {
		values = append(values, "wireTimeText")
	}
	if len(values) > 0 {
		fmt.Fprintf(&b, "import { %s, type %s } from '@weft/ui'\n", strings.Join(values, ", "), strings.ReplaceAll(imports, ", ", ", type "))
	} else {
		fmt.Fprintf(&b, "import type { %s } from '@weft/ui'\n", imports)
	}
	apiImports := "api, schema, type " + r.Type
	if r.Auth {
		apiImports = "api, ApiError, schema, type " + r.Type
	}
	if hasM2M {
		apiImports += ", type " + r.Type + "Input"
	}
	fmt.Fprintf(&b, "import { %s } from '../.weft-types/api.ts'\n\n", apiImports)
	if r.Auth {
		b.WriteString("// The session can end while the list is open (signed out in another tab):\n// the next page, sort or search is a 401, so the session is asked again\n// and the visitor sent to sign in and back.\nfunction listFailed(e: unknown) {\n  if (e instanceof ApiError && e.status === 401) void sessionEnded()\n}\n\n")
	}
	if len(relTargets) > 0 {
		b.WriteString("// The choices of each relation, the records' names from /all.\n")
		for _, target := range relTargets {
			fmt.Fprintf(&b, "const %sOptions = ref<{ label: string; value: number }[]>([])\n", camel(target))
		}
	}
	if userField != nil {
		jn := userField.jsonName()
		b.WriteString("// The users, each by name or, when they have none, email: every user when\n// the session may read users, else the visitor alone. The dialog's field\n// picks one of them, or, without that permission, shows the user read-only;\n// a new record is the visitor's.\n")
		b.WriteString("const usersOptions = ref<{ label: string; value: number }[]>([])\nconst canReadUsers = ref(false)\nconst me = ref<number | null>(null)\n")
		b.WriteString("function userLabel(id: number | null | undefined, name?: string) {\n  if (id == null) return ''\n  return name || usersOptions.value.find((o) => o.value === id)?.label || `User ${id}`\n}\n")
		b.WriteString("async function allUsers() {\n  const out: { label: string; value: number }[] = []\n  for (let page = 1; ; page++) {\n    const l = await api.auth.users({ page, per_page: 100, sort: 'email' })\n    for (const u of l.items) out.push({ label: u.name || u.email, value: u.id })\n    if (l.items.length === 0 || out.length >= l.total) return out\n  }\n}\n")
		fmt.Fprintf(&b, "const userDefaults = () => ({ %s: me.value ?? undefined })\n", jn)
	}
	if mounts {
		b.WriteString("onMounted(async () => {\n")
		if r.Auth {
			fmt.Fprintf(&b, "  // Asked only once the visitor is known to read the %s.\n", human(r.Plural))
			if userField != nil {
				fmt.Fprintf(&b, "  const visitor = await requireSession({ perm: '%s:read' })\n  if (!visitor) return\n", r.Plural)
			} else {
				fmt.Fprintf(&b, "  if (!(await requireSession({ perm: '%s:read' }))) return\n", r.Plural)
			}
		}
		for _, target := range relTargets {
			fmt.Fprintf(&b, "  %sOptions.value = (await api.%s.all()).map((r) => ({ label: r.name, value: r.id }))\n", camel(target), r.apiOf(target))
		}
		if userField != nil {
			b.WriteString("  me.value = visitor.id\n  canReadUsers.value = useSession().can('users:read')\n  usersOptions.value = canReadUsers.value ? await allUsers() : [{ label: visitor.name || visitor.email, value: visitor.id }]\n")
		}
		b.WriteString("})\n\n")
	}
	if times {
		b.WriteString("// The dialog's date and time controls: a DatePicker, and an InputTime beside it.\nuseDateFields()\n\n")
	}
	if files {
		b.WriteString("// The dialog's image and file controls: a FileUpload per field.\nuseFileFields()\n\n")
	}
	if used["number"] {
		b.WriteString("const number = (v: unknown) => (v == null ? '' : (v as number).toLocaleString())\n")
	}
	if len(used) > 0 {
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "const columns: TableColumn<%s>[] = [\n", r.Type)
	for _, c := range columns {
		b.WriteString("  " + c + "\n")
	}
	b.WriteString("]\n")
	if len(filters) > 0 {
		b.WriteString("const filterDefs: DataTableFilter[] = [\n")
		for _, f := range filters {
			b.WriteString("  " + f + "\n")
		}
		b.WriteString("]\n")
	}
	if len(relTargets) > 0 {
		b.WriteString("const fields = computed<EntityFieldConfig[]>(() => [\n")
		for _, f := range fields {
			b.WriteString("  " + f + "\n")
		}
		b.WriteString("])\n")
	} else {
		b.WriteString("const fields: EntityFieldConfig[] = [\n")
		for _, f := range fields {
			b.WriteString("  " + f + "\n")
		}
		b.WriteString("]\n")
	}
	if hasM2M {
		var m2mTargets []string
		for _, f := range r.Fields {
			if f.Type == "many_to_many" {
				m2mTargets = append(m2mTargets, f.jsonName())
			}
		}
		b.WriteString("\n// The record the dialog edits, which its many_to_many field gives, so an\n// update leaves out a list of ids that did not change.\n")
		fmt.Fprintf(&b, "let editingRecord: %s | null = null\nfunction bindRecord(rec: %s | null) {\n  editingRecord = rec\n  return true\n}\nfunction sameIDs(a: number[] | undefined, b: number[] | undefined) {\n  return !!a && !!b && a.length === b.length && a.every((v, i) => v === b[i])\n}\n", r.Type, r.Type)
		fmt.Fprintf(&b, "const resource = {\n  ...api.%s,\n  update: async (id: number, body: Partial<%sInput>) => {\n    const patch: Partial<%sInput> = { ...body }\n", r.API, r.Type, r.Type)
		for _, jn := range m2mTargets {
			fmt.Fprintf(&b, "    if (editingRecord && sameIDs(patch.%s, editingRecord.%s)) delete patch.%s\n", jn, jn, jn)
		}
		fmt.Fprintf(&b, "    if (editingRecord && Object.keys(patch).length === 0) return editingRecord\n    return api.%s.update(id, patch)\n  },\n}\n", r.API)
	}
	b.WriteString("</script>\n\n<template>\n")
	// The table, which a Guard holds when the routes have permissions.
	var t strings.Builder
	t.WriteString("  <DataTable\n")
	resExpr := "api." + r.API
	if hasM2M {
		resExpr = "resource"
	}
	fmt.Fprintf(&t, "    :resource=%q\n    :schema=\"schema.%sInput\"\n    :columns=\"columns\"\n", resExpr, r.Type)
	if r.Auth {
		fmt.Fprintf(&t, "    perm=%q\n", r.Plural)
	}
	fmt.Fprintf(&t, "    live=%q\n", r.Plural)
	if len(filters) > 0 {
		t.WriteString("    :filter-defs=\"filterDefs\"\n")
	}
	t.WriteString("    :fields=\"fields\"\n")
	if userField != nil {
		t.WriteString("    :defaults=\"userDefaults\"\n")
	}
	fmt.Fprintf(&t, "    name=%q\n", human(r.Name))
	if label != "name" {
		fmt.Fprintf(&t, "    label-key=%q\n", label)
	}
	fmt.Fprintf(&t, "    caption=%q\n    empty-title=%q\n    empty-description=%q\n", capital(human(r.Plural)), "No "+human(r.Plural), "Make one with New "+human(r.Name)+", or change the search.")
	if r.Auth {
		t.WriteString("    @error=\"listFailed\"\n")
	}
	t.WriteString("  >\n")
	// A many_to_many is a list of ids, which EntityDialog draws only through
	// its slot; every other field, dates included, is EntityDialog's own.
	for _, f := range r.Fields {
		if f.Type == "many_to_many" {
			jn := f.jsonName()
			fmt.Fprintf(&t, "    <template #%s-field=\"{ state, record }\">\n      <Select v-if=\"bindRecord(record)\" v-model=\"state.%s\" :items=\"%sOptions\" multiple placeholder=%q />\n    </template>\n", jn, jn, camel(f.targetTable()), capital(human(f.Name)))
		}
	}
	if userField != nil {
		jn := userField.jsonName()
		fmt.Fprintf(&t, "    <template #%s-field=\"{ state, record }\">\n      <Select v-if=\"canReadUsers\" v-model=\"state.%s\" :items=\"usersOptions\" placeholder=%q />\n      <Input v-else :model-value=\"userLabel(state.%s, record?.%s?.name)\" readonly />\n    </template>\n", jn, jn, capital(human(userField.Name)), jn, userField.Name)
	}
	fmt.Fprintf(&t, "    <template #%s-cell=\"{ row }\">\n      <Link :to=\"`/%s/${row.id}`\">{{ row.%s }}</Link>\n    </template>\n", label, r.Plural, label)
	for _, f := range r.Fields {
		switch f.Type {
		case "enum":
			fmt.Fprintf(&t, "    <template #%s-cell=\"{ row }\">\n      <Badge v-if=\"row.%s\" :label=\"row.%s\" variant=\"soft\" />\n    </template>\n", f.Name, f.Name, f.Name)
		case "bool":
			fmt.Fprintf(&t, "    <template #%s-cell=\"{ row }\">\n      <Badge v-if=\"row.%s != null\" :label=\"row.%s ? 'Yes' : 'No'\" :tone=\"row.%s ? 'success' : 'neutral'\" variant=\"soft\" />\n    </template>\n", f.Name, f.Name, f.Name, f.Name)
		}
	}
	t.WriteString("  </DataTable>\n")
	if r.Auth {
		fmt.Fprintf(&b, "  <Guard perm=\"%s:read\">\n%s    <template #loading><Skeleton height=\"12rem\" /></template>\n  </Guard>\n", r.Plural, indent(t.String()))
	} else {
		b.WriteString(t.String())
	}
	b.WriteString("</template>\n")
	return b.String()
}

func (r *resource) viewVue() string {
	label := r.labelField()
	var b strings.Builder
	b.WriteString("<script setup vapor lang=\"ts\">\n")
	b.WriteString(wrap("// ", fmt.Sprintf("An island on the run-time page /%s/[id]: reads the id from the address, asks api.%s.show, and shows the %s, or that there is none with that id. weft scaffold wrote it; it is yours to change.", r.Plural, r.API, human(r.Name))))
	var userField *scaffoldField
	for i, f := range r.Fields {
		if r.Auth && f.Type == "belongs_to" && f.targetTable() == "users" {
			userField = &r.Fields[i]
		}
	}
	ui := "entityProblem, useParams"
	if r.Auth {
		ui = "entityProblem, requireSession, sessionEnded, useParams"
	}
	if userField != nil {
		ui += ", useSession"
	}
	for _, f := range r.Fields {
		if f.isTime() {
			ui += ", wireTimeText"
			break
		}
	}
	if userField != nil {
		ui += ", type SessionUser"
	}
	b.WriteString("import { onMounted, ref } from 'vue'\nimport { " + ui + " } from '@weft/ui'\n")
	fmt.Fprintf(&b, "import { api, ApiError, type %s } from '../.weft-types/api.ts'\n", r.Type)
	fmt.Fprintf(&b, "\nconst record = ref<%s | null>(null)\nconst missing = ref(false)\nconst problem = ref('')\nconst loading = ref(true)\n\n", r.Type)
	b.WriteString("// Only an id as the server writes one: digits with no leading zero, so\n// /" + r.Plural + "/0x2a is not record 42.\nfunction idOf(raw: string | undefined): number | null {\n  if (!raw || !/^[1-9][0-9]*$/.test(raw)) return null\n  const id = Number(raw)\n  return Number.isSafeInteger(id) ? id : null\n}\n\n")
	if userField != nil {
		b.WriteString("// The user's name or, when they have none, their email: the visitor's from\n// the session, another's from /api/auth/users when the session may read\n// users, else \"User <id>\".\nconst userName = ref('')\n")
		b.WriteString("async function userNameOf(id: number | null | undefined, name: string | undefined, visitor: SessionUser) {\n  if (id == null) return ''\n  if (name) return name\n  if (id === visitor.id) return visitor.email\n  if (useSession().can('users:read')) {\n    for (let page = 1; ; page++) {\n      const l = await api.auth.users({ page, per_page: 100 })\n      const u = l.items.find((x) => x.id === id)\n      if (u) return u.name || u.email\n      if (l.items.length === 0 || page * 100 >= l.total) break\n    }\n  }\n  return `User ${id}`\n}\n\n")
	}
	b.WriteString("onMounted(async () => {\n  try {\n")
	switch {
	case userField != nil:
		fmt.Fprintf(&b, "    const visitor = await requireSession({ perm: '%s:read' })\n    if (!visitor) return\n", r.Plural)
	case r.Auth:
		fmt.Fprintf(&b, "    if (!(await requireSession({ perm: '%s:read' }))) return\n", r.Plural)
	}
	if userField != nil {
		fmt.Fprintf(&b, "    const id = idOf(useParams('/%s/:id').id)\n    if (id === null) missing.value = true\n    else {\n      record.value = await api.%s.show(id)\n      userName.value = await userNameOf(record.value.%s, record.value.%s?.name, visitor)\n    }\n", r.Plural, r.API, userField.jsonName(), userField.Name)
	} else {
		fmt.Fprintf(&b, "    const id = idOf(useParams('/%s/:id').id)\n    if (id === null) missing.value = true\n    else record.value = await api.%s.show(id)\n", r.Plural, r.API)
	}
	b.WriteString("  } catch (e) {\n    if (e instanceof ApiError && e.status === 404) missing.value = true\n")
	if r.Auth {
		b.WriteString("    else if (e instanceof ApiError && e.status === 401) void sessionEnded()\n")
	}
	b.WriteString("    // Said as the components say it: no answer, a non-Warp answer, or a bug.\n    else problem.value = entityProblem(e, new Set()).message\n")
	b.WriteString("  } finally {\n    loading.value = false\n  }\n})\n\n")
	var hasShown, hasNumber, hasBool bool
	for _, f := range r.Fields {
		switch f.Type {
		case "belongs_to", "many_to_many", "date", "datetime", "image", "file":
		case "int", "float":
			hasNumber = true
		case "bool":
			hasBool = true
		default:
			hasShown = true
		}
	}
	if hasShown {
		b.WriteString("const shown = (v: unknown) => (v == null ? '' : String(v))\n")
	}
	if hasNumber {
		b.WriteString("const number = (v: number | null | undefined) => (v == null ? '' : v.toLocaleString())\n")
	}
	b.WriteString("const moment = (v: string | null | undefined) => (v == null ? '' : new Date(v).toLocaleString())\n")
	if hasBool {
		b.WriteString("const yesNo = (v: boolean | null | undefined) => (v == null ? '' : v ? 'Yes' : 'No')\n")
	}
	b.WriteString("</script>\n\n<template>\n")
	// The record, which a Guard holds when the routes have permissions.
	var v strings.Builder
	v.WriteString("  <Stack :gap=\"4\">\n    <Skeleton v-if=\"loading\" height=\"8rem\" />\n")
	fmt.Fprintf(&v, "    <EmptyState v-else-if=\"missing\" title=\"No %s has that id.\" />\n", human(r.Name))
	v.WriteString("    <Alert v-else-if=\"problem\" tone=\"danger\" :title=\"problem\" />\n    <Card v-else-if=\"record\">\n")
	if label == "id" {
		fmt.Fprintf(&v, "      <template #header>%s {{ record.id }}</template>\n", capital(human(r.Name)))
	} else {
		fmt.Fprintf(&v, "      <template #header>{{ record.%s }}</template>\n", label)
	}
	v.WriteString("      <Stack :gap=\"2\">\n")
	for _, f := range r.Fields {
		show := "shown(record." + f.jsonName() + ")"
		switch f.Type {
		case "belongs_to":
			show = "record." + f.Name + "?.name ?? ''"
			if userField != nil && f.Name == userField.Name {
				show = "userName"
			}
		case "many_to_many":
			show = "record." + pluralOf(singularOf(f.Name)) + ".map((r) => r.name).join(', ')"
		case "int", "float":
			show = "number(record." + f.jsonName() + ")"
		case "bool":
			show = "yesNo(record." + f.jsonName() + ")"
		case "date", "datetime":
			show = "wireTimeText(record." + f.jsonName() + ", '" + f.Type + "')"
		case "image", "file":
			show = "record." + f.jsonName() + "?.name ?? ''"
		}
		fmt.Fprintf(&v, "        <span>%s: {{ %s }}</span>\n", capital(human(f.Name)), show)
	}
	v.WriteString("        <span>Made {{ moment(record.created_at) }}, changed {{ moment(record.updated_at) }}</span>\n      </Stack>\n    </Card>\n")
	fmt.Fprintf(&v, "    <Link to=\"/%s\">Back to the %s</Link>\n  </Stack>\n", r.Plural, human(r.Plural))
	if r.Auth {
		fmt.Fprintf(&b, "  <Guard perm=\"%s:read\">\n%s    <template #loading><Skeleton height=\"8rem\" /></template>\n  </Guard>\n", r.Plural, indent(v.String()))
	} else {
		b.WriteString(v.String())
	}
	b.WriteString("</template>\n")
	return b.String()
}

func (r *resource) indexVue() string {
	return fmt.Sprintf(`<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import %[1]s from '../../components/%[1]s.vue'

useHead({ title: %[2]s, description: %[3]s })
</script>

<template>
  <div data-weft-surface="app">
    <Page title=%[4]s>
      <Section>
        <Island when="load" :component="%[1]s" />
      </Section>
    </Page>
  </div>
</template>
`, r.Table, ts(capital(human(r.Plural))), ts("The "+human(r.Plural)+" the app keeps."), strconv.Quote(capital(human(r.Plural))))
}

func (r *resource) recordVue() string {
	return fmt.Sprintf(`<script lang="ts">
%[5]sexport const runtime = true
</script>

<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import %[1]s from '../../components/%[1]s.vue'

useHead({ title: %[2]s, description: %[3]s })
</script>

<template>
  <div data-weft-surface="app">
    <Page title=%[4]s>
      <Section>
        <Island when="load" :component="%[1]s" />
      </Section>
    </Page>
  </div>
</template>
`, r.View, ts(capital(human(r.Name))), ts("One "+human(r.Name)+" the app keeps."), strconv.Quote(capital(human(r.Name))),
		wrap("// ", fmt.Sprintf("The %s are made after the build, so this page is built once, as a shell, and served for every /%s/<id>; its island reads the id.", human(r.Plural), r.Plural)))
}

// indent puts two more spaces before each line of text that is not empty.
func indent(text string) string {
	lines := strings.SplitAfter(text, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "" {
			lines[i] = "  " + l
		}
	}
	return strings.Join(lines, "")
}

// moduleName is the name the resource's module gives itself: its plural,
// unless app/modules.go imports a package of that name already (events, live
// and mail are Warp's own modules), when it is <plural>app there and here,
// so that no two modules of the app share a name.
func (r resource) moduleName() string {
	if r.ModuleName != "" {
		return r.ModuleName
	}
	return r.Plural
}

// The story's sample files, each one pixel or one page that a reader opens:
// made once with Go's image/jpeg and image/gif, a lossless WebP, and a PDF
// with its cross-reference table. Written into a story as they are.
const (
	sampleJPEGLit = "\xff\xd8\xff\xdb\x00\x84\x00\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\x01\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xc0\x00\v\b\x00\x01\x00\x01\x01\x01\x11\x00\xff\xc4\x00\xd2\x00\x00\x01\x05\x01\x01\x01\x01\x01\x01\x00\x00\x00\x00\x00\x00\x00\x00\x01\x02\x03\x04\x05\x06\a\b\t\n\v\x10\x00\x02\x01\x03\x03\x02\x04\x03\x05\x05\x04\x04\x00\x00\x01}\x01\x02\x03\x00\x04\x11\x05\x12!1A\x06\x13Qa\a\"q\x142\x81\x91\xa1\b#B\xb1\xc1\x15R\xd1\xf0$3br\x82\t\n\x16\x17\x18\x19\x1a%&'()*456789:CDEFGHIJSTUVWXYZcdefghijstuvwxyz\x83\x84\x85\x86\x87\x88\x89\x8a\x92\x93\x94\x95\x96\x97\x98\x99\x9a\xa2\xa3\xa4\xa5\xa6\xa7\xa8\xa9\xaa\xb2\xb3\xb4\xb5\xb6\xb7\xb8\xb9\xba\xc2\xc3\xc4\xc5\xc6\xc7\xc8\xc9\xca\xd2\xd3\xd4\xd5\xd6\xd7\xd8\xd9\xda\xe1\xe2\xe3\xe4\xe5\xe6\xe7\xe8\xe9\xea\xf1\xf2\xf3\xf4\xf5\xf6\xf7\xf8\xf9\xfa\xff\xda\x00\b\x01\x01\x00\x00?\x00\x92\xbf\xff\xd9"
	sampleGIFLit  = "GIF89a\x01\x00\x01\x00\x80\x00\x00\xff\xff\xff\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;"
	sampleWebPLit = "RIFF\x1a\x00\x00\x00WEBPVP8L\r\x00\x00\x00/\x00\x00\x00\x10\a\x10\x11\x11\x88\x88\xfe\a\x00"
	samplePDFLit  = "%PDF-1.4\n1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n2 0 obj\n<</Type/Pages/Kids[3 0 R]/Count 1>>\nendobj\n3 0 obj\n<</Type/Page/Parent 2 0 R/MediaBox[0 0 1 1]>>\nendobj\nxref\n0 4\n0000000000 65535 f \n0000000009 00000 n \n0000000054 00000 n \n0000000105 00000 n \ntrailer\n<</Size 4/Root 1 0 R>>\nstartxref\n166\n%%EOF\n"
)

// apiOf is the client's group of the resource kept in the table target: its
// plural, or the name its module has in app/modules.go when that differs.
func (r resource) apiOf(target string) string {
	if a := r.TargetAPIs[target]; a != "" {
		return a
	}
	return camel(target)
}

// multipartName is the name the story imports mime/multipart by: one that is
// neither the resource's package nor a name the story declares.
func (r resource) multipartName() string {
	if r.Plural == "mp" {
		return "mpart"
	}
	return "mp"
}
