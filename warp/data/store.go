package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/flakerimi/weft/internal/datahook"
	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/events"
)

// Record is what every model embeds, by value: its id and the times it was
// made and last changed, which the store sets. All three are answered and
// never read from a request.
type Record struct {
	ID        int64     `json:"id" warp:"readonly"`
	CreatedAt time.Time `json:"created_at" warp:"readonly"`
	UpdatedAt time.Time `json:"updated_at" warp:"readonly"`
}

// ID is the input of a route that names one record by its path, such as
// GET /products/{id}.
type ID struct {
	ID int64 `path:"id"`
}

// Store keeps the records of the model T in one table. Its columns are the
// json names of T's fields, an embedded struct's included; a field tagged
// json:"-" is not kept. Text, numbers, bools, times and bytes can be kept, a
// pointer to one as a column that may be NULL. A field with the rule unique
// gets a unique index, and a value another record has is answered 422 on that
// field. A call the database refuses because another connection holds it past
// the busy timeout is a warp.Unavailable, answered 503.
type Store[T any] struct {
	db   *DB
	name string
	t    *table // nil when T cannot be kept
}

// NewStore returns the store of T in the table named table, which it records
// on db for the data module to make at start; nothing is opened. T embeds
// Record by value. A mistake in T or in the name is reported by the app.
// Call it from a module's Register and keep the store.
func NewStore[T any](db *DB, table string) *Store[T] {
	s := &Store[T]{db: db, name: table}
	if db == nil { // the app reports that the data module is missing
		return s
	}
	t, mistakes := tableOf(reflect.TypeFor[T](), table)
	ok := len(mistakes) == 0
	if !tableName.MatchString(table) {
		db.app.Mistake("a store's table is named %q; use lower-case letters, digits and _, such as %s.", table, suggestTable(table))
		ok = false
	}
	for _, m := range mistakes {
		db.app.Mistake("%s", m)
	}
	if ok && db.add(t) {
		s.t = t
		if t.hasFiles() && db.app != nil {
			recordTableFileMeta(reflect.TypeFor[T](), table, "", nil, db.app)
			for _, c := range t.cols {
				if c.file.isFile {
					datahook.RequireModule(db.app, "storage", fmt.Sprintf("%s: %s has a *data.File field and the app has no storage module; list storage.Module() in app/modules.go.", table, c.field))
					break
				}
			}
		}
	}
	return s
}

// ready returns what a call runs on: the transaction on ctx or the database.
func (s *Store[T]) ready(ctx context.Context) (querier, dialect, error) {
	if s.db == nil || s.t == nil {
		return nil, nil, fmt.Errorf("warp: the %s store cannot be used, since the app reported a mistake when it was made; fix that first.", s.name)
	}
	conn, d := s.db.handle()
	if conn == nil {
		return nil, nil, fmt.Errorf("warp: the %s store was used before the app started; use it from a handler, or after Start.", s.name)
	}
	if s.db.stopped() {
		return nil, nil, errStopping
	}
	q, err := s.db.q(ctx, conn)
	return q, d, err
}

// notFound is the answer for a record that does not exist.
func (s *Store[T]) notFound(id int64) error {
	return warp.NotFound(fmt.Sprintf("No %s has id %d.", s.t.singular, id))
}

// taken turns a unique violation into a 422 on the field, a foreign-key
// violation into a 409 Conflict, and a busy database into the 503; any other
// error is returned as it is.
func (s *Store[T]) taken(ctx context.Context, d dialect, err error) error {
	if name, ok := d.uniqueColumn(err, s.name); ok {
		if c := s.t.col(name); c != nil {
			return warp.Invalid(map[string]string{c.name: "This is already taken."})
		}
	}
	if d != nil && d.foreignKeyViolation(err) {
		return warp.Conflict(fmt.Sprintf("This %s references a record that does not exist; check its related records and try again.", strings.ReplaceAll(s.t.singular, "_", " ")))
	}
	return unavailable(ctx, d, err)
}

// Get returns the record with the id, or a warp.NotFound.
func (s *Store[T]) Get(ctx context.Context, id int64) (T, error) {
	return s.get(ctx, id, false)
}

// GetForUpdate returns the record with the id, as Get does, and inside Tx
// holds it until the transaction ends: another transaction that changes,
// deletes or locks it waits until then, and reads it as this one left it.
// PostgreSQL and MySQL lock the row; SQLite's transaction holds the whole
// database already. Outside Tx it is Get.
func (s *Store[T]) GetForUpdate(ctx context.Context, id int64) (T, error) {
	return s.get(ctx, id, s.db.inTx(ctx))
}

func (s *Store[T]) get(ctx context.Context, id int64, lock bool) (T, error) {
	var v T
	q, d, err := s.ready(ctx)
	if err != nil {
		return v, err
	}
	sqlText := s.t.selectSQL(d)
	if lock {
		sqlText += d.forUpdate()
	}
	rv := reflect.ValueOf(&v).Elem()
	err = s.t.scan(d, q.QueryRowContext(ctx, sqlText, id), rv)
	if errors.Is(err, sql.ErrNoRows) {
		return v, s.notFound(id)
	}
	if err != nil {
		return v, unavailable(ctx, d, err)
	}
	if err := s.t.loadRelations(ctx, s.db, q, d, []reflect.Value{rv}); err != nil {
		return v, err
	}
	if err := s.t.loadFiles(ctx, q, d, []reflect.Value{rv}); err != nil {
		return v, err
	}
	return v, nil
}

// Create adds v as a new record and sets its ID, CreatedAt and UpdatedAt,
// whatever they held before. A value another record has in a unique field is
// a warp.Invalid on that field, and v is left as it was.
func (s *Store[T]) Create(ctx context.Context, v *T) error {
	q, d, err := s.ready(ctx)
	if err != nil {
		return err
	}
	if v == nil {
		return fmt.Errorf("data: Create of %s was given a nil record", s.name)
	}
	if (len(s.t.belongsTo) > 0 || len(s.t.manyToMany) > 0 || len(s.t.hasMany) > 0 || s.t.hasFiles()) && !s.db.inTx(ctx) {
		return s.db.Tx(ctx, func(txCtx context.Context) error {
			return s.Create(txCtx, v)
		})
	}
	rv := reflect.ValueOf(v).Elem()
	if err := s.t.validateBelongsTo(ctx, s.db, q, d, rv, nil, false, s.db.inTx(ctx)); err != nil {
		return err
	}
	if s.t.hasFiles() {
		if err := s.t.validatePendingFiles(ctx, s.db, q, d, rv, nil, false, nil); err != nil {
			return err
		}
	}
	now := s.db.now()
	cols := s.t.inserted()
	args := make([]any, len(cols))
	for i, c := range cols {
		if c.auto { // created_at, updated_at, deleted_at
			if c.name == "deleted_at" {
				args[i] = nil
			} else {
				args[i] = d.timeValue(now)
			}
			continue
		}
		if args[i], err = s.t.value(d, c, rv); err != nil {
			return err
		}
	}
	var id int64
	if d.supportsReturning() {
		if err := q.QueryRowContext(ctx, s.t.insertSQL(d), args...).Scan(&id); err != nil {
			return s.taken(ctx, d, err)
		}
	} else {
		res, err := q.ExecContext(ctx, s.t.insertSQL(d), args...)
		if err != nil {
			return s.taken(ctx, d, err)
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
	}
	if len(s.t.manyToMany) > 0 {
		if err := s.t.syncManyToMany(ctx, s.db, q, d, id, rv, s.t.manyToMany); err != nil {
			return err
		}
	}
	if s.t.hasFiles() {
		if err := s.t.attachPendingFiles(ctx, q, d, id, rv, nil, false, nil); err != nil {
			return err
		}
	}
	origRec := *rv.FieldByIndex(s.t.record).Addr().Interface().(*Record)
	rec := rv.FieldByIndex(s.t.record).Addr().Interface().(*Record)
	rec.ID, rec.CreatedAt, rec.UpdatedAt = id, now, now
	if err := s.t.loadRelations(ctx, s.db, q, d, []reflect.Value{rv}); err != nil {
		*rec = origRec
		return err
	}
	if err := s.t.loadFiles(ctx, q, d, []reflect.Value{rv}); err != nil {
		*rec = origRec
		return err
	}
	for _, c := range cols {
		if !c.auto && c.kind == kindTime {
			fv := rv.FieldByIndex(c.index)
			if fv.Kind() == reflect.Pointer {
				if !fv.IsNil() {
					tr := fv.Elem().Interface().(time.Time).UTC().Truncate(time.Microsecond)
					fv.Set(reflect.ValueOf(&tr))
				}
			} else {
				fv.Set(reflect.ValueOf(fv.Interface().(time.Time).UTC().Truncate(time.Microsecond)))
			}
		}
	}
	if s.t.soft {
		if c := s.t.col("deleted_at"); c != nil {
			rv.FieldByIndex(c.index).SetZero()
		}
	}
	s.emitID(ctx, "created", id)
	return nil
}

// Update writes the fields of v that fields names, by their json names, and
// updated_at, to the record with the id, and returns the record as it is
// now; v itself is not changed. With no fields it writes nothing, not even
// updated_at, and returns the record. A name T does not have, or id,
// created_at or updated_at, which the store sets, is an error, and nothing
// is written. A field of T's own tagged warp:"readonly" is written: readonly
// is about what a request may send, and server code may set such a field. A missing
// record is a warp.NotFound; a value another record has in a unique field is
// a warp.Invalid on that field.
func (s *Store[T]) Update(ctx context.Context, id int64, v *T, fields []string) (T, error) {
	var out T
	q, d, err := s.ready(ctx)
	if err != nil {
		return out, err
	}
	var cols []*column
	var m2mRels []*manyToManyRel
	for _, name := range fields {
		if rel := s.t.manyToManyRelByName(name); rel != nil {
			if !slices.Contains(m2mRels, rel) {
				m2mRels = append(m2mRels, rel)
			}
			continue
		}
		c := s.t.col(name)
		switch {
		case c == nil:
			return out, fmt.Errorf("data: %s has no field %q to update", s.name, name)
		case c.auto:
			return out, fmt.Errorf("data: %s has no field %q to update, since the store sets it", s.name, name)
		}
		if !slices.Contains(cols, c) {
			cols = append(cols, c)
		}
	}
	if len(cols) == 0 && len(m2mRels) == 0 {
		return s.Get(ctx, id)
	}
	if v == nil {
		return out, fmt.Errorf("data: Update of %s was given a nil record", s.name)
	}
	hasBelongsTo := false
	for _, rel := range s.t.belongsTo {
		if slices.Contains(cols, rel.col) {
			hasBelongsTo = true
			break
		}
	}
	hasFileCol := false
	for _, c := range cols {
		if c.file.isFile {
			hasFileCol = true
			break
		}
	}
	if (hasBelongsTo || hasFileCol || len(m2mRels) > 0 || len(s.t.hasMany) > 0 || s.t.hasFiles()) && !s.db.inTx(ctx) {
		var txOut T
		err := s.db.Tx(ctx, func(txCtx context.Context) error {
			var err error
			txOut, err = s.Update(txCtx, id, v, fields)
			return err
		})
		return txOut, err
	}
	rv := reflect.ValueOf(v).Elem()
	if err := s.t.validateBelongsTo(ctx, s.db, q, d, rv, cols, true, s.db.inTx(ctx)); err != nil {
		return out, err
	}
	var existingFiles map[string]int64
	if hasFileCol {
		existingFiles, err = s.t.readRecordFileIDs(ctx, q, d, id)
		if err != nil {
			return out, err
		}
		if err := s.t.validatePendingFiles(ctx, s.db, q, d, rv, cols, true, existingFiles); err != nil {
			return out, err
		}
	}
	outRV := reflect.ValueOf(&out).Elem()
	if len(cols) == 0 {
		// Only many_to_many fields were sent: update updated_at, check the record
		// exists and is active, sync the join rows, and load relations.
		now := d.timeValue(s.db.now())
		if d.supportsReturning() {
			err = s.t.scan(d, q.QueryRowContext(ctx, s.t.updateSQL(d, nil), now, id), outRV)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				return out, s.notFound(id)
			case err != nil:
				return out, s.taken(ctx, d, err)
			}
		} else {
			if _, err := q.ExecContext(ctx, s.t.updateSQL(d, nil), now, id); err != nil {
				return out, s.taken(ctx, d, err)
			}
			err = s.t.scan(d, q.QueryRowContext(ctx, s.t.selectSQL(d), id), outRV)
			if errors.Is(err, sql.ErrNoRows) {
				return out, s.notFound(id)
			}
			if err != nil {
				return out, unavailable(ctx, d, err)
			}
		}
		if err := s.t.syncManyToMany(ctx, s.db, q, d, id, rv, m2mRels); err != nil {
			return out, err
		}
		if err := s.t.loadRelations(ctx, s.db, q, d, []reflect.Value{outRV}); err != nil {
			return out, err
		}
		if err := s.t.loadFiles(ctx, q, d, []reflect.Value{outRV}); err != nil {
			return out, err
		}
		s.emitID(ctx, "updated", id)
		return out, nil
	}
	var oldFilesToDelete []int64
	if hasFileCol {
		for _, c := range cols {
			if !c.file.isFile {
				continue
			}
			oldID := existingFiles[c.name]
			if oldID <= 0 {
				continue
			}
			fv := rv.FieldByIndex(c.index)
			var newID int64
			if !fv.IsNil() {
				newID = fv.Interface().(*File).ID
			}
			if newID != oldID {
				oldFilesToDelete = append(oldFilesToDelete, oldID)
			}
		}
	}
	args := make([]any, 0, len(cols)+2)
	for _, c := range cols {
		a, err := s.t.value(d, c, rv)
		if err != nil {
			return out, err
		}
		args = append(args, a)
	}
	args = append(args, d.timeValue(s.db.now()), id)
	if d.supportsReturning() {
		err = s.t.scan(d, q.QueryRowContext(ctx, s.t.updateSQL(d, cols), args...), outRV)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return out, s.notFound(id)
		case err != nil:
			return out, s.taken(ctx, d, err)
		}
		if hasFileCol {
			if err := s.t.attachPendingFiles(ctx, q, d, id, rv, cols, true, existingFiles); err != nil {
				return out, err
			}
			if err := s.db.deleteFilesAndRemoveAfterCommit(ctx, q, d, oldFilesToDelete); err != nil {
				return out, err
			}
		}
		if len(m2mRels) > 0 {
			if err := s.t.syncManyToMany(ctx, s.db, q, d, id, rv, m2mRels); err != nil {
				return out, err
			}
		}
		if err := s.t.loadRelations(ctx, s.db, q, d, []reflect.Value{outRV}); err != nil {
			return out, err
		}
		if err := s.t.loadFiles(ctx, q, d, []reflect.Value{outRV}); err != nil {
			return out, err
		}
		s.emitID(ctx, "updated", id)
		return out, nil
	}
	if _, err := q.ExecContext(ctx, s.t.updateSQL(d, cols), args...); err != nil {
		return out, s.taken(ctx, d, err)
	}
	err = s.t.scan(d, q.QueryRowContext(ctx, s.t.selectSQL(d), id), outRV)
	if errors.Is(err, sql.ErrNoRows) {
		return out, s.notFound(id)
	}
	if err != nil {
		return out, unavailable(ctx, d, err)
	}
	if hasFileCol {
		if err := s.t.attachPendingFiles(ctx, q, d, id, rv, cols, true, existingFiles); err != nil {
			return out, err
		}
		if err := s.db.deleteFilesAndRemoveAfterCommit(ctx, q, d, oldFilesToDelete); err != nil {
			return out, err
		}
	}
	if len(m2mRels) > 0 {
		if err := s.t.syncManyToMany(ctx, s.db, q, d, id, rv, m2mRels); err != nil {
			return out, err
		}
	}
	if err := s.t.loadRelations(ctx, s.db, q, d, []reflect.Value{outRV}); err != nil {
		return out, err
	}
	if err := s.t.loadFiles(ctx, q, d, []reflect.Value{outRV}); err != nil {
		return out, err
	}
	s.emitID(ctx, "updated", id)
	return out, nil
}

// Delete removes the record with the id, or answers a warp.NotFound.
func (s *Store[T]) Delete(ctx context.Context, id int64) error {
	q, d, err := s.ready(ctx)
	if err != nil {
		return err
	}
	if (s.t.hasBelongsToChildren(s.db) || (!s.t.soft && s.t.hasFiles())) && !s.db.inTx(ctx) {
		return s.db.Tx(ctx, func(txCtx context.Context) error {
			return s.Delete(txCtx, id)
		})
	}
	if err := s.t.checkBelongsToChildren(ctx, s.db, q, d, id, s.db.inTx(ctx)); err != nil {
		return err
	}
	var oldFileIDs []int64
	if !s.t.soft && s.t.hasFiles() {
		existing, err := s.t.readRecordFileIDs(ctx, q, d, id)
		if err != nil {
			return err
		}
		for _, fid := range existing {
			if fid > 0 {
				oldFileIDs = append(oldFileIDs, fid)
			}
		}
	}
	var res sql.Result
	if s.t.soft {
		res, err = q.ExecContext(ctx, s.t.deleteSQL(d), d.timeValue(s.db.now()), id)
	} else {
		res, err = q.ExecContext(ctx, s.t.deleteSQL(d), id)
	}
	if err != nil {
		if d != nil && d.foreignKeyViolation(err) {
			return warp.Conflict(fmt.Sprintf("This %s is still referenced by another record; delete or move that record first.", strings.ReplaceAll(s.t.singular, "_", " ")))
		}
		return unavailable(ctx, d, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return s.notFound(id)
	}
	if len(oldFileIDs) > 0 {
		if err := s.db.deleteFilesAndRemoveAfterCommit(ctx, q, d, oldFileIDs); err != nil {
			return err
		}
	}
	s.emitID(ctx, "deleted", id)
	return nil
}

type idPayload struct {
	ID int64 `json:"id"`
}

type countPayload struct {
	Count int `json:"count"`
}

func (s *Store[T]) emitID(ctx context.Context, action string, id int64) {
	if s.db != nil {
		if bus := events.For(s.db.app); bus != nil {
			_ = bus.EmitFor(ctx, s.db, s.name+"."+action, idPayload{ID: id})
		}
	}
}

func (s *Store[T]) emitCount(ctx context.Context, count int) {
	if count > 0 && s.db != nil {
		if bus := events.For(s.db.app); bus != nil {
			_ = bus.EmitFor(ctx, s.db, s.name+".changed", countPayload{Count: count})
		}
	}
}

// DeleteBy removes every record whose field, named as in JSON, equals value,
// and returns how many it removed: none is 0, not an error. value is compared
// as First compares it. On a store of data.SoftRecord it deletes as Delete
// does, marking the records deleted. Records of another store that belong to
// one of them are a warp.Conflict, as for Delete, and nothing is removed.
func (s *Store[T]) DeleteBy(ctx context.Context, field string, value any) (int, error) {
	_, d, err := s.ready(ctx)
	if err != nil {
		return 0, err
	}
	c := s.t.col(field)
	if c == nil {
		return 0, fmt.Errorf("data: %s has no field %q to delete by", s.name, field)
	}
	arg, err := s.t.lookupValue(d, c, value)
	if err != nil {
		return 0, err
	}
	return s.deleteWhere(ctx, c, " = ", arg)
}

// DeleteBefore removes every record whose time field, named as in JSON, is
// before t (a record at t itself stays), and returns how many it removed, as
// DeleteBy does. A NULL time is before nothing.
func (s *Store[T]) DeleteBefore(ctx context.Context, field string, t time.Time) (int, error) {
	_, d, err := s.ready(ctx)
	if err != nil {
		return 0, err
	}
	c := s.t.col(field)
	switch {
	case c == nil:
		return 0, fmt.Errorf("data: %s has no field %q to delete by", s.name, field)
	case c.kind != kindTime:
		return 0, fmt.Errorf("data: %s cannot delete by %q before a time, since it is not a time; name a time field.", s.name, field)
	}
	return s.deleteWhere(ctx, c, " < ", d.timeValue(t))
}

// deleteWhere deletes the records whose column c is op arg, as Delete does
// each: in a transaction, after checking that no record of another store
// belongs to one, when some store may; and by marking them on a soft store.
func (s *Store[T]) deleteWhere(ctx context.Context, c *column, op string, arg any) (int, error) {
	hasFilesToRemove := !s.t.soft && s.t.hasFiles()
	if (s.t.hasBelongsToChildren(s.db) || hasFilesToRemove) && !s.db.inTx(ctx) {
		var n int
		err := s.db.Tx(ctx, func(txCtx context.Context) error {
			var err error
			n, err = s.deleteWhere(txCtx, c, op, arg)
			return err
		})
		return n, err
	}
	q, d, err := s.ready(ctx)
	if err != nil {
		return 0, err
	}
	var stamp []any
	if s.t.soft {
		stamp = []any{d.timeValue(s.db.now())}
	}
	if !s.t.hasBelongsToChildren(s.db) && !hasFilesToRemove {
		n, err := s.deleted(ctx, d, q, s.t.deleteWhereSQL(d, c, op, 0), append(stamp, arg)...)
		if err != nil {
			return 0, err
		}
		s.emitCount(ctx, n)
		return n, nil
	}
	// Only the records checked for children, each locked by the check, are
	// deleted: one that another transaction moves into the condition after
	// the check is left as it is, with whatever belongs to it.
	ids, err := s.idsWhere(ctx, q, d, c, op, arg)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := s.t.checkBelongsToChildren(ctx, s.db, q, d, id, s.db.inTx(ctx)); err != nil {
			return 0, err
		}
	}
	var oldFileIDs []int64
	if hasFilesToRemove {
		for _, id := range ids {
			existing, err := s.t.readRecordFileIDs(ctx, q, d, id)
			if err != nil {
				return 0, err
			}
			for _, fid := range existing {
				if fid > 0 {
					oldFileIDs = append(oldFileIDs, fid)
				}
			}
		}
	}
	total := 0
	for len(ids) > 0 {
		batch := ids[:min(len(ids), deleteBatch)]
		ids = ids[len(batch):]
		args := append(slices.Clone(stamp), arg)
		for _, id := range batch {
			args = append(args, id)
		}
		n, err := s.deleted(ctx, d, q, s.t.deleteWhereSQL(d, c, op, len(batch)), args...)
		if err != nil {
			return 0, err
		}
		total += n
	}
	if len(oldFileIDs) > 0 {
		if err := s.db.deleteFilesAndRemoveAfterCommit(ctx, q, d, oldFileIDs); err != nil {
			return 0, err
		}
	}
	s.emitCount(ctx, total)
	return total, nil
}

// deleteBatch is how many ids one DELETE of deleteWhere names, under every
// engine's limit on a statement's parameters.
const deleteBatch = 500

// deleted runs a delete of deleteWhere's and returns how many rows it
// changed; a foreign key's refusal is Delete's 409.
func (s *Store[T]) deleted(ctx context.Context, d dialect, q querier, query string, args ...any) (int, error) {
	res, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		if d.foreignKeyViolation(err) {
			return 0, warp.Conflict(fmt.Sprintf("This %s is still referenced by another record; delete or move that record first.", strings.ReplaceAll(s.t.singular, "_", " ")))
		}
		return 0, unavailable(ctx, d, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

// idsWhere is the ids of the records not deleted whose column c is op arg.
func (s *Store[T]) idsWhere(ctx context.Context, q querier, d dialect, c *column, op string, arg any) ([]int64, error) {
	rows, err := q.QueryContext(ctx, s.t.idsWhereSQL(d, c, op), arg)
	if err != nil {
		return nil, unavailable(ctx, d, err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, unavailable(ctx, d, err)
	}
	return ids, nil
}
