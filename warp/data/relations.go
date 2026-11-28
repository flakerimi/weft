package data

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/flakerimi/weft/warp"
)

// Ref is the id and title of a related record, answered in a belongs_to,
// has_many or many_to_many summary field and by GET /api/<resource>/all.
type Ref struct {
	ID   int64  `json:"id" warp:"readonly"`
	Name string `json:"name" warp:"readonly"`
}

// AllQuery is the query of GET /api/<resource>/all.
type AllQuery struct {
	Q string `query:"q"`
}

const maxAllRecords = 500

var (
	refPtrType   = reflect.TypeFor[*Ref]()
	refSliceType = reflect.TypeFor[[]Ref]()
	idSliceType  = reflect.TypeFor[[]int64]()
	int64Type    = reflect.TypeFor[int64]()
	int64PtrType = reflect.TypeFor[*int64]()
)

// belongsToRel is a belongs_to foreign-key column and its optional *Ref
// summary field on a model.
type belongsToRel struct {
	col      *column // the <name>_id column
	target   string  // the target table's name
	refField string  // Product.Category, when present
	refName  string  // json name of the *Ref field
	refIndex []int   // path to the *Ref field on the struct
	hasRef   bool
}

// manyToManyRel is a []int64 field tagged data:"many_to_many=<target>" and its
// optional []Ref summary field.
type manyToManyRel struct {
	name     string // json name of the []int64 field (e.g. "tag_ids")
	field    string // Product.TagIDs
	index    []int  // path to the []int64 field
	target   string // target table name (e.g. "tags")
	refName  string // json name of the []Ref field (e.g. "tags")
	refField string // Product.Tags
	refIndex []int  // path to the []Ref field
	hasRef   bool
}

// hasManyRel is a read-only []int64 or []Ref field tagged
// data:"has_many=<child>" or data:"has_many=<child>:<fk_col>".
type hasManyRel struct {
	name   string // json name
	field  string // Category.ProductIDs or Category.Products
	index  []int
	rawTag string // as written in data:"has_many=..."
	target string // child table name (e.g. "products")
	fkCol  string // foreign key column on child table (e.g. "category_id")
	isRefs bool   // true for []Ref, false for []int64
}

// titleColumn returns the column that names a record of t in Ref.Name:
//  1. the column tagged data:"title";
//  2. else the text column named "name" (or Go field Name);
//  3. else the first text column.
func (t *table) titleColumn() *column {
	for _, c := range t.cols {
		if c.title {
			return c
		}
	}
	for _, c := range t.cols {
		if !c.auto && c.kind == kindText && (c.name == "name" || strings.HasSuffix(c.field, ".Name")) {
			return c
		}
	}
	for _, c := range t.cols {
		if !c.auto && c.kind == kindText {
			return c
		}
	}
	return nil
}

// checkTitle reports a mistake on app if t has no text column to name its
// records and has not reported that mistake yet.
func (db *DB) checkTitle(t *table) bool {
	if t.titleColumn() != nil {
		return true
	}
	if !t.noTitleReported {
		t.noTitleReported = true
		db.app.Mistake("%s: %s has no text field to name its records in /all or a relation; add a string field, or tag one data:\"title\".", t.name, t.model)
	}
	return false
}

// All returns up to 500 records of s as Refs (ID and the model's title field:
// the field tagged data:"title", else Name, else the first string field),
// ordered by title ASC, id ASC, filtered by q when q is not empty. When more
// than 500 records match, it returns a 422 warp.Error.
func (s *Store[T]) All(ctx context.Context, q AllQuery) ([]Ref, error) {
	out := []Ref{}
	conn, d, err := s.ready(ctx)
	if err != nil {
		return out, err
	}
	titleCol := s.t.titleColumn()
	var conds []string
	var args []any
	if s.t.soft {
		conds = append(conds, d.quote("deleted_at")+" IS NULL")
	}
	if q.Q != "" {
		switch {
		case utf8.RuneCountInString(q.Q) > maxSearch:
			e := warp.BadRequest("1 field has a problem.")
			e.Fields = map[string]string{"q": fmt.Sprintf("The search text is longer than %d characters.", maxSearch)}
			return out, e
		case strings.ContainsRune(q.Q, 0):
			e := warp.BadRequest("1 field has a problem.")
			e.Fields = map[string]string{"q": "The search text has a character that cannot be searched for."}
			return out, e
		}
		var ors []string
		text := d.containsText(q.Q)
		for _, c := range s.t.cols {
			if c.search {
				ors = append(ors, d.contains(c.name, len(args)+1))
				args = append(args, text)
			}
		}
		if len(ors) == 0 && titleCol != nil {
			ors = append(ors, d.contains(titleCol.name, len(args)+1))
			args = append(args, text)
		}
		if len(ors) == 0 {
			e := warp.BadRequest("1 field has a problem.")
			e.Fields = map[string]string{"q": fmt.Sprintf("%s cannot be searched; no field of %s is tagged data:\"search\".", s.t.name, s.t.model)}
			return out, e
		}
		conds = append(conds, "("+strings.Join(ors, " OR ")+")")
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	var sqlText string
	if titleCol != nil {
		titleExpr := "COALESCE(" + d.quote(titleCol.name) + ", '')"
		sqlText = "SELECT " + d.quote("id") + ", " + titleExpr +
			" FROM " + d.quote(s.t.name) + where +
			" ORDER BY " + titleExpr + " ASC, " + d.quote("id") + " ASC" +
			" LIMIT " + strconv.Itoa(maxAllRecords+1)
	} else {
		sqlText = "SELECT " + d.quote("id") +
			" FROM " + d.quote(s.t.name) + where +
			" ORDER BY " + d.quote("id") + " ASC" +
			" LIMIT " + strconv.Itoa(maxAllRecords+1)
	}
	rows, err := conn.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return out, unavailable(ctx, d, err)
	}
	defer rows.Close()
	for rows.Next() {
		var r Ref
		if titleCol != nil {
			if err := rows.Scan(&r.ID, &r.Name); err != nil {
				return out, unavailable(ctx, d, err)
			}
		} else {
			if err := rows.Scan(&r.ID); err != nil {
				return out, unavailable(ctx, d, err)
			}
			r.Name = strconv.FormatInt(r.ID, 10)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return out, unavailable(ctx, d, err)
	}
	if len(out) > maxAllRecords {
		return nil, &warp.Error{
			Status:  422,
			Code:    "invalid",
			Message: fmt.Sprintf("This list has more than %d records; search it with ?q= instead.", maxAllRecords),
		}
	}
	return out, nil
}

// validateBelongsTo checks that every non-null belongs_to column in cols on rv
// points to an active record in its target table, and returns a 422 on the
// first missing foreign key. Pass update=false for Create (checks all
// belongs_to columns) and update=true for Update (checks only belongs_to
// columns in cols). When inTx is true and the dialect supports row locks, it
// locks the target row FOR UPDATE so a concurrent parent Delete cannot race
// past the check.
func (t *table) validateBelongsTo(ctx context.Context, db *DB, q querier, d dialect, rv reflect.Value, cols []*column, update, inTx bool) error {
	for _, rel := range t.belongsTo {
		if update && !slices.Contains(cols, rel.col) {
			continue
		}
		id, ok := fkValue(rv, rel.col)
		if !ok {
			continue
		}
		target := db.keeper(rel.target)
		targetSingular := singular(rel.target)
		soft := false
		if target != nil {
			targetSingular = target.singular
			soft = target.soft
		}
		if id <= 0 {
			return warp.Invalid(map[string]string{rel.col.name: fmt.Sprintf("No %s has id %d.", targetSingular, id)})
		}
		sqlText := "SELECT 1 FROM " + d.quote(rel.target) + " WHERE " + d.quote("id") + " = " + d.placeholder(1)
		if soft {
			sqlText += " AND " + d.quote("deleted_at") + " IS NULL"
		}
		if inTx {
			sqlText += d.forUpdate()
		}
		var one int
		err := q.QueryRowContext(ctx, sqlText, id).Scan(&one)
		if err == sql.ErrNoRows {
			return warp.Invalid(map[string]string{rel.col.name: fmt.Sprintf("No %s has id %d.", targetSingular, id)})
		}
		if err != nil {
			return unavailable(ctx, d, err)
		}
	}
	return nil
}

// fkValue returns the int64 foreign key value from rv for column c, or false
// if c is a nil pointer.
func fkValue(rv reflect.Value, c *column) (int64, bool) {
	fv := rv.FieldByIndex(c.index)
	if fv.Kind() == reflect.Pointer {
		if fv.IsNil() {
			return 0, false
		}
		return fv.Elem().Int(), true
	}
	return fv.Int(), true
}

func (t *table) hasBelongsToChildren(db *DB) bool {
	db.mu.Lock()
	tables := slices.Clone(db.tables)
	db.mu.Unlock()
	for _, child := range tables {
		for _, rel := range child.belongsTo {
			if rel.target == t.name {
				return true
			}
		}
	}
	return false
}

// checkBelongsToChildren checks whether any registered store has active rows
// whose belongs_to foreign key points to id in parent table t. If so, it
// returns a 409 Conflict naming the child table and count. When inTx is true
// and the dialect supports row locks, it locks the parent row FOR UPDATE first
// so a concurrent child Create or Update cannot race with the count.
func (t *table) checkBelongsToChildren(ctx context.Context, db *DB, q querier, d dialect, id int64, inTx bool) error {
	db.mu.Lock()
	tables := slices.Clone(db.tables)
	db.mu.Unlock()
	lockedParent := false
	for _, child := range tables {
		for _, rel := range child.belongsTo {
			if rel.target != t.name {
				continue
			}
			if inTx && !lockedParent && d.forUpdate() != "" {
				lockSQL := "SELECT 1 FROM " + d.quote(t.name) + " WHERE " + d.quote("id") + " = " + d.placeholder(1)
				if t.soft {
					lockSQL += " AND " + d.quote("deleted_at") + " IS NULL"
				}
				lockSQL += d.forUpdate()
				var one int
				if err := q.QueryRowContext(ctx, lockSQL, id).Scan(&one); err != nil && err != sql.ErrNoRows {
					return unavailable(ctx, d, err)
				}
				lockedParent = true
			}
			sqlText := "SELECT count(*) FROM " + d.quote(child.name) + " WHERE " + d.quote(rel.col.name) + " = " + d.placeholder(1)
			if child.soft {
				sqlText += " AND " + d.quote("deleted_at") + " IS NULL"
			}
			if inTx && d.forShare() != "" {
				inner := "SELECT 1 FROM " + d.quote(child.name) + " WHERE " + d.quote(rel.col.name) + " = " + d.placeholder(1)
				if child.soft {
					inner += " AND " + d.quote("deleted_at") + " IS NULL"
				}
				sqlText = "SELECT count(*) FROM (" + inner + d.forShare() + ") AS " + d.quote("locked_children")
			}
			var n int64
			if err := q.QueryRowContext(ctx, sqlText, id).Scan(&n); err != nil {
				return unavailable(ctx, d, err)
			}
			if n == 1 {
				return warp.Conflict(fmt.Sprintf("This %s still has 1 %s; delete or move it first.", t.singular, strings.ReplaceAll(child.singular, "_", " ")))
			}
			if n > 1 {
				return warp.Conflict(fmt.Sprintf("This %s still has %d %s; delete or move them first.", t.singular, n, strings.ReplaceAll(child.name, "_", " ")))
			}
		}
	}
	return nil
}

// loadRelations populates all relation fields (belongs_to *Ref, many_to_many
// []int64 and []Ref, has_many []int64 and []Ref) on items in batch: at most
// one query per relation across the slice.
func (t *table) loadRelations(ctx context.Context, db *DB, q querier, d dialect, items []reflect.Value) error {
	if len(items) == 0 {
		return nil
	}
	for _, rel := range t.belongsTo {
		if !rel.hasRef {
			continue
		}
		var ids []int64
		seen := map[int64]bool{}
		for _, rv := range items {
			if id, ok := fkValue(rv, rel.col); ok && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			} else if !ok {
				rv.FieldByIndex(rel.refIndex).SetZero()
			}
		}
		if len(ids) == 0 {
			continue
		}
		refs, err := fetchRefsByIDs(ctx, db, q, d, rel.target, ids)
		if err != nil {
			return err
		}
		for _, rv := range items {
			fv := rv.FieldByIndex(rel.refIndex)
			if id, ok := fkValue(rv, rel.col); ok {
				if ref, found := refs[id]; found {
					r := ref
					fv.Set(reflect.ValueOf(&r))
				} else {
					fv.SetZero()
				}
			} else {
				fv.SetZero()
			}
		}
	}
	if err := t.loadManyToMany(ctx, db, q, d, items); err != nil {
		return err
	}
	if err := t.loadHasMany(ctx, db, q, d, items); err != nil {
		return err
	}
	return nil
}

func fetchRefsByIDs(ctx context.Context, db *DB, q querier, d dialect, targetName string, ids []int64) (map[int64]Ref, error) {
	target := db.keeper(targetName)
	var titleColName string
	soft := false
	if target != nil {
		if tc := target.titleColumn(); tc != nil {
			titleColName = tc.name
		}
		soft = target.soft
	}
	marks := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		marks[i] = d.placeholder(i + 1)
		args[i] = id
	}
	where := " WHERE " + d.quote("id") + " IN (" + strings.Join(marks, ", ") + ")"
	if soft {
		where += " AND " + d.quote("deleted_at") + " IS NULL"
	}
	var sqlText string
	if titleColName != "" {
		sqlText = "SELECT " + d.quote("id") + ", COALESCE(" + d.quote(titleColName) + ", '') FROM " + d.quote(targetName) + where
	} else {
		sqlText = "SELECT " + d.quote("id") + " FROM " + d.quote(targetName) + where
	}
	rows, err := q.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, unavailable(ctx, d, err)
	}
	defer rows.Close()
	out := make(map[int64]Ref, len(ids))
	for rows.Next() {
		var r Ref
		if titleColName != "" {
			if err := rows.Scan(&r.ID, &r.Name); err != nil {
				return nil, unavailable(ctx, d, err)
			}
		} else {
			if err := rows.Scan(&r.ID); err != nil {
				return nil, unavailable(ctx, d, err)
			}
			r.Name = strconv.FormatInt(r.ID, 10)
		}
		out[r.ID] = r
	}
	return out, unavailable(ctx, d, rows.Err())
}

func (t *table) loadManyToMany(ctx context.Context, db *DB, q querier, d dialect, items []reflect.Value) error {
	if len(t.manyToMany) == 0 || len(items) == 0 {
		return nil
	}
	parentIDs := make([]int64, 0, len(items))
	seenParents := make(map[int64]bool, len(items))
	for _, rv := range items {
		rec := rv.FieldByIndex(t.record).Addr().Interface().(*Record)
		for _, rel := range t.manyToMany {
			rv.FieldByIndex(rel.index).Set(reflect.ValueOf([]int64{}))
			if rel.hasRef {
				rv.FieldByIndex(rel.refIndex).Set(reflect.ValueOf([]Ref{}))
			}
		}
		if rec.ID > 0 && !seenParents[rec.ID] {
			seenParents[rec.ID] = true
			parentIDs = append(parentIDs, rec.ID)
		}
	}
	if len(parentIDs) == 0 {
		return nil
	}
	marks := make([]string, len(parentIDs))
	args := make([]any, len(parentIDs))
	for i, id := range parentIDs {
		marks[i] = d.placeholder(i + 1)
		args[i] = id
	}
	inClause := strings.Join(marks, ", ")

	for _, rel := range t.manyToMany {
		jt, thisCol, targetCol := joinTableInfo(t.name, rel.target)
		target := db.keeper(rel.target)
		var titleColName string
		soft := false
		if target != nil {
			if tc := target.titleColumn(); tc != nil {
				titleColName = tc.name
			}
			soft = target.soft
		}
		titleExpr := "''"
		if titleColName != "" {
			titleExpr = "COALESCE(tgt." + d.quote(titleColName) + ", '')"
		}
		sqlText := "SELECT j." + d.quote(thisCol) + ", tgt." + d.quote("id") + ", " + titleExpr +
			" FROM " + d.quote(jt) + " AS j" +
			" JOIN " + d.quote(rel.target) + " AS tgt ON tgt." + d.quote("id") + " = j." + d.quote(targetCol) +
			" WHERE j." + d.quote(thisCol) + " IN (" + inClause + ")"
		if soft {
			sqlText += " AND tgt." + d.quote("deleted_at") + " IS NULL"
		}
		sqlText += " ORDER BY j." + d.quote(thisCol) + " ASC, tgt." + d.quote("id") + " ASC"

		rows, err := q.QueryContext(ctx, sqlText, args...)
		if err != nil {
			return unavailable(ctx, d, err)
		}
		idsByParent := make(map[int64][]int64, len(parentIDs))
		refsByParent := make(map[int64][]Ref, len(parentIDs))
		for rows.Next() {
			var pid, tid int64
			var tname string
			if err := rows.Scan(&pid, &tid, &tname); err != nil {
				rows.Close()
				return unavailable(ctx, d, err)
			}
			if titleColName == "" {
				tname = strconv.FormatInt(tid, 10)
			}
			idsByParent[pid] = append(idsByParent[pid], tid)
			if rel.hasRef {
				refsByParent[pid] = append(refsByParent[pid], Ref{ID: tid, Name: tname})
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return unavailable(ctx, d, err)
		}
		rows.Close()

		for _, rv := range items {
			rec := rv.FieldByIndex(t.record).Addr().Interface().(*Record)
			if ids := idsByParent[rec.ID]; len(ids) > 0 {
				rv.FieldByIndex(rel.index).Set(reflect.ValueOf(ids))
			}
			if rel.hasRef {
				if refs := refsByParent[rec.ID]; len(refs) > 0 {
					rv.FieldByIndex(rel.refIndex).Set(reflect.ValueOf(refs))
				}
			}
		}
	}
	return nil
}

func (t *table) loadHasMany(ctx context.Context, db *DB, q querier, d dialect, items []reflect.Value) error {
	if len(t.hasMany) == 0 || len(items) == 0 {
		return nil
	}
	parentIDs := make([]int64, 0, len(items))
	seenParents := make(map[int64]bool, len(items))
	for _, rv := range items {
		rec := rv.FieldByIndex(t.record).Addr().Interface().(*Record)
		for _, rel := range t.hasMany {
			if rel.isRefs {
				rv.FieldByIndex(rel.index).Set(reflect.ValueOf([]Ref{}))
			} else {
				rv.FieldByIndex(rel.index).Set(reflect.ValueOf([]int64{}))
			}
		}
		if rec.ID > 0 && !seenParents[rec.ID] {
			seenParents[rec.ID] = true
			parentIDs = append(parentIDs, rec.ID)
		}
	}
	if len(parentIDs) == 0 {
		return nil
	}
	marks := make([]string, len(parentIDs))
	args := make([]any, len(parentIDs))
	for i, id := range parentIDs {
		marks[i] = d.placeholder(i + 1)
		args[i] = id
	}
	inClause := strings.Join(marks, ", ")

	for _, rel := range t.hasMany {
		target := db.keeper(rel.target)
		var titleColName string
		soft := false
		if target != nil {
			if tc := target.titleColumn(); tc != nil {
				titleColName = tc.name
			}
			soft = target.soft
		}
		where := " WHERE " + d.quote(rel.fkCol) + " IN (" + inClause + ")"
		if soft {
			where += " AND " + d.quote("deleted_at") + " IS NULL"
		}
		order := " ORDER BY " + d.quote("id") + " ASC"
		if rel.isRefs {
			titleExpr := "''"
			if titleColName != "" {
				titleExpr = "COALESCE(" + d.quote(titleColName) + ", '')"
			}
			sqlText := "SELECT " + d.quote(rel.fkCol) + ", " + d.quote("id") + ", " + titleExpr +
				" FROM " + d.quote(rel.target) + where + order
			rows, err := q.QueryContext(ctx, sqlText, args...)
			if err != nil {
				return unavailable(ctx, d, err)
			}
			refsByParent := make(map[int64][]Ref, len(parentIDs))
			for rows.Next() {
				var pid, cid int64
				var cname string
				if err := rows.Scan(&pid, &cid, &cname); err != nil {
					rows.Close()
					return unavailable(ctx, d, err)
				}
				if titleColName == "" {
					cname = strconv.FormatInt(cid, 10)
				}
				refsByParent[pid] = append(refsByParent[pid], Ref{ID: cid, Name: cname})
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return unavailable(ctx, d, err)
			}
			rows.Close()
			for _, rv := range items {
				rec := rv.FieldByIndex(t.record).Addr().Interface().(*Record)
				if refs := refsByParent[rec.ID]; len(refs) > 0 {
					rv.FieldByIndex(rel.index).Set(reflect.ValueOf(refs))
				}
			}
		} else {
			sqlText := "SELECT " + d.quote(rel.fkCol) + ", " + d.quote("id") +
				" FROM " + d.quote(rel.target) + where + order
			rows, err := q.QueryContext(ctx, sqlText, args...)
			if err != nil {
				return unavailable(ctx, d, err)
			}
			idsByParent := make(map[int64][]int64, len(parentIDs))
			for rows.Next() {
				var pid, cid int64
				if err := rows.Scan(&pid, &cid); err != nil {
					rows.Close()
					return unavailable(ctx, d, err)
				}
				idsByParent[pid] = append(idsByParent[pid], cid)
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return unavailable(ctx, d, err)
			}
			rows.Close()
			for _, rv := range items {
				rec := rv.FieldByIndex(t.record).Addr().Interface().(*Record)
				if ids := idsByParent[rec.ID]; len(ids) > 0 {
					rv.FieldByIndex(rel.index).Set(reflect.ValueOf(ids))
				}
			}
		}
	}
	return nil
}

// joinTableInfo returns the join table name and column names for a
// many_to_many relation between tableA and tableB. The join table name is the
// two table names in alphabetical order joined with _, and the columns are
// <singular>_id.
func joinTableInfo(thisTable, targetTable string) (joinTable, thisCol, targetCol string) {
	thisCol = singular(thisTable) + "_id"
	targetCol = singular(targetTable) + "_id"
	if thisTable == targetTable {
		thisCol = singular(thisTable) + "_a_id"
		targetCol = singular(targetTable) + "_b_id"
	}
	if thisTable <= targetTable {
		joinTable = thisTable + "_" + targetTable
	} else {
		joinTable = targetTable + "_" + thisTable
	}
	return joinTable, thisCol, targetCol
}

func joinTableCreateSQL(d dialect, tableA, tableB string) string {
	jt, colA, colB := joinTableInfo(tableA, tableB)
	if tableA > tableB {
		tableA, tableB = tableB, tableA
		colA, colB = colB, colA
	}
	intCol := &column{kind: kindInteger}
	typ := d.columnType(intCol)
	if _, isMy := d.(mysql); isMy {
		return "CREATE TABLE IF NOT EXISTS " + d.quote(jt) + " (" +
			d.quote(colA) + " " + typ + " NOT NULL, " +
			d.quote(colB) + " " + typ + " NOT NULL, " +
			"UNIQUE KEY " + d.quote(jt+"_unique") + " (" + d.quote(colA) + ", " + d.quote(colB) + "), " +
			"FOREIGN KEY (" + d.quote(colA) + ") REFERENCES " + d.quote(tableA) + " (" + d.quote("id") + ") ON DELETE CASCADE, " +
			"FOREIGN KEY (" + d.quote(colB) + ") REFERENCES " + d.quote(tableB) + " (" + d.quote("id") + ") ON DELETE CASCADE" +
			")" + d.tableOptions()
	}
	return "CREATE TABLE IF NOT EXISTS " + d.quote(jt) + " (" +
		d.quote(colA) + " " + typ + " NOT NULL REFERENCES " + d.quote(tableA) + " (" + d.quote("id") + ") ON DELETE CASCADE, " +
		d.quote(colB) + " " + typ + " NOT NULL REFERENCES " + d.quote(tableB) + " (" + d.quote("id") + ") ON DELETE CASCADE, " +
		"UNIQUE (" + d.quote(colA) + ", " + d.quote(colB) + ")" +
		")"
}

func (t *table) manyToManyRelByName(name string) *manyToManyRel {
	for _, rel := range t.manyToMany {
		if rel.name == name {
			return rel
		}
	}
	return nil
}

// syncManyToMany validates every target ID in rels on rv (checking that each
// exists and is not soft-deleted, answering 422 on rel.name: "No <singular>
// has id <N>.") and replaces the join rows for parentID. Target rows are
// locked in one batched SELECT ... WHERE id IN (...) ORDER BY id ASC FOR
// UPDATE so concurrent updates listing the same IDs in different orders never
// deadlock. When the target table embeds SoftRecord, only links to active
// target rows are deleted on replacement so hidden links to soft-deleted
// targets are preserved.
func (t *table) syncManyToMany(ctx context.Context, db *DB, q querier, d dialect, parentID int64, rv reflect.Value, rels []*manyToManyRel) error {
	for _, rel := range rels {
		rawIDs := rv.FieldByIndex(rel.index).Interface().([]int64)
		seen := make(map[int64]bool, len(rawIDs))
		ids := make([]int64, 0, len(rawIDs))
		for _, id := range rawIDs {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		target := db.keeper(rel.target)
		targetSingular := singular(rel.target)
		soft := false
		if target != nil {
			targetSingular = target.singular
			soft = target.soft
		}
		for _, id := range ids {
			if id <= 0 {
				return warp.Invalid(map[string]string{rel.name: fmt.Sprintf("No %s has id %d.", targetSingular, id)})
			}
		}
		sortedIDs := slices.Clone(ids)
		slices.Sort(sortedIDs)
		if len(sortedIDs) > 0 {
			marks := make([]string, len(sortedIDs))
			args := make([]any, len(sortedIDs))
			for i, id := range sortedIDs {
				marks[i] = d.placeholder(i + 1)
				args[i] = id
			}
			sqlText := "SELECT " + d.quote("id") + " FROM " + d.quote(rel.target) +
				" WHERE " + d.quote("id") + " IN (" + strings.Join(marks, ", ") + ")"
			if soft {
				sqlText += " AND " + d.quote("deleted_at") + " IS NULL"
			}
			sqlText += " ORDER BY " + d.quote("id") + " ASC" + d.forUpdate()
			rows, err := q.QueryContext(ctx, sqlText, args...)
			if err != nil {
				return unavailable(ctx, d, err)
			}
			found := make(map[int64]bool, len(sortedIDs))
			for rows.Next() {
				var gotID int64
				if err := rows.Scan(&gotID); err != nil {
					rows.Close()
					return unavailable(ctx, d, err)
				}
				found[gotID] = true
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return unavailable(ctx, d, err)
			}
			rows.Close()
			for _, id := range ids {
				if !found[id] {
					return warp.Invalid(map[string]string{rel.name: fmt.Sprintf("No %s has id %d.", targetSingular, id)})
				}
			}
		}
		jt, thisCol, targetCol := joinTableInfo(t.name, rel.target)
		delSQL := "DELETE FROM " + d.quote(jt) + " WHERE " + d.quote(thisCol) + " = " + d.placeholder(1)
		if soft {
			delSQL += " AND " + d.quote(targetCol) + " IN (SELECT " + d.quote("id") + " FROM " + d.quote(rel.target) + " WHERE " + d.quote("deleted_at") + " IS NULL)"
		}
		if _, err := q.ExecContext(ctx, delSQL, parentID); err != nil {
			return unavailable(ctx, d, err)
		}
		insSQL := "INSERT INTO " + d.quote(jt) + " (" + d.quote(thisCol) + ", " + d.quote(targetCol) + ") VALUES (" + d.placeholder(1) + ", " + d.placeholder(2) + ")"
		for _, id := range sortedIDs {
			if _, err := q.ExecContext(ctx, insSQL, parentID, id); err != nil {
				return unavailable(ctx, d, err)
			}
		}
	}
	return nil
}

// checkExistingJoinTable verifies that an existing many_to_many join table jt
// between tableA and tableB has the two non-null integer columns, no extra NOT
// NULL column without a default, both foreign keys to id with ON DELETE
// CASCADE, and a unique index or constraint on the pair.
func checkExistingJoinTable(ctx context.Context, q querier, d dialect, tableA, tableB string, have map[string]columnInfo) error {
	_, firstErr, err := inspectJoinTable(ctx, q, d, tableA, tableB, have)
	if err != nil {
		return err
	}
	return firstErr
}

// inspectJoinTable checks an existing many_to_many join table between tableA
// and tableB, returning both the Difference rows for db.Diff and the first
// refusal error for startup migrate (one source of truth).
func inspectJoinTable(ctx context.Context, q querier, d dialect, tableA, tableB string, have map[string]columnInfo) (diffs []Difference, firstErr error, err error) {
	jt, colA, colB := joinTableInfo(tableA, tableB)
	if tableA > tableB {
		tableA, tableB = tableB, tableA
		colA, colB = colB, colA
	}
	setFirstErr := func(e error) {
		if firstErr == nil {
			firstErr = e
		}
	}
	intCol := &column{kind: kindInteger}
	wantType := d.columnType(intCol)
	wantSpec := wantType + " NOT NULL"
	_, isSq := d.(sqlite)
	_, isMy := d.(mysql)
	rebuildTail := "drop or rebuild the join table by hand."
	for _, reqCol := range []string{colA, colB} {
		info, ok := have[reqCol]
		if !ok {
			diffs = append(diffs, Difference{
				Table:    jt,
				Item:     reqCol,
				Database: "missing",
				Model:    wantSpec,
			})
			setFirstErr(fmt.Errorf("join table %s has no column %s; %s", jt, reqCol, rebuildTail))
			continue
		}
		dbType := info.typ
		if info.rawType != "" {
			dbType = info.rawType
		}
		typeMismatch := !strings.EqualFold(info.typ, wantType)
		nullMismatch := !info.notNull
		if typeMismatch {
			setFirstErr(fmt.Errorf("join table %s has column %s as %s, and many_to_many needs %s; %s", jt, reqCol, info.typ, wantType, rebuildTail))
		} else if nullMismatch {
			setFirstErr(fmt.Errorf("join table %s has column %s without NOT NULL; %s", jt, reqCol, rebuildTail))
		}
		if typeMismatch && !nullMismatch {
			diffs = append(diffs, Difference{
				Table:    jt,
				Item:     reqCol,
				Database: dbType,
				Model:    wantType,
			})
		} else if typeMismatch || nullMismatch {
			diffs = append(diffs, Difference{
				Table:    jt,
				Item:     reqCol,
				Database: formatColSpec(dbType, info.notNull),
				Model:    wantSpec,
			})
		}
	}
	pkCount := 0
	for _, info := range have {
		if info.pk {
			pkCount++
		}
	}
	for _, name := range slices.Sorted(maps.Keys(have)) {
		if name == colA || name == colB {
			continue
		}
		info := have[name]
		// On PostgreSQL and MySQL, identity and AUTO_INCREMENT columns already set
		// info.dflt = true. On SQLite, a lone INTEGER PRIMARY KEY column is a rowid
		// alias filled automatically by SQLite even when declared NOT NULL without a
		// default; any other primary key (such as VARCHAR PRIMARY KEY) is not.
		sqliteRowidPK := isSq && info.pk && pkCount == 1 && strings.EqualFold(info.typ, "INTEGER")
		if info.notNull && !info.dflt && !sqliteRowidPK {
			shown := info.typ
			if info.rawType != "" {
				shown = info.rawType
			}
			diffs = append(diffs, Difference{
				Table:    jt,
				Item:     name,
				Database: formatColSpec(shown, info.notNull),
				Model:    "not in model",
			})
			if isSq {
				setFirstErr(fmt.Errorf("join table %s has column %s, which is NOT NULL with no default, so every new link would be refused; %s", jt, name, rebuildTail))
				continue
			}
			decl := shown
			if info.declared != "" {
				decl = info.declared
			}
			dropSQL := "ALTER TABLE " + d.quote(jt) + " DROP COLUMN " + d.quote(name)
			if info.pk {
				setFirstErr(fmt.Errorf("join table %s has column %s, which is NOT NULL with no default, so every new link would be refused; run %s; before starting.",
					jt, name, dropSQL))
				continue
			}
			commentNote := ""
			if isMy && strings.Contains(info.comment, `\`) {
				commentNote = " (and re-add its comment)"
			}
			if info.unique {
				nullSQL := "ALTER TABLE " + d.quote(jt) + " ALTER COLUMN " + d.quote(name) + " DROP NOT NULL"
				if isMy {
					nullSQL = "ALTER TABLE " + d.quote(jt) + " MODIFY COLUMN " + d.quote(name) + " " + mysqlColumnDef(decl, info, "NULL")
				}
				setFirstErr(fmt.Errorf("join table %s has column %s, which is NOT NULL with no default, so every new link would be refused; run %s, or %s%s; before starting.",
					jt, name, dropSQL, nullSQL, commentNote))
				continue
			}
			if alterSQL, ok := joinExtraColumnDefaultSQL(d, jt, name, shown, decl, info, isMy); ok {
				setFirstErr(fmt.Errorf("join table %s has column %s, which is NOT NULL with no default, so every new link would be refused; run %s%s, or %s; before starting.",
					jt, name, alterSQL, commentNote, dropSQL))
				continue
			}
			setFirstErr(fmt.Errorf("join table %s has column %s, which is NOT NULL with no default, so every new link would be refused; run %s, or give it a default of its type; before starting.",
				jt, name, dropSQL))
		}
	}
	fks, err := d.foreignKeys(ctx, q, jt)
	if err != nil {
		return nil, nil, err
	}
	for _, pair := range []struct{ col, target string }{{colA, tableA}, {colB, tableB}} {
		colFKs := fks[pair.col]
		wantRef := "REFERENCES " + d.quote(pair.target) + " (" + d.quote("id") + ") ON DELETE CASCADE"
		wantRefDiff := "REFERENCES " + pair.target + " (id) ON DELETE CASCADE"
		newName := jt + "_" + pair.col + "_fkey"
		addFKClause := "ADD CONSTRAINT " + d.quote(newName) + " FOREIGN KEY (" + d.quote(pair.col) + ") " + wantRef
		if len(colFKs) == 0 {
			diffs = append(diffs, Difference{
				Table:    jt,
				Item:     pair.col,
				Database: "no foreign key",
				Model:    wantRefDiff,
			})
			if isSq {
				setFirstErr(fmt.Errorf("join table %s has no foreign key on column %s to %s; %s", jt, pair.col, pair.target, rebuildTail))
			} else {
				setFirstErr(fmt.Errorf("join table %s has no foreign key on column %s to %s; run ALTER TABLE %s %s; before starting.",
					jt, pair.col, pair.target, d.quote(jt), addFKClause))
			}
			continue
		}
		for _, fk := range colFKs {
			if fk.target != pair.target || fk.column != "id" || fk.onDelete != "CASCADE" {
				gotRefDiff := fmt.Sprintf("REFERENCES %s (%s) ON DELETE %s", fk.target, fk.column, fk.onDelete)
				diffs = append(diffs, Difference{
					Table:    jt,
					Item:     pair.col,
					Database: gotRefDiff,
					Model:    wantRefDiff,
				})
				if isSq {
					setFirstErr(fmt.Errorf("join table %s has foreign key on column %s as REFERENCES %s (%s) ON DELETE %s, and many_to_many needs %s; %s",
						jt, pair.col, fk.target, fk.column, fk.onDelete, wantRef, rebuildTail))
				} else {
					dropClause := "DROP CONSTRAINT " + d.quote(fk.name)
					if isMy {
						dropClause = "DROP FOREIGN KEY " + d.quote(fk.name)
					}
					alterSQL := "ALTER TABLE " + d.quote(jt) + " " + dropClause + ", " + addFKClause
					setFirstErr(fmt.Errorf("join table %s has foreign key %s on column %s as REFERENCES %s (%s) ON DELETE %s, and many_to_many needs %s; run %s; before starting.",
						jt, fk.name, pair.col, fk.target, fk.column, fk.onDelete, wantRef, alterSQL))
				}
			}
		}
	}
	hasUniq, err := d.hasUniquePair(ctx, q, jt, colA, colB)
	if err != nil {
		return nil, nil, err
	}
	if !hasUniq {
		diffs = append(diffs, Difference{
			Table:    jt,
			Item:     jt + "_unique",
			Database: "missing",
			Model:    "unique index",
		})
		uniqSQL := "CREATE UNIQUE INDEX " + d.quote(jt+"_unique") + " ON " + d.quote(jt) + " (" + d.quote(colA) + ", " + d.quote(colB) + ")"
		setFirstErr(fmt.Errorf("join table %s has no unique constraint on (%s, %s); run %s; before starting.", jt, colA, colB, uniqSQL))
	}
	return diffs, firstErr, nil
}

func mysqlColumnDef(shown string, info columnInfo, tail string) string {
	def := shown
	if info.charset != "" {
		def += " CHARACTER SET " + info.charset
	}
	if info.collation != "" {
		def += " COLLATE " + info.collation
	}
	if tail != "" {
		def += " " + tail
	}
	if info.comment != "" && !strings.Contains(info.comment, `\`) {
		escaped := strings.ReplaceAll(info.comment, `'`, `''`)
		def += " COMMENT '" + escaped + "'"
	}
	return def
}

func joinExtraColumnDefaultSQL(d dialect, jt, col, shown, decl string, info columnInfo, isMy bool) (string, bool) {
	up := strings.ToUpper(strings.TrimSpace(shown))
	if strings.HasSuffix(up, "[]") || strings.Contains(up, "ARRAY") {
		return "", false
	}
	base, _, _ := strings.Cut(up, "(")
	base = strings.TrimSpace(base)
	for _, suf := range []string{" UNSIGNED", " ZEROFILL"} {
		base = strings.TrimSuffix(base, suf)
	}
	base = strings.TrimSpace(base)
	if isMy {
		switch base {
		case "TINYTEXT", "TEXT", "MEDIUMTEXT", "LONGTEXT":
			return fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s %s", d.quote(jt), d.quote(col), mysqlColumnDef(decl, info, "NOT NULL DEFAULT ('')")), true
		case "TINYBLOB", "BLOB", "MEDIUMBLOB", "LONGBLOB":
			return fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s %s", d.quote(jt), d.quote(col), mysqlColumnDef(decl, info, "NOT NULL DEFAULT (_binary'')")), true
		case "JSON":
			return fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s %s", d.quote(jt), d.quote(col), mysqlColumnDef(decl, info, "NOT NULL DEFAULT ('{}')")), true
		case "VARCHAR", "CHAR":
			return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT ''", d.quote(jt), d.quote(col)), true
		case "VARBINARY", "BINARY":
			return fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s %s", d.quote(jt), d.quote(col), mysqlColumnDef(decl, info, "NOT NULL DEFAULT (_binary'')")), true
		case "TINYINT", "SMALLINT", "MEDIUMINT", "INT", "INTEGER", "BIGINT", "FLOAT", "DOUBLE", "DOUBLE PRECISION", "REAL", "DECIMAL", "DEC", "NUMERIC":
			return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT 0", d.quote(jt), d.quote(col)), true
		case "BOOL", "BOOLEAN":
			return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT 0", d.quote(jt), d.quote(col)), true
		case "DATETIME":
			return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT '0001-01-01 00:00:00.000000'", d.quote(jt), d.quote(col)), true
		case "DATE":
			return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT '0001-01-01'", d.quote(jt), d.quote(col)), true
		case "TIME":
			return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT '00:00:00'", d.quote(jt), d.quote(col)), true
		}
		return "", false
	}
	switch base {
	case "TEXT", "VARCHAR", "CHARACTER VARYING", "CHAR", "CHARACTER", "BPCHAR":
		return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT ''", d.quote(jt), d.quote(col)), true
	case "SMALLINT", "INT2", "INTEGER", "INT", "INT4", "BIGINT", "INT8", "REAL", "FLOAT4", "DOUBLE PRECISION", "FLOAT8", "NUMERIC", "DECIMAL":
		return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT 0", d.quote(jt), d.quote(col)), true
	case "BOOLEAN", "BOOL":
		return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT FALSE", d.quote(jt), d.quote(col)), true
	case "BYTEA":
		return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT '\\x'", d.quote(jt), d.quote(col)), true
	case "TIMESTAMPTZ", "TIMESTAMP WITH TIME ZONE", "TIMESTAMP", "TIMESTAMP WITHOUT TIME ZONE":
		return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT '0001-01-01T00:00:00Z'", d.quote(jt), d.quote(col)), true
	case "DATE":
		return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT '0001-01-01'", d.quote(jt), d.quote(col)), true
	}
	return "", false
}

// orderTablesForMigration returns tables ordered so that any parent table in a
// belongs_to relation comes before its child table.
func orderTablesForMigration(tables []*table) []*table {
	byName := make(map[string]*table, len(tables))
	for _, t := range tables {
		byName[t.name] = t
	}
	visited := make(map[string]int, len(tables)) // 0: unvisited, 1: visiting, 2: done
	var out []*table
	var visit func(t *table)
	visit = func(t *table) {
		if visited[t.name] != 0 {
			return
		}
		visited[t.name] = 1
		for _, rel := range t.belongsTo {
			if parent := byName[rel.target]; parent != nil && parent != t {
				visit(parent)
			}
		}
		visited[t.name] = 2
		out = append(out, t)
	}
	for _, t := range tables {
		visit(t)
	}
	return out
}

// relationField inspects f to see if it is a non-column relation field (*Ref,
// []Ref, or []int64 with many_to_many / has_many) and records it on w.
func (w *walker) relationField(f reflect.StructField, name, at string, index []int) bool {
	tag := f.Tag.Get("data")
	switch f.Type {
	case refPtrType:
		var target string
		for part := range strings.SplitSeq(tag, ",") {
			part = strings.TrimSpace(part)
			if t, ok := strings.CutPrefix(part, "belongs_to="); ok {
				target = t
			}
		}
		w.refPtrs = append(w.refPtrs, refCandidate{name: name, field: at, index: index, target: target})
		return true
	case refSliceType:
		for part := range strings.SplitSeq(tag, ",") {
			part = strings.TrimSpace(part)
			if hm, ok := strings.CutPrefix(part, "has_many="); ok {
				target, fkCol := parseHasManyTarget(hm, w.t.singular)
				if !tableName.MatchString(target) {
					w.fail("%s is tagged data:%q, and %q is not a table name; use lower-case letters, digits and _, such as %s.", at, tag, target, suggestTable(target))
					return true
				}
				if !tableName.MatchString(fkCol) {
					w.fail("%s is tagged data:%q, and %q is not a column name; use lower-case letters, digits and _, such as %s.", at, tag, fkCol, suggestTable(fkCol))
					return true
				}
				if !hasReadonlyTag(f.Tag.Get("warp")) {
					w.fail("%s is tagged data:%q; tag it warp:\"readonly\" too, since has_many is read only.", at, tag)
					return true
				}
				w.t.hasMany = append(w.t.hasMany, &hasManyRel{
					name: name, field: at, index: index, rawTag: part, target: target, fkCol: fkCol, isRefs: true,
				})
				return true
			}
		}
		var target string
		for part := range strings.SplitSeq(tag, ",") {
			part = strings.TrimSpace(part)
			if t, ok := strings.CutPrefix(part, "many_to_many="); ok {
				target = t
			}
		}
		w.refSlices = append(w.refSlices, refCandidate{name: name, field: at, index: index, target: target})
		return true
	case idSliceType:
		for part := range strings.SplitSeq(tag, ",") {
			part = strings.TrimSpace(part)
			if target, ok := strings.CutPrefix(part, "many_to_many="); ok {
				if !tableName.MatchString(target) {
					w.fail("%s is tagged data:%q, and %q is not a table name; use lower-case letters, digits and _, such as %s.", at, tag, target, suggestTable(target))
					return true
				}
				for _, prev := range w.t.manyToMany {
					if prev.target == target {
						w.fail("%s and %s are both tagged data:\"many_to_many=%s\"; use at most one many_to_many relation to %s on a model.", prev.field, at, target, target)
						return true
					}
				}
				w.t.manyToMany = append(w.t.manyToMany, &manyToManyRel{
					name: name, field: at, index: index, target: target,
				})
				return true
			}
			if hm, ok := strings.CutPrefix(part, "has_many="); ok {
				target, fkCol := parseHasManyTarget(hm, w.t.singular)
				if !tableName.MatchString(target) {
					w.fail("%s is tagged data:%q, and %q is not a table name; use lower-case letters, digits and _, such as %s.", at, tag, target, suggestTable(target))
					return true
				}
				if !tableName.MatchString(fkCol) {
					w.fail("%s is tagged data:%q, and %q is not a column name; use lower-case letters, digits and _, such as %s.", at, tag, fkCol, suggestTable(fkCol))
					return true
				}
				if !hasReadonlyTag(f.Tag.Get("warp")) {
					w.fail("%s is tagged data:%q; tag it warp:\"readonly\" too, since has_many is read only.", at, tag)
					return true
				}
				w.t.hasMany = append(w.t.hasMany, &hasManyRel{
					name: name, field: at, index: index, rawTag: part, target: target, fkCol: fkCol, isRefs: false,
				})
				return true
			}
		}
		return false
	}
	return false
}

func hasReadonlyTag(warpTag string) bool {
	for part := range strings.SplitSeq(warpTag, ",") {
		if strings.TrimSpace(part) == "readonly" {
			return true
		}
	}
	return false
}

type startupMistakeError struct{ msg string }

func (e startupMistakeError) Error() string             { return e.msg }
func (startupMistakeError) IsRegistrationMistake() bool { return true }

func checkStartupRelations(tables []*table) error {
	byName := make(map[string]*table, len(tables))
	for _, t := range tables {
		byName[t.name] = t
	}
	for _, t := range tables {
		for _, rel := range t.belongsTo {
			if byName[rel.target] == nil {
				return startupMistakeError{fmt.Sprintf("warp: %s: %s is tagged data:\"belongs_to=%s\", and no store keeps table %s; register a store for %s.",
					t.name, rel.col.field, rel.target, rel.target, rel.target)}
			}
		}
		for _, rel := range t.manyToMany {
			if byName[rel.target] == nil {
				return startupMistakeError{fmt.Sprintf("warp: %s: %s is tagged data:\"many_to_many=%s\", and no store keeps table %s; register a store for %s.",
					t.name, rel.field, rel.target, rel.target, rel.target)}
			}
		}
		for _, rel := range t.hasMany {
			child := byName[rel.target]
			if child == nil {
				return startupMistakeError{fmt.Sprintf("warp: %s: %s is tagged data:%q, and no store keeps table %s; register a store for %s.",
					t.name, rel.field, rel.rawTag, rel.target, rel.target)}
			}
			c := child.col(rel.fkCol)
			if c == nil {
				return startupMistakeError{fmt.Sprintf("warp: %s: %s is tagged data:%q, and %s (%s) has no column %s; tag it has_many=%s:<column>, or add the belongs_to field to %s.",
					t.name, rel.field, rel.rawTag, child.name, child.model, rel.fkCol, child.name, child.model)}
			}
			if c.kind != kindInteger {
				return startupMistakeError{fmt.Sprintf("warp: %s: %s is tagged data:%q, and %s.%s is not an integer column; use an int64 or *int64 belongs_to field on %s.",
					t.name, rel.field, rel.rawTag, child.name, rel.fkCol, child.model)}
			}
		}
	}
	return nil
}

func parseHasManyTarget(spec, parentSingular string) (target, fkCol string) {
	target, fkCol, ok := strings.Cut(spec, ":")
	if !ok || fkCol == "" {
		fkCol = parentSingular + "_id"
	}
	return target, fkCol
}

// pairRelations matches *Ref fields to belongs_to columns and []Ref fields to
// many_to_many relations.
func (w *walker) pairRelations() {
	for _, rc := range w.refPtrs {
		var matched *belongsToRel
		for _, rel := range w.t.belongsTo {
			if rc.target != "" && rel.target == rc.target {
				matched = rel
				break
			}
			if rel.col.name == rc.name+"_id" {
				matched = rel
				break
			}
		}
		if matched != nil {
			matched.hasRef = true
			matched.refName = rc.name
			matched.refField = rc.field
			matched.refIndex = rc.index
		}
	}
	for _, rc := range w.refSlices {
		var matched *manyToManyRel
		for _, rel := range w.t.manyToMany {
			if rc.target != "" && rel.target == rc.target {
				matched = rel
				break
			}
			prefix := strings.TrimSuffix(rel.name, "_ids")
			if rc.name == rel.target || rc.name == prefix+"s" || rc.name == prefix {
				matched = rel
				break
			}
		}
		if matched != nil {
			matched.hasRef = true
			matched.refName = rc.name
			matched.refField = rc.field
			matched.refIndex = rc.index
		}
	}
}

// validateRelationTargets checks that every registered store that is a target
// of a belongs_to, many_to_many, or has_many []Ref relation has a text column
// to name its records.
func (db *DB) validateRelationTargets() {
	db.mu.Lock()
	tables := slices.Clone(db.tables)
	db.mu.Unlock()
	byName := make(map[string]*table, len(tables))
	for _, t := range tables {
		byName[t.name] = t
	}
	for _, t := range tables {
		for _, rel := range t.belongsTo {
			if target := byName[rel.target]; target != nil {
				db.checkTitle(target)
				if t.soft && !target.soft {
					if t.softParentReported == nil {
						t.softParentReported = map[string]bool{}
					}
					if !t.softParentReported[target.name] {
						t.softParentReported[target.name] = true
						db.app.Mistake("%s: %s embeds data.SoftRecord and belongs_to %s (%s), which does not; make %s embed data.SoftRecord too, or make %s embed data.Record.",
							t.name, t.model, target.name, target.model, target.model, t.model)
					}
				}
			}
		}
		for _, rel := range t.manyToMany {
			if target := byName[rel.target]; target != nil {
				db.checkTitle(target)
			}
		}
		for _, rel := range t.hasMany {
			if rel.isRefs {
				if target := byName[rel.target]; target != nil {
					db.checkTitle(target)
				}
			}
		}
	}
}
