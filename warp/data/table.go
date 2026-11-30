package data

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// kind is what a column holds, whatever Go type the field has.
type kind int

const (
	kindText kind = iota + 1
	kindInteger
	kindBool
	kindReal
	kindTime
	kindBlob
)

// column is one field of a model, kept in the column named after its json
// name.
type column struct {
	name      string // the json name, and the column's
	field     string // Product.Price, for sentences
	index     []int  // the path to the field, through embedded structs
	kind      kind
	null      bool     // a pointer: NULL is nil
	unique    bool     // the rule unique: a unique index
	auto      bool     // id, created_at or updated_at, which the store sets
	max       int      // warp:"max=N" on text, 0 when unset
	title     bool     // data:"title": names the record in Ref.Name
	belongsTo string   // data:"belongs_to=<table>": foreign key to table
	file      fileSpec // data:"image,..." or data:"file,..." on a *data.File field
	// What the column takes part in, in a list: its data tag, read by listTag.
	sort, filter, search bool
}

// table is a model's table: its columns in field order.
type table struct {
	name               string
	model              string // the Go type's name
	pkg                string // its package's path
	singular           string // the name of one record, for sentences
	module             string // the module that made the store
	cols               []*column
	record             []int // the path to the embedded Record
	soft               bool  // the model embeds SoftRecord
	belongsTo          []*belongsToRel
	manyToMany         []*manyToManyRel
	hasMany            []*hasManyRel
	noTitleReported    bool
	softParentReported map[string]bool
}

var (
	recordType = reflect.TypeFor[Record]()
	timeType   = reflect.TypeFor[time.Time]()
	tableName  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	notName    = regexp.MustCompile(`[^a-z0-9]+`)
)

// suggestTable is a table name made from one that is not, for a sentence.
func suggestTable(name string) string {
	s := strings.Trim(notName.ReplaceAllString(strings.ToLower(name), "_"), "_")
	switch {
	case s == "":
		return "items"
	case s[0] >= '0' && s[0] <= '9':
		return "t_" + s
	}
	return s
}

// irregularPlurals maps irregular plural nouns to their singulars, matching
// weft scaffold's irregular plural table.
var irregularPlurals = map[string]string{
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

// singular is a table's name for one record, reversing weft scaffold's
// pluralOf on the last word of a snake_case table name.
func singular(table string) string {
	head, word := "", table
	if i := strings.LastIndexByte(table, '_'); i >= 0 {
		head, word = table[:i+1], table[i+1:]
	}
	if s, ok := irregularPlurals[word]; ok {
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
	return table
}

func (t *table) col(name string) *column {
	for _, c := range t.cols {
		if c.name == name {
			return c
		}
	}
	return nil
}

// tableOf reads the columns of the model rt, kept in the table name, and
// returns every mistake in it as a sentence without warp: in front.
func tableOf(rt reflect.Type, name string) (*table, []string) {
	model := rt.Name()
	if model == "" {
		model = rt.String()
	}
	t := &table{name: name, model: model, pkg: rt.PkgPath(), singular: singular(name)}
	if rt.Kind() != reflect.Struct {
		return t, []string{fmt.Sprintf("%s: %s does not embed data.Record; embed it, since a store needs an id and two times.", name, model)}
	}
	w := walker{t: t, owners: map[string]*column{}}
	w.walk(rt, nil)
	w.pairRelations()
	if t.record == nil {
		w.mistakes = append([]string{fmt.Sprintf("%s: %s does not embed data.Record; embed it, since a store needs an id and two times.", name, model)}, w.mistakes...)
	}
	return t, w.mistakes
}

type refCandidate struct {
	name   string
	field  string
	index  []int
	target string // optional explicit belongs_to or many_to_many target
}

type walker struct {
	t          *table
	owners     map[string]*column
	titleOwner *column
	refPtrs    []refCandidate
	refSlices  []refCandidate
	mistakes   []string
}

func (w *walker) fail(format string, args ...any) {
	w.mistakes = append(w.mistakes, w.t.name+": "+fmt.Sprintf(format, args...))
}

// walk adds the fields of rt as encoding/json sees them: an embedded struct
// without a json name gives its fields, json:"-" and unexported fields are
// left out.
func (w *walker) walk(rt reflect.Type, prefix []int) {
	for i := range rt.NumField() {
		f := rt.Field(i)
		index := append(slices.Clone(prefix), i)
		tag, hasTag := f.Tag.Lookup("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" {
			ft := f.Type
			switch {
			case ft == softRecordType:
				w.t.soft = true
				w.walk(ft, index)
				continue
			case ft == recordType:
				w.t.record = index
				w.walk(ft, index)
				continue
			case ft.Kind() == reflect.Pointer && ft.Elem().Kind() == reflect.Struct:
				if ft.Elem() != recordType && ft.Elem() != softRecordType { // *Record is not embedding it, which tableOf says
					w.fail("%s embeds *%s, a pointer; embed %s by value.", w.t.model, ft.Elem().Name(), ft.Elem().Name())
				}
				continue
			case ft.Kind() == reflect.Struct && ft != timeType:
				w.walk(ft, index)
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		at := w.t.model + "." + f.Name
		switch {
		case !hasTag:
			w.fail("%s has no json tag; add one, since the column is named after it.", at)
			continue
		case name == "":
			w.fail("%s has a json tag with no name; name it, since the column is named after it.", at)
			continue
		}
		if w.relationField(f, name, at, index) {
			continue
		}
		if f.Type == fileValType {
			w.fail("%s is a data.File by value; make it a pointer (*data.File), since a file field may be null.", at)
			continue
		}
		if f.Type == filePtrType {
			spec, fileMistakes := parseFileTag(at, f.Tag.Get("data"))
			for _, m := range fileMistakes {
				w.fail("%s", m)
			}
			if len(fileMistakes) > 0 {
				continue
			}
			c := &column{
				name:      name,
				field:     at,
				index:     index,
				kind:      kindInteger,
				null:      true,
				belongsTo: filesTable,
				file:      spec,
			}
			if other := w.owners[name]; other != nil {
				if other.auto {
					w.fail("%s has the json name %q, which data.Record keeps; rename it.", at, name)
				} else {
					w.fail("%s and %s both have the json name %q; rename one.", other.field, at, name)
				}
				continue
			}
			w.owners[name] = c
			w.t.cols = append(w.t.cols, c)
			continue
		}
		k, null, ok := kindOf(f.Type)
		if !ok {
			w.fail("%s is a %s, which a store cannot keep; use text, a number, a bool, a time or bytes, or tag it json:\"-\".", at, f.Type)
			continue
		}
		c := &column{name: name, field: at, index: index, kind: k, null: null, auto: rt == recordType || rt == softRecordType}
		for part := range strings.SplitSeq(f.Tag.Get("warp"), ",") {
			part = strings.TrimSpace(part)
			if part == "unique" {
				c.unique = true
			} else if rawMax, ok := strings.CutPrefix(part, "max="); ok && k == kindText {
				if n, err := strconv.Atoi(rawMax); err == nil && n > 0 {
					c.max = n
				}
			}
		}
		w.listTag(c, f)
		if c.kind == kindText && c.max > 255 && c.unique {
			w.fail("%s has max=%d with unique, which MySQL keeps in VARCHAR(255); use max=255 or less, or remove unique.", at, c.max)
			continue
		}
		if other := w.owners[name]; other != nil {
			switch {
			case other.auto:
				w.fail("%s has the json name %q, which data.Record keeps; rename it.", at, name)
			case c.auto:
				w.fail("%s has the json name %q, which data.Record keeps; rename it.", other.field, name)
			default:
				w.fail("%s and %s both have the json name %q; rename one.", other.field, at, name)
			}
			continue
		}
		w.owners[name] = c
		w.t.cols = append(w.t.cols, c)
		if c.belongsTo != "" {
			w.t.belongsTo = append(w.t.belongsTo, &belongsToRel{col: c, target: c.belongsTo})
		}
	}
}

// kindOf is the kind of column a field of type t is kept in, and whether it
// may be NULL; ok is false for a type a store cannot keep.
func kindOf(t reflect.Type) (k kind, null, ok bool) {
	if t.Kind() == reflect.Pointer {
		t, null = t.Elem(), true
	}
	switch {
	case t == timeType:
		return kindTime, null, true
	case t.Kind() == reflect.String:
		return kindText, null, true
	case t.Kind() == reflect.Bool:
		return kindBool, null, true
	case t.Kind() >= reflect.Int && t.Kind() <= reflect.Uint64:
		return kindInteger, null, true
	case t.Kind() == reflect.Float32 || t.Kind() == reflect.Float64:
		return kindReal, null, true
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8:
		return kindBlob, null, true
	}
	return 0, false, false
}

// The SQL a table needs. Every identifier is quoted and every value is a
// placeholder: no value is ever written into the text.

func (t *table) definition(d dialect, c *column) string {
	if c.name == "id" && c.auto {
		return d.quote(c.name) + " " + d.idColumn()
	}
	def := d.quote(c.name) + " " + d.columnType(c) + d.columnCollate(c)
	if !c.null && c.belongsTo == "" {
		def += " NOT NULL DEFAULT " + d.zero(c)
	} else if !c.null {
		def += " NOT NULL"
	}
	if c.belongsTo != "" && d.inlineReferences() {
		def += " REFERENCES " + d.quote(c.belongsTo) + " (" + d.quote("id") + ") ON DELETE RESTRICT"
	}
	return def
}

func (t *table) fkConstraintSQL(d dialect, c *column) string {
	return "FOREIGN KEY (" + d.quote(c.name) + ") REFERENCES " + d.quote(c.belongsTo) + " (" + d.quote("id") + ") ON DELETE RESTRICT"
}

// addForeignKeyCall is the Go of the step that gives column of table its
// foreign key, as a sentence prints it.
func addForeignKeyCall(table, column string) string {
	return fmt.Sprintf("data.AddForeignKey(%q, %q)", table, column)
}

// addForeignKeyMigration is the Go of a db.Migrate call with that step alone.
func addForeignKeyMigration(table, column string) string {
	return fmt.Sprintf("db.Migrate(data.Migration{Name: %q, Steps: []data.Step{%s}})", table+"_"+column+"_fkey", addForeignKeyCall(table, column))
}

func (t *table) addForeignKeySQL(d dialect, c *column) string {
	name := t.name + "_" + c.name + "_fkey"
	return "ALTER TABLE " + d.quote(t.name) + " ADD CONSTRAINT " + d.quote(name) + " " + t.fkConstraintSQL(d, c)
}

func (t *table) createSQL(d dialect) string {
	defs := make([]string, 0, len(t.cols))
	for _, c := range t.cols {
		defs = append(defs, t.definition(d, c))
	}
	if t.soft {
		for _, sc := range d.softColumns() {
			defs = append(defs, sc.def)
		}
	}
	if !d.inlineReferences() {
		for _, c := range t.cols {
			if c.belongsTo != "" {
				defs = append(defs, t.fkConstraintSQL(d, c))
			}
		}
	}
	return "CREATE TABLE " + d.quote(t.name) + " (" + strings.Join(defs, ", ") + ")" + d.tableOptions()
}

func (t *table) addColumnSQL(d dialect, c *column) string {
	sql := "ALTER TABLE " + d.quote(t.name) + " ADD COLUMN " + t.definition(d, c)
	if !d.inlineReferences() && c.belongsTo != "" {
		sql += ", ADD " + t.fkConstraintSQL(d, c)
	}
	return sql
}

// indexName is the name of the unique index on c.
func (t *table) indexName(c *column) string { return t.name + "_" + c.name + "_unique" }

// uniqueIndexSQL makes the unique index on c, unless one of its name exists,
// which migrate has checked is this one.
func (t *table) uniqueIndexSQL(d dialect, c *column) string {
	if !d.supportsPartialUniqueIndex() {
		if t.soft {
			return "CREATE UNIQUE INDEX " + d.quote(t.indexName(c)) + " ON " + d.quote(t.name) + " (" + d.quote(c.name) + ", " + d.quote(deletedFlagColumn) + ")"
		}
		return "CREATE UNIQUE INDEX " + d.quote(t.indexName(c)) + " ON " + d.quote(t.name) + " (" + d.quote(c.name) + ")"
	}
	sql := "CREATE UNIQUE INDEX IF NOT EXISTS " + d.quote(t.indexName(c)) + " ON " + d.quote(t.name) + " (" + d.quote(c.name) + ")"
	if t.soft {
		sql += " WHERE " + d.quote("deleted_at") + " IS NULL"
	}
	return sql
}

// names is every column, quoted, for a SELECT or a RETURNING.
func (t *table) names(d dialect) string {
	names := make([]string, len(t.cols))
	for i, c := range t.cols {
		names[i] = d.quote(c.name)
	}
	return strings.Join(names, ", ")
}

func (t *table) activeClause(d dialect) string {
	if !t.soft {
		return ""
	}
	return " AND " + d.quote("deleted_at") + " IS NULL"
}

func (t *table) selectSQL(d dialect) string {
	return "SELECT " + t.names(d) + " FROM " + d.quote(t.name) + " WHERE " + d.quote("id") + " = " + d.placeholder(1) + t.activeClause(d)
}

// inserted is every column but the id, which the database gives.
func (t *table) inserted() []*column {
	var out []*column
	for _, c := range t.cols {
		if !(c.auto && c.name == "id") {
			out = append(out, c)
		}
	}
	return out
}

func (t *table) insertSQL(d dialect) string {
	cols := t.inserted()
	names, marks := make([]string, len(cols)), make([]string, len(cols))
	for i, c := range cols {
		names[i], marks[i] = d.quote(c.name), d.placeholder(i+1)
	}
	sql := "INSERT INTO " + d.quote(t.name) + " (" + strings.Join(names, ", ") + ") VALUES (" + strings.Join(marks, ", ") + ")"
	if d.supportsReturning() {
		sql += " RETURNING " + d.quote("id")
	}
	return sql
}

// updateSQL writes cols and updated_at, in that order, of the record whose id
// is the last value, and returns the record.
func (t *table) updateSQL(d dialect, cols []*column) string {
	sets := make([]string, 0, len(cols)+1)
	for i, c := range cols {
		sets = append(sets, d.quote(c.name)+" = "+d.placeholder(i+1))
	}
	sets = append(sets, d.quote("updated_at")+" = "+d.placeholder(len(cols)+1))
	sql := "UPDATE " + d.quote(t.name) + " SET " + strings.Join(sets, ", ") + " WHERE " + d.quote("id") + " = " + d.placeholder(len(cols)+2) + t.activeClause(d)
	if d.supportsReturning() {
		sql += " RETURNING " + t.names(d)
	}
	return sql
}

func (t *table) deleteSQL(d dialect) string {
	if t.soft {
		return "UPDATE " + d.quote(t.name) + " SET " + d.quote("deleted_at") + " = " + d.placeholder(1) +
			" WHERE " + d.quote("id") + " = " + d.placeholder(2) + " AND " + d.quote("deleted_at") + " IS NULL"
	}
	return "DELETE FROM " + d.quote(t.name) + " WHERE " + d.quote("id") + " = " + d.placeholder(1)
}

// deleteBySQL removes the rows whose column c equals the value; on a soft
// table it marks those not deleted yet, the time being the first value.
func (t *table) deleteBySQL(d dialect, c *column) string { return t.deleteWhereSQL(d, c, " = ", 0) }

// deleteBeforeSQL removes the rows whose time column c is before the value,
// as deleteBySQL does. Each dialect writes a time so that it compares as
// time does: SQLite's text has one width, in UTC.
func (t *table) deleteBeforeSQL(d dialect, c *column) string { return t.deleteWhereSQL(d, c, " < ", 0) }

// deleteWhereSQL deletes the rows whose column c is op the value, and, with
// ids more than 0, only those of the ids that follow it.
func (t *table) deleteWhereSQL(d dialect, c *column, op string, ids int) string {
	n := 1
	head := "DELETE FROM " + d.quote(t.name)
	if t.soft {
		head = "UPDATE " + d.quote(t.name) + " SET " + d.quote("deleted_at") + " = " + d.placeholder(1)
		n = 2
	}
	where := " WHERE " + d.quote(c.name) + op + d.placeholder(n)
	if ids > 0 {
		marks := make([]string, ids)
		for i := range marks {
			marks[i] = d.placeholder(n + 1 + i)
		}
		where += " AND " + d.quote("id") + " IN (" + strings.Join(marks, ", ") + ")"
	}
	if t.soft {
		where += " AND " + d.quote("deleted_at") + " IS NULL"
	}
	return head + where
}

// idsWhereSQL selects the ids of the rows not deleted whose column c is op
// the value, as deleteWhereSQL would delete them.
func (t *table) idsWhereSQL(d dialect, c *column, op string) string {
	return "SELECT " + d.quote("id") + " FROM " + d.quote(t.name) + " WHERE " + d.quote(c.name) + op + d.placeholder(1) + t.activeClause(d)
}

// value is what column c of the model rv is written as.
func (t *table) value(d dialect, c *column, rv reflect.Value) (any, error) {
	fv := rv.FieldByIndex(c.index)
	if c.file.isFile {
		if fv.IsNil() {
			return nil, nil
		}
		id := fv.Interface().(*File).ID
		if id <= 0 {
			return nil, nil
		}
		return id, nil
	}
	if fv.Kind() == reflect.Pointer {
		if fv.IsNil() {
			return nil, nil
		}
		fv = fv.Elem()
	}
	switch c.kind {
	case kindText:
		return fv.String(), nil
	case kindBool:
		return fv.Bool(), nil
	case kindReal:
		return fv.Float(), nil
	case kindTime:
		return d.timeValue(fv.Interface().(time.Time)), nil
	case kindBlob:
		if b := fv.Bytes(); b != nil {
			return b, nil
		}
		return []byte{}, nil // a NOT NULL column is never NULL
	}
	if fv.CanUint() {
		if u := fv.Uint(); u > math.MaxInt64 {
			return nil, fmt.Errorf("data: %s is %d, more than the column %s.%s can keep", c.field, u, t.name, c.name)
		}
		return int64(fv.Uint()), nil
	}
	return fv.Int(), nil
}

// scanner is a *sql.Row or *sql.Rows.
type scanner interface{ Scan(dest ...any) error }

// scan reads one row of every column into the model rv.
func (t *table) scan(d dialect, row scanner, rv reflect.Value) error {
	held := make([]any, len(t.cols))
	ptrs := make([]any, len(t.cols))
	for i := range held {
		ptrs[i] = &held[i]
	}
	if err := row.Scan(ptrs...); err != nil {
		return err
	}
	for i, c := range t.cols {
		if err := t.set(d, c, rv.FieldByIndex(c.index), held[i]); err != nil {
			return err
		}
	}
	return nil
}

// set puts src, a value the driver read from column c, into the field fv.
func (t *table) set(d dialect, c *column, fv reflect.Value, src any) error {
	if src == nil {
		fv.SetZero()
		if c.kind == kindBlob && !c.null {
			fv.SetBytes([]byte{})
		}
		return nil
	}
	if c.file.isFile {
		n, ok := src.(int64)
		if !ok {
			return fmt.Errorf("data: column %s.%s holds %v, which %s cannot take; check what wrote it", t.name, c.name, src, c.field)
		}
		if n <= 0 {
			fv.SetZero()
			return nil
		}
		fv.Set(reflect.ValueOf(&File{ID: n}))
		return nil
	}
	e := fv
	if fv.Kind() == reflect.Pointer {
		e = reflect.New(fv.Type().Elem()).Elem()
	}
	wrong := func() error {
		return fmt.Errorf("data: column %s.%s holds %v, which %s cannot take; check what wrote it", t.name, c.name, src, c.field)
	}
	switch c.kind {
	case kindText:
		switch s := src.(type) {
		case string:
			e.SetString(s)
		case []byte:
			e.SetString(string(s))
		default:
			return wrong()
		}
	case kindBool:
		switch b := src.(type) {
		case bool:
			e.SetBool(b)
		case int64:
			e.SetBool(b != 0)
		default:
			return wrong()
		}
	case kindReal:
		switch n := src.(type) {
		case float64:
			e.SetFloat(n)
		case int64:
			e.SetFloat(float64(n))
		default:
			return wrong()
		}
	case kindTime:
		at, err := d.scanTime(src)
		if err != nil {
			return fmt.Errorf("data: column %s.%s holds %v, which %s cannot take; check what wrote it", t.name, c.name, src, c.field)
		}
		e.Set(reflect.ValueOf(at))
	case kindBlob:
		b, ok := src.([]byte)
		if !ok {
			s, isText := src.(string)
			if !isText {
				return wrong()
			}
			b = []byte(s)
		}
		e.SetBytes(b)
	case kindInteger:
		n, ok := src.(int64)
		if !ok {
			return wrong()
		}
		switch {
		case e.CanUint():
			if n < 0 || e.OverflowUint(uint64(n)) {
				return wrong()
			}
			e.SetUint(uint64(n))
		default:
			if e.OverflowInt(n) {
				return wrong()
			}
			e.SetInt(n)
		}
	}
	if fv.Kind() == reflect.Pointer {
		fv.Set(e.Addr())
	}
	return nil
}

// querier is a *sql.DB or a *sql.Tx.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// migrate brings every table up to date, in one transaction. It checks every
// table first: a column of another type, a pointer field over a NOT NULL
// column, an index with a unique index's name that is not that index, or a
// column no field keeps that would refuse every new row (NOT NULL with no
// default) stops it before anything is changed. Then it drops the unique
// indexes it made itself, recognised by their name, table_column_unique, on
// that one column, whose column no field keeps unique any more, and makes the
// missing tables, columns and unique indexes. No column, row or other index
// is ever dropped or changed. It returns a note for each index it dropped.
// url names the database in its sentences.
// migrate brings the tables up to date; migrationModule names the module
// whose db.Migrate a new migration for a table goes in.
func migrate(ctx context.Context, db *sql.DB, d dialect, tables []*table, url string, migrationModule func(t *table) string) ([]string, error) {
	tables = orderTablesForMigration(tables)
	safeURL := redactURL(url)
	raw := func(err error) error {
		if d.busy(err) {
			return fmt.Errorf("the database at %s is locked by another process; stop that process, or wait and start again.", safeURL)
		}
		if d.cannotWrite(err) {
			return fmt.Errorf("the database at %s cannot be written (%v); let the app write the file and its folder, and take mode=ro out of DB_URL.", safeURL, err)
		}
		return fmt.Errorf("the database at %s could not be brought up to date (%v); look at the error in brackets and start again.", safeURL, err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, raw(err)
	}
	defer tx.Rollback()
	// A database the app cannot write would start and then answer every
	// write with a 500.
	if err := d.probeWrite(ctx, tx); err != nil {
		return nil, raw(err)
	}
	unlock, err := d.migrateLock(ctx, db, tx)
	if err != nil {
		return nil, raw(err)
	}
	defer unlock()

	type step struct {
		t     *table
		sql   string
		added *column // the column this step adds to a table with rows
	}
	var steps []step
	var notes []string
	if tablesHaveFiles(tables) {
		haveFiles, err := d.columns(ctx, tx, filesTable)
		if err != nil {
			return nil, raw(err)
		}
		if len(haveFiles) == 0 {
			steps = append(steps, step{sql: filesTableCreateSQL(d)})
		}
	}
	added := map[*column]bool{}
	for _, t := range tables {
		have, err := d.columns(ctx, tx, t.name)
		if err != nil {
			return nil, raw(err)
		}
		if len(have) == 0 {
			steps = append(steps, step{t: t, sql: t.createSQL(d)})
		}
		for _, c := range t.cols {
			info, ok := have[c.name]
			switch {
			case len(have) == 0:
			case !ok:
				added[c] = true
				steps = append(steps, step{t, t.addColumnSQL(d, c), c})
			case d.columnRefusal(t, c, info) != nil:
				return nil, d.columnRefusal(t, c, info)
			case c.null && info.notNull:
				return nil, fmt.Errorf("table %s has column %s as NOT NULL, and %s may be empty (it is a pointer); make the field a plain value, or alter the column yourself.",
					t.name, c.name, c.field)
			}
		}
		// What the table has that the model no longer keeps.
		for _, name := range slices.Sorted(maps.Keys(have)) {
			if t.soft && name == deletedFlagColumn {
				continue
			}
			if info := have[name]; t.col(name) == nil && info.notNull && !info.dflt && !info.pk {
				return nil, fmt.Errorf("table %s has column %s, which no field of %s keeps and which is NOT NULL with no default, so every new row would be refused; add the field back, or give the column a default or drop it yourself.",
					t.name, name, t.model)
			}
		}
		if t.soft && len(have) > 0 {
			for _, sc := range d.softColumns() {
				if _, ok := have[sc.name]; !ok {
					steps = append(steps, step{t: t, sql: "ALTER TABLE " + d.quote(t.name) + " ADD COLUMN " + sc.def})
				}
			}
		}
		made, err := d.madeIndexes(ctx, tx, t.name)
		if err != nil {
			return nil, raw(err)
		}
		for _, name := range made {
			info, ok, err := d.index(ctx, tx, name)
			if err != nil {
				return nil, raw(err)
			}
			col, isOwn := t.ownUniqueColumn(d, name, info)
			if !ok || !isOwn {
				continue // not one Warp made
			}
			if c := t.col(col); c != nil && c.unique {
				continue
			}
			steps = append([]step{{t: t, sql: d.dropIndexSQL(t.name, name)}}, steps...)
			notes = append(notes, fmt.Sprintf("table %s no longer has a unique field on column %s, so its index %s was dropped; the column and its values stay.", t.name, col, name))
		}
		for _, c := range t.cols {
			if !c.unique {
				continue
			}
			name := t.indexName(c)
			info, ok, err := d.index(ctx, tx, name)
			switch {
			case err != nil:
				return nil, raw(err)
			case !ok:
				if len(have) > 0 {
					if added[c] && !c.null {
						var n int
						q := "SELECT count(*) FROM " + d.quote(t.name)
						if t.soft {
							q += " WHERE " + d.quote("deleted_at") + " IS NULL"
						}
						if err := tx.QueryRowContext(ctx, q).Scan(&n); err != nil {
							return nil, raw(err)
						}
						if n >= 2 {
							return nil, fmt.Errorf("table %s has rows and gains column %s, which they would all hold empty, so %s cannot be unique; make the field a pointer so that rows without a value hold NULL, or add the column and fill it in yourself before starting.", t.name, c.name, c.field)
						}
					} else if !added[c] {
						var dup int
						q := "SELECT 1 FROM " + d.quote(t.name) + " WHERE " + d.quote(c.name) + " IS NOT NULL"
						if t.soft {
							q += " AND " + d.quote("deleted_at") + " IS NULL"
						}
						q += " GROUP BY " + d.quote(c.name) + " HAVING count(*) > 1 LIMIT 1"
						err := tx.QueryRowContext(ctx, q).Scan(&dup)
						if err == nil {
							return nil, fmt.Errorf("table %s has the same %s twice or more, so %s cannot be unique; make the values differ, make the field a pointer so that rows without a value hold NULL, or remove the rule.", t.name, c.name, c.field)
						}
						if err != sql.ErrNoRows {
							return nil, raw(err)
						}
					}
				}
				steps = append(steps, step{t: t, sql: t.uniqueIndexSQL(d, c)})
			case !t.isOwnUniqueIndex(d, info, c.name):
				if t.isOwnEarlierUniqueIndex(info, c.name) {
					steps = append(steps,
						step{t: t, sql: d.dropIndexSQL(t.name, name)},
						step{t: t, sql: t.uniqueIndexSQL(d, c)},
					)
					continue
				}
				return nil, fmt.Errorf("table %s has an index %s that does not cover column %s; rename or drop that index yourself, since Warp never changes one.", t.name, name, c.name)
			}
		}
		var fks map[string][]foreignKeyInfo
		for _, c := range t.cols {
			if len(have) > 0 && added[c] && !c.null && c.belongsTo != "" {
				var n int
				if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+d.quote(t.name)).Scan(&n); err != nil {
					return nil, raw(err)
				}
				if n > 0 {
					return nil, fmt.Errorf("table %s has rows and gains belongs_to column %s, which is NOT NULL with no target id for the existing rows; make %s a pointer (*int64), or start once with it a plain int64 not tagged belongs_to, fill it in, then tag it and add the step %s to the db.Migrate of module %s, after its migrations, since every module's migrations run as one list in the order app/modules.go lists them, as in %s.", t.name, c.name, c.field, addForeignKeyCall(t.name, c.name), migrationModule(t), addForeignKeyMigration(t.name, c.name))
				}
			}
			if len(have) > 0 && !added[c] && c.belongsTo != "" {
				if fks == nil {
					fks, err = d.foreignKeys(ctx, tx, t.name)
					if err != nil {
						return nil, raw(err)
					}
				}
				colFKs := fks[c.name]
				for _, fk := range colFKs {
					if fk.target != c.belongsTo || fk.column != "id" || (fk.onDelete != "RESTRICT" && fk.onDelete != "NO ACTION") {
						wantRef := "REFERENCES " + d.quote(c.belongsTo) + " (" + d.quote("id") + ") ON DELETE RESTRICT"
						if !d.altersConstraints() {
							return nil, fmt.Errorf("table %s has foreign key on column %s as REFERENCES %s (%s) ON DELETE %s, and %s needs %s, which SQLite cannot change with ALTER TABLE; rebuild the table by hand (make it anew with that foreign key, copy the rows, drop the old table and rename the new one) before starting.",
								t.name, c.name, fk.target, fk.column, fk.onDelete, c.field, wantRef)
						}
						dropClause := d.dropForeignKeyClause(fk.name)
						newName := t.name + "_" + c.name + "_fkey"
						alterSQL := "ALTER TABLE " + d.quote(t.name) + " " + dropClause + ", ADD CONSTRAINT " + d.quote(newName) + " " + t.fkConstraintSQL(d, c)
						return nil, fmt.Errorf("table %s has foreign key %s on column %s as REFERENCES %s (%s) ON DELETE %s, and %s needs %s; run %s; before starting.",
							t.name, fk.name, c.name, fk.target, fk.column, fk.onDelete, c.field, wantRef, alterSQL)
					}
				}
				if len(colFKs) == 0 {
					if !d.altersConstraints() {
						return nil, fmt.Errorf("table %s already has column %s without a foreign key to %s, which SQLite cannot add with ALTER TABLE; add the step %s to the db.Migrate of module %s, after its migrations, since every module's migrations run as one list in the order app/modules.go lists them, as in %s, and start again.",
							t.name, c.name, c.belongsTo, addForeignKeyCall(t.name, c.name), migrationModule(t), addForeignKeyMigration(t.name, c.name))
					}
					whereDangling := " WHERE " + d.quote(c.name) + " IS NOT NULL AND " + d.quote(c.name) + " NOT IN (SELECT " + d.quote("id") + " FROM " + d.quote(c.belongsTo) + ")"
					var bad int
					if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+d.quote(t.name)+whereDangling).Scan(&bad); err != nil {
						return nil, raw(err)
					}
					if bad > 0 {
						findSQL := "SELECT " + d.quote("id") + " FROM " + d.quote(t.name) + whereDangling
						rowsWord, themWord := "rows", "those rows"
						if bad == 1 {
							rowsWord, themWord = "row", "the row"
						}
						return nil, fmt.Errorf("table %s has %d %s whose %s has no record in %s, so %s cannot belong_to %s; fix or delete %s (%s) before starting.",
							t.name, bad, rowsWord, c.name, c.belongsTo, c.field, c.belongsTo, themWord, findSQL)
					}
					steps = append(steps, step{t: t, sql: t.addForeignKeySQL(d, c)})
				}
			}
		}
	}
	seenJoin := map[string]bool{}
	for _, t := range tables {
		for _, rel := range t.manyToMany {
			jt, _, _ := joinTableInfo(t.name, rel.target)
			if !seenJoin[jt] {
				seenJoin[jt] = true
				haveJoin, err := d.columns(ctx, tx, jt)
				if err != nil {
					return nil, raw(err)
				}
				if len(haveJoin) == 0 {
					steps = append(steps, step{t: t, sql: joinTableCreateSQL(d, t.name, rel.target)})
				} else if err := checkExistingJoinTable(ctx, tx, d, t.name, rel.target, haveJoin); err != nil {
					return nil, err
				}
			}
		}
	}
	for _, st := range steps {
		if _, err := tx.ExecContext(ctx, st.sql); err != nil {
			if st.t != nil {
				if name, ok := d.uniqueColumn(err, st.t.name); ok {
					if c := st.t.col(name); c != nil && added[c] {
						return nil, fmt.Errorf("table %s has rows and gains column %s, which they would all hold empty, so %s cannot be unique; make the field a pointer so that rows without a value hold NULL, or add the column and fill it in yourself before starting.", st.t.name, c.name, c.field)
					} else if c != nil {
						return nil, fmt.Errorf("table %s has the same %s twice or more, so %s cannot be unique; make the values differ, make the field a pointer so that rows without a value hold NULL, or remove the rule.", st.t.name, c.name, c.field)
					}
				}
			}
			return nil, raw(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, raw(err)
	}
	return notes, nil
}
