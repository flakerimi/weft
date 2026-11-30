package data

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flakerimi/weft/internal/datahook"
)

// runMigrationStepHook calls the hook a test set with
// datahook.SetMigrationStep, if any.
func runMigrationStepHook(migName string, stepNum int) error {
	fn := datahook.MigrationStep()
	if fn == nil {
		return nil
	}
	return fn(migName, stepNum)
}

const migrationsTable = "_warp_migrations"

// Migration is one named, ordered database migration registered through
// (*DB).Migrate. It runs at most once, recorded by Name in _warp_migrations,
// before additive table sync.
type Migration struct {
	Name  string
	Steps []Step

	module string // the module whose Register listed it
}

type stepKind int

const (
	stepInvalid stepKind = iota
	stepRenameTable
	stepDropTable
	stepRenameColumn
	stepDropColumn
	stepAddForeignKey
)

// Step is one change inside a Migration.
type Step struct {
	kind  stepKind
	table string
	from  string
	to    string
}

// RenameTable renames table from to.
func RenameTable(from, to string) Step {
	return Step{kind: stepRenameTable, from: from, to: to}
}

// DropTable drops table.
func DropTable(table string) Step {
	return Step{kind: stepDropTable, table: table}
}

// RenameColumn renames column from to on table.
func RenameColumn(table, from, to string) Step {
	return Step{kind: stepRenameColumn, table: table, from: from, to: to}
}

// DropColumn drops column on table.
func DropColumn(table, column string) Step {
	return Step{kind: stepDropColumn, table: table, from: column}
}

// AddForeignKey makes column on table reference the id of the table its
// field's belongs_to names, ON DELETE RESTRICT, keeping every row: an ALTER
// TABLE on PostgreSQL and MySQL, and on SQLite, which cannot add a foreign
// key to a column, a rebuild of the table in the migration's transaction,
// with its rows, indexes and other constraints. It refuses, changing
// nothing, while a row points at no record; on a column with that foreign
// key already it does nothing.
func AddForeignKey(table, column string) Step {
	return Step{kind: stepAddForeignKey, table: table, from: column}
}

func isReservedInternalTable(name string) bool {
	return name == migrationsTable || name == filesTable
}

func isProtectedRecordCol(col string) bool {
	return col == "id" || col == "created_at" || col == "updated_at"
}

func (st Step) canonical() string {
	switch st.kind {
	case stepRenameTable:
		return "rename_table " + st.from + " " + st.to
	case stepDropTable:
		return "drop_table " + st.table
	case stepRenameColumn:
		return "rename_column " + st.table + " " + st.from + " " + st.to
	case stepDropColumn:
		return "drop_column " + st.table + " " + st.from
	case stepAddForeignKey:
		return "add_foreign_key " + st.table + " " + st.from
	}
	return "invalid"
}

func (st Step) describe() string {
	switch st.kind {
	case stepRenameTable:
		return "RenameTable " + st.from + " to " + st.to
	case stepDropTable:
		return "DropTable " + st.table
	case stepRenameColumn:
		return "RenameColumn " + st.table + "." + st.from + " to " + st.to
	case stepDropColumn:
		return "DropColumn " + st.table + "." + st.from
	case stepAddForeignKey:
		return "AddForeignKey " + st.table + "." + st.from
	}
	return "invalid"
}

func parseStepCanonical(s string) (Step, bool) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return Step{}, false
	}
	switch fields[0] {
	case "rename_table":
		if len(fields) == 3 {
			return RenameTable(fields[1], fields[2]), true
		}
	case "drop_table":
		if len(fields) == 2 {
			return DropTable(fields[1]), true
		}
	case "rename_column":
		if len(fields) == 4 {
			return RenameColumn(fields[1], fields[2], fields[3]), true
		}
	case "drop_column":
		if len(fields) == 3 {
			return DropColumn(fields[1], fields[2]), true
		}
	case "add_foreign_key":
		if len(fields) == 3 {
			return AddForeignKey(fields[1], fields[2]), true
		}
	}
	return Step{}, false
}

func stepDigest(st Step) string {
	sum := sha256.Sum256([]byte(st.canonical()))
	return hex.EncodeToString(sum[:16])
}

func stepsDigest(steps []Step) string {
	parts := make([]string, len(steps))
	for i, st := range steps {
		parts[i] = stepDigest(st)
	}
	return strings.Join(parts, ",")
}

// Migrate registers migrations to run at start, in order, before additive
// table sync. A mistake in a name or step is reported through app.Err().
func (db *DB) Migrate(migrations ...Migration) {
	if db == nil {
		return
	}
	module := db.app.Module()
	db.mu.Lock()
	started := db.started
	if db.migNames == nil {
		db.migNames = map[string]bool{}
	}
	var mistakes []string
	if started {
		mistakes = append(mistakes, "db.Migrate was called after the app started; call it in a module's Register.")
	} else {
		for idx, m := range migrations {
			num := len(db.migrations) + idx + 1
			if m.Name == "" {
				mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration #%d has no name; give each Migration a unique name, such as \"2026_01_rename_sku\".", num))
				continue
			}
			if len(m.Name) > 255 {
				mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q is longer than 255 bytes; give it a shorter name.", m.Name))
				continue
			}
			if db.migNames[m.Name] {
				mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q is listed twice; give each Migration a unique name.", m.Name))
				continue
			}
			db.migNames[m.Name] = true
			if len(m.Steps) == 0 {
				mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q has no steps; add at least one Step, such as data.RenameColumn or data.DropColumn.", m.Name))
				continue
			}
			stepOK := true
			for sIdx, st := range m.Steps {
				switch st.kind {
				case stepRenameTable:
					if isReservedInternalTable(st.from) || isReservedInternalTable(st.to) {
						target := st.from
						if !isReservedInternalTable(target) {
							target = st.to
						}
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q targets %q, which warp/data keeps its migration history in; target an app table instead.", m.Name, target))
						stepOK = false
						continue
					}
					if !tableName.MatchString(st.from) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q RenameTable from %q is not a table name; use lower-case letters, digits and _, such as %s.", m.Name, st.from, suggestTable(st.from)))
						stepOK = false
					}
					if !tableName.MatchString(st.to) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q RenameTable to %q is not a table name; use lower-case letters, digits and _, such as %s.", m.Name, st.to, suggestTable(st.to)))
						stepOK = false
					}
					if tableName.MatchString(st.from) && tableName.MatchString(st.to) && st.from == st.to {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q RenameTable(%q, %q) names the same table twice; give two different table names.", m.Name, st.from, st.to))
						stepOK = false
					}
				case stepDropTable:
					if isReservedInternalTable(st.table) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q targets %q, which warp/data keeps its migration history in; target an app table instead.", m.Name, st.table))
						stepOK = false
						continue
					}
					if !tableName.MatchString(st.table) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q DropTable %q is not a table name; use lower-case letters, digits and _, such as %s.", m.Name, st.table, suggestTable(st.table)))
						stepOK = false
					}
				case stepRenameColumn:
					if isReservedInternalTable(st.table) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q targets %q, which warp/data keeps its migration history in; target an app table instead.", m.Name, st.table))
						stepOK = false
						continue
					}
					if !tableName.MatchString(st.table) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q RenameColumn table %q is not a table name; use lower-case letters, digits and _, such as %s.", m.Name, st.table, suggestTable(st.table)))
						stepOK = false
					}
					if !tableName.MatchString(st.from) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q RenameColumn from %q is not a column name; use lower-case letters, digits and _, such as %s.", m.Name, st.from, suggestTable(st.from)))
						stepOK = false
					}
					if !tableName.MatchString(st.to) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q RenameColumn to %q is not a column name; use lower-case letters, digits and _, such as %s.", m.Name, st.to, suggestTable(st.to)))
						stepOK = false
					}
					if tableName.MatchString(st.from) && tableName.MatchString(st.to) {
						if st.from == st.to {
							mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q RenameColumn(%q, %q, %q) names the same column twice; give two different column names.", m.Name, st.table, st.from, st.to))
							stepOK = false
						} else if isProtectedRecordCol(st.from) {
							mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q RenameColumn targets %q on %s, which data.Record keeps; target one of the model's own columns.", m.Name, st.from, st.table))
							stepOK = false
						} else if isProtectedRecordCol(st.to) {
							mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q RenameColumn targets %q on %s, which data.Record keeps; target one of the model's own columns.", m.Name, st.to, st.table))
							stepOK = false
						}
					}
				case stepDropColumn:
					if isReservedInternalTable(st.table) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q targets %q, which warp/data keeps its migration history in; target an app table instead.", m.Name, st.table))
						stepOK = false
						continue
					}
					if !tableName.MatchString(st.table) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q DropColumn table %q is not a table name; use lower-case letters, digits and _, such as %s.", m.Name, st.table, suggestTable(st.table)))
						stepOK = false
					}
					if !tableName.MatchString(st.from) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q DropColumn column %q is not a column name; use lower-case letters, digits and _, such as %s.", m.Name, st.from, suggestTable(st.from)))
						stepOK = false
					} else if isProtectedRecordCol(st.from) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q DropColumn targets %q on %s, which data.Record keeps; target one of the model's own columns.", m.Name, st.from, st.table))
						stepOK = false
					}
				case stepAddForeignKey:
					if isReservedInternalTable(st.table) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q targets %q, which warp/data keeps its migration history in; target an app table instead.", m.Name, st.table))
						stepOK = false
						continue
					}
					if !tableName.MatchString(st.table) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q AddForeignKey table %q is not a table name; use lower-case letters, digits and _, such as %s.", m.Name, st.table, suggestTable(st.table)))
						stepOK = false
					}
					if !tableName.MatchString(st.from) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q AddForeignKey column %q is not a column name; use lower-case letters, digits and _, such as %s.", m.Name, st.from, suggestTable(st.from)))
						stepOK = false
					} else if isProtectedRecordCol(st.from) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q AddForeignKey targets %q on %s, which data.Record keeps; target one of the model's own columns.", m.Name, st.from, st.table))
						stepOK = false
					}
				default:
					mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q step #%d is an empty data.Step; build each step with data.RenameTable, data.DropTable, data.RenameColumn, data.DropColumn or data.AddForeignKey.", m.Name, sIdx+1))
					stepOK = false
				}
			}
			if stepOK {
				db.migrations = append(db.migrations, Migration{Name: m.Name, Steps: slices.Clone(m.Steps), module: module})
				db.seeModule(module)
			}
		}
	}
	db.mu.Unlock()
	for _, msg := range mistakes {
		db.app.Mistake("%s", msg)
	}
}

// checkPendingMigrationStoreClashes checks whether any pending migration's net
// effect drops or renames away a table or column that a registered store still
// keeps (including deleted_at on a SoftRecord). Applied migrations are history
// and are not checked, so a model may later reuse an old table or column name.
// Within one migration, a column that is dropped and then renamed into from
// another column (a swap: DropColumn(t, "name") followed by
// RenameColumn(t, "full_name", "name")) ends with "name" present, so it is not
// a clash.
func checkPendingMigrationStoreClashes(tables []*table, pending []Migration, firstStepStart int) error {
	tablesByName := make(map[string]*table, len(tables))
	for _, t := range tables {
		tablesByName[t.name] = t
	}
	for mIdx, m := range pending {
		restoredTable := map[string]bool{}
		restoredCol := map[string]bool{}
		for i, st := range m.Steps {
			switch st.kind {
			case stepRenameTable, stepDropTable:
				src := st.from
				if st.kind == stepDropTable {
					src = st.table
				}
				for j := i + 1; j < len(m.Steps); j++ {
					if m.Steps[j].kind == stepRenameTable && m.Steps[j].to == src {
						restoredTable[src] = true
						break
					}
				}
			case stepRenameColumn, stepDropColumn:
				for j := i + 1; j < len(m.Steps); j++ {
					if m.Steps[j].kind == stepRenameColumn && m.Steps[j].table == st.table && m.Steps[j].to == st.from {
						restoredCol[st.table+"."+st.from] = true
						break
					}
				}
			}
		}
		startStep := 0
		if mIdx == 0 && firstStepStart > 0 {
			startStep = firstStepStart
		}
		for sIdx := startStep; sIdx < len(m.Steps); sIdx++ {
			st := m.Steps[sIdx]
			switch st.kind {
			case stepRenameTable:
				if t := tablesByName[st.from]; t != nil && !restoredTable[st.from] {
					return fmt.Errorf("db.Migrate: migration %q renames table %s, which the %s store (%s) still keeps; register the store as %s, or remove the RenameTable.", m.Name, st.from, t.name, t.model, st.to)
				}
			case stepDropTable:
				if t := tablesByName[st.table]; t != nil && !restoredTable[st.table] {
					return fmt.Errorf("db.Migrate: migration %q drops table %s, which the %s store (%s) still keeps; remove the store, or remove the DropTable.", m.Name, st.table, t.name, t.model)
				}
			case stepRenameColumn:
				if t := tablesByName[st.table]; t != nil && !restoredCol[st.table+"."+st.from] {
					if c := t.col(st.from); c != nil {
						fieldLabel := c.field
						if t.soft && st.from == "deleted_at" {
							fieldLabel = t.model + ".deleted_at"
						}
						return fmt.Errorf("db.Migrate: migration %q renames %s.%s, which %s of the %s store still keeps; rename the field to json:%q, or remove the RenameColumn.", m.Name, st.table, st.from, fieldLabel, t.name, st.to)
					}
				}
			case stepDropColumn:
				if t := tablesByName[st.table]; t != nil && !restoredCol[st.table+"."+st.from] {
					if c := t.col(st.from); c != nil {
						fieldLabel := c.field
						if t.soft && st.from == "deleted_at" {
							fieldLabel = t.model + ".deleted_at"
						}
						return fmt.Errorf("db.Migrate: migration %q drops %s.%s, which %s of the %s store still keeps; remove the field, or remove the DropColumn.", m.Name, st.table, st.from, fieldLabel, t.name)
					}
				}
			}
		}
	}
	return nil
}

func (st Step) sql(d dialect) string {
	switch st.kind {
	case stepRenameTable:
		return d.renameTableSQL(st.from, st.to)
	case stepDropTable:
		return "DROP TABLE " + d.quote(st.table)
	case stepRenameColumn:
		return "ALTER TABLE " + d.quote(st.table) + " RENAME COLUMN " + d.quote(st.from) + " TO " + d.quote(st.to)
	case stepDropColumn:
		return "ALTER TABLE " + d.quote(st.table) + " DROP COLUMN " + d.quote(st.from)
	}
	return ""
}

func migrationsTableCreateSQL(d dialect) string {
	timeCol := &column{name: "applied_at", kind: kindTime}
	textCol := &column{name: "digest", kind: kindText}
	boolCol := &column{name: "baseline", kind: kindBool}
	return "CREATE TABLE IF NOT EXISTS " + d.quote(migrationsTable) + " (" +
		d.quote("seq") + " INTEGER NOT NULL, " +
		d.quote("name") + " VARCHAR(255) PRIMARY KEY, " +
		d.quote("applied_at") + " " + d.columnType(timeCol) + " NOT NULL, " +
		d.quote("steps_done") + " INTEGER NOT NULL DEFAULT 0, " +
		d.quote("steps_total") + " INTEGER NOT NULL DEFAULT 0, " +
		d.quote("digest") + " " + d.columnType(textCol) + " NOT NULL, " +
		d.quote("in_flight") + " " + d.columnType(textCol) + " NOT NULL, " +
		d.quote("baseline") + " " + d.columnType(boolCol) + " NOT NULL DEFAULT " + d.zero(boolCol) +
		")" + d.tableOptions()
}

type recordedMigration struct {
	seq        int
	name       string
	stepsDone  int
	stepsTotal int
	digest     string
	inFlight   string
	baseline   bool
}

func (r recordedMigration) complete() bool {
	return r.baseline || (r.stepsTotal > 0 && r.stepsDone == r.stepsTotal)
}

func readAppliedMigrations(ctx context.Context, q querier, d dialect) (rowsOut []recordedMigration, exists bool, err error) {
	cols, err := d.columns(ctx, q, migrationsTable)
	if err != nil || len(cols) == 0 {
		return nil, false, err
	}
	_, hasStepsDone := cols["steps_done"]
	_, hasStepsTotal := cols["steps_total"]
	_, hasDigest := cols["digest"]
	_, hasInFlight := cols["in_flight"]
	_, hasBaseline := cols["baseline"]
	sel := d.quote("seq") + ", " + d.quote("name")
	if hasStepsDone {
		sel += ", " + d.quote("steps_done")
	}
	if hasStepsTotal {
		sel += ", " + d.quote("steps_total")
	}
	if hasDigest {
		sel += ", " + d.quote("digest")
	}
	if hasInFlight {
		sel += ", " + d.quote("in_flight")
	}
	if hasBaseline {
		sel += ", " + d.quote("baseline")
	}
	qStr := "SELECT " + sel + " FROM " + d.quote(migrationsTable) + " ORDER BY " + d.quote("seq") + " ASC, " + d.quote("name") + " ASC"
	rows, err := q.QueryContext(ctx, qStr)
	if err != nil {
		return nil, true, err
	}
	defer rows.Close()
	for rows.Next() {
		var r recordedMigration
		var dest []any
		dest = append(dest, &r.seq, &r.name)
		if hasStepsDone {
			dest = append(dest, &r.stepsDone)
		}
		if hasStepsTotal {
			dest = append(dest, &r.stepsTotal)
		}
		if hasDigest {
			dest = append(dest, &r.digest)
		}
		if hasInFlight {
			dest = append(dest, &r.inFlight)
		}
		if hasBaseline {
			dest = append(dest, &r.baseline)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, true, err
		}
		if !hasStepsTotal && r.stepsDone > 0 {
			r.stepsTotal = r.stepsDone
		}
		rowsOut = append(rowsOut, r)
	}
	return rowsOut, true, rows.Err()
}

// isFreshDatabaseForBaseline reports whether the database has no _warp_migrations
// table, no table that any registered store keeps, and no table that any
// registered migration step names.
func isFreshDatabaseForBaseline(ctx context.Context, q querier, d dialect, tables []*table, migrations []Migration) (bool, error) {
	checked := map[string]bool{}
	checkTable := func(name string) (bool, error) {
		if name == "" || checked[name] {
			return false, nil
		}
		checked[name] = true
		cols, err := d.columns(ctx, q, name)
		if err != nil {
			return false, err
		}
		return len(cols) > 0, nil
	}
	for _, t := range tables {
		if exists, err := checkTable(t.name); err != nil || exists {
			return false, err
		}
		for _, rel := range t.manyToMany {
			jt, _, _ := joinTableInfo(t.name, rel.target)
			if exists, err := checkTable(jt); err != nil || exists {
				return false, err
			}
		}
	}
	for _, m := range migrations {
		for _, st := range m.Steps {
			for _, tbl := range []string{st.table, st.from, st.to} {
				if exists, err := checkTable(tbl); err != nil || exists {
					return false, err
				}
			}
		}
	}
	return true, nil
}

// reconcileMySQLInFlight inspects any recorded row with a stored in_flight step
// (or an empty 0-step row) before validateMigrationHistory runs. If the stored
// in-flight step took effect in the schema, its digest and steps_done increment
// are persisted and in_flight is cleared; if it did not take effect, in_flight
// is cleared (and a 0-step row is deleted); if the schema is ambiguous, an
// error is returned immediately.
func reconcileMySQLInFlight(ctx context.Context, pool *sql.DB, d dialect, recorded []recordedMigration, raw func(error) error) ([]recordedMigration, error) {
	updateSQL := "UPDATE " + d.quote(migrationsTable) + " SET " + d.quote("steps_done") + " = ?, " + d.quote("digest") + " = ?, " + d.quote("in_flight") + " = '' WHERE " + d.quote("name") + " = ?"
	clearSQL := "UPDATE " + d.quote(migrationsTable) + " SET " + d.quote("in_flight") + " = '' WHERE " + d.quote("name") + " = ?"
	deleteSQL := "DELETE FROM " + d.quote(migrationsTable) + " WHERE " + d.quote("name") + " = ?"

	var out []recordedMigration
	for _, rec := range recorded {
		if !rec.complete() && rec.inFlight != "" {
			st, ok := parseStepCanonical(rec.inFlight)
			if !ok {
				return nil, fmt.Errorf("migration %q has an unreadable in_flight step %q in _warp_migrations; check _warp_migrations by hand before starting again.", rec.name, rec.inFlight)
			}
			alreadyDone, err := inspectStepStateOnMySQL(ctx, pool, d, rec.name, rec.stepsDone+1, st)
			if err != nil {
				return nil, err
			}
			if alreadyDone {
				rec.stepsDone++
				sd := stepDigest(st)
				if rec.digest == "" {
					rec.digest = sd
				} else {
					rec.digest = rec.digest + "," + sd
				}
				rec.inFlight = ""
				if _, err := pool.ExecContext(ctx, updateSQL, rec.stepsDone, rec.digest, rec.name); err != nil {
					return nil, raw(err)
				}
				out = append(out, rec)
				continue
			}
			rec.inFlight = ""
			if rec.stepsDone == 0 {
				if _, err := pool.ExecContext(ctx, deleteSQL, rec.name); err != nil {
					return nil, raw(err)
				}
				continue
			}
			if _, err := pool.ExecContext(ctx, clearSQL, rec.name); err != nil {
				return nil, raw(err)
			}
			out = append(out, rec)
			continue
		}
		if !rec.complete() && rec.stepsDone == 0 {
			if _, err := pool.ExecContext(ctx, deleteSQL, rec.name); err != nil {
				return nil, raw(err)
			}
			continue
		}
		out = append(out, rec)
	}
	return out, nil
}

func stepsCountPhrase(n int) string {
	if n == 1 {
		return "1 step"
	}
	return fmt.Sprintf("%d steps", n)
}

func stepsRanPhrase(n int) string {
	if n == 1 {
		return "step 1 ran and is recorded"
	}
	return fmt.Sprintf("steps 1..%d ran and are recorded", n)
}

// outOfOrder is the refusal of migration listed, which comes before ran in
// the app's list, though ran ran first on the database.
func outOfOrder(listed, ran Migration) error {
	return fmt.Errorf("migration %q (module %s) is listed before %q (module %s), which ran first on this database; every module's migrations run as one list, in the order app/modules.go lists the modules, so keep that order: add a new migration after the last that ran, in its module or one listed later.",
		listed.Name, listed.module, ran.Name, ran.module)
}

// migrationModule is the module whose db.Migrate a new migration for table t
// goes in, so that it comes after every migration the app lists: t's own
// module, unless the last migration listed is in a module after it.
func migrationModule(t *table, migrations []Migration, order []string) string {
	if len(migrations) == 0 {
		return t.module
	}
	last := migrations[len(migrations)-1].module
	if slices.Index(order, last) > slices.Index(order, t.module) {
		return last
	}
	return t.module
}

// validateMigrationHistory checks recorded _warp_migrations rows against the
// app's registered migrations list. Complete rows (steps_done == steps_total or
// baseline) are distinguished from in-progress rows before any digest
// comparison.
func validateMigrationHistory(recorded []recordedMigration, migrations []Migration) (startIdx int, resumeStepsDone int, err error) {
	regByName := make(map[string]int, len(migrations))
	for i, m := range migrations {
		regByName[m.Name] = i
	}
	for _, rec := range recorded {
		if _, ok := regByName[rec.name]; !ok {
			return 0, 0, fmt.Errorf("Migration %q ran on this database but is not in the app; keep it in db.Migrate.", rec.name)
		}
	}
	for i, rec := range recorded {
		idx := regByName[rec.name]
		if idx != i {
			for j := i + 1; j < len(recorded); j++ {
				if regByName[recorded[j].name] < idx {
					return 0, 0, outOfOrder(migrations[regByName[recorded[j].name]], migrations[idx])
				}
			}
			if i < len(migrations) {
				return 0, 0, outOfOrder(migrations[i], migrations[idx])
			}
			return 0, 0, fmt.Errorf("Migration %q ran on this database but is not in the app; keep it in db.Migrate.", rec.name)
		}
		m := migrations[i]
		fullDigest := stepsDigest(m.Steps)
		if rec.complete() {
			if rec.stepsTotal > 0 && len(m.Steps) != rec.stepsTotal {
				return 0, 0, fmt.Errorf("migration %q ran with %s on this database; add a new migration for the new step instead of changing it.", rec.name, stepsCountPhrase(rec.stepsTotal))
			}
			if rec.digest != "" && rec.digest != fullDigest {
				return 0, 0, fmt.Errorf("migration %q ran on this database with other steps; keep its steps as they ran, and put the change in a new migration.", rec.name)
			}
			continue
		}
		// In-progress MySQL migration (rec.stepsDone < rec.stepsTotal): verify only the completed prefix 1..rec.stepsDone.
		if rec.stepsDone > len(m.Steps) {
			return 0, 0, fmt.Errorf("migration %q ran on this database with other steps; keep its steps as they ran, and put the change in a new migration.", rec.name)
		}
		doneDigest := stepsDigest(m.Steps[:rec.stepsDone])
		if rec.digest != "" && rec.digest != doneDigest {
			return 0, 0, fmt.Errorf("migration %q ran on this database with other steps; keep its steps as they ran, and put the change in a new migration.", rec.name)
		}
		if i != len(recorded)-1 {
			return 0, 0, fmt.Errorf("migration %q is incomplete (%d of %s) before %q on this database; finish %q in db.Migrate before running a later migration.", rec.name, rec.stepsDone, stepsCountPhrase(rec.stepsTotal), recorded[i+1].name, rec.name)
		}
		return i, rec.stepsDone, nil
	}
	return len(recorded), 0, nil
}

// inspectStepStateOnMySQL checks whether step st (1-based stepNum of migration
// migName) has already taken effect in the live schema, has not run yet, or is
// in an ambiguous schema state where Warp must refuse rather than guess.
func inspectStepStateOnMySQL(ctx context.Context, q querier, d dialect, migName string, stepNum int, st Step) (alreadyDone bool, err error) {
	switch st.kind {
	case stepRenameTable:
		fromCols, err := d.columns(ctx, q, st.from)
		if err != nil {
			return false, err
		}
		toCols, err := d.columns(ctx, q, st.to)
		if err != nil {
			return false, err
		}
		hasFrom, hasTo := len(fromCols) > 0, len(toCols) > 0
		if !hasFrom && hasTo {
			return true, nil
		}
		if hasFrom && !hasTo {
			return false, nil
		}
		stateDesc := fmt.Sprintf("neither %s nor %s exists", st.from, st.to)
		if hasFrom && hasTo {
			stateDesc = fmt.Sprintf("both %s and %s exist", st.from, st.to)
		}
		return false, fmt.Errorf("migration %q stopped at step %d (RenameTable %s to %s) and %s; check the tables by hand before starting again.",
			migName, stepNum, st.from, st.to, stateDesc)
	case stepDropTable:
		cols, err := d.columns(ctx, q, st.table)
		if err != nil {
			return false, err
		}
		return len(cols) == 0, nil
	case stepRenameColumn:
		cols, err := d.columns(ctx, q, st.table)
		if err != nil {
			return false, err
		}
		_, hasFrom := cols[st.from]
		_, hasTo := cols[st.to]
		if !hasFrom && hasTo {
			return true, nil
		}
		if hasFrom && !hasTo {
			return false, nil
		}
		stateDesc := fmt.Sprintf("neither %s nor %s exists on %s", st.from, st.to, st.table)
		if hasFrom && hasTo {
			stateDesc = fmt.Sprintf("both %s and %s exist on %s", st.from, st.to, st.table)
		}
		return false, fmt.Errorf("migration %q stopped at step %d (RenameColumn %s.%s to %s) and %s; check the columns by hand before starting again.",
			migName, stepNum, st.table, st.from, st.to, stateDesc)
	case stepDropColumn:
		cols, err := d.columns(ctx, q, st.table)
		if err != nil {
			return false, err
		}
		_, hasFrom := cols[st.from]
		return len(cols) > 0 && !hasFrom, nil
	case stepAddForeignKey:
		fks, err := d.foreignKeys(ctx, q, st.table)
		if err != nil {
			return false, err
		}
		return len(fks[st.from]) > 0, nil
	}
	return false, nil
}

// belongsToTarget is the table that the field a store keeps on column of
// table belongs to, or "" when no store's field there is a belongs_to.
func belongsToTarget(tables []*table, table, column string) string {
	for _, t := range tables {
		if t.name != table {
			continue
		}
		if c := t.col(column); c != nil {
			return c.belongsTo
		}
	}
	return ""
}

// idsPhrase is "id 4", "ids 4 and 5", or, past five, the first five.
func idsPhrase(ids []int64, total int) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	switch {
	case len(parts) == 1 && total == 1:
		return "id " + parts[0]
	case total > len(parts):
		return "the first ids " + strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
	}
	return "ids " + strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// foreignKeyRefusal checks what step st, an AddForeignKey of column
// st.from on st.table to target, needs of the rows and keys in q: why it
// cannot run (the rest of the sentence after "because"), "" when it can;
// done is true when the column has that foreign key already.
func foreignKeyRefusal(ctx context.Context, q querier, d dialect, st Step, target string) (reason string, done bool, err error) {
	fks, err := d.foreignKeys(ctx, q, st.table)
	if err != nil {
		return "", false, err
	}
	for _, fk := range fks[st.from] {
		if fk.target == target && fk.column == "id" && (fk.onDelete == "RESTRICT" || fk.onDelete == "NO ACTION") {
			return "", true, nil
		}
	}
	if colFKs := fks[st.from]; len(colFKs) > 0 {
		fk := colFKs[0]
		return fmt.Sprintf("column %s.%s has a foreign key already, as REFERENCES %s (%s) ON DELETE %s; drop that foreign key by hand, or remove the step", st.table, st.from, fk.target, fk.column, fk.onDelete), false, nil
	}
	where := " WHERE " + d.quote(st.from) + " IS NOT NULL AND " + d.quote(st.from) + " NOT IN (SELECT " + d.quote("id") + " FROM " + d.quote(target) + ")"
	var n int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM "+d.quote(st.table)+where).Scan(&n); err != nil {
		return "", false, err
	}
	if n == 0 {
		return "", false, nil
	}
	rows, err := q.QueryContext(ctx, "SELECT "+d.quote("id")+" FROM "+d.quote(st.table)+where+" ORDER BY "+d.quote("id")+" LIMIT 5")
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return "", false, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return "", false, err
	}
	rowsWord, them := "rows", "them"
	if n == 1 {
		rowsWord, them = "row", "it"
	}
	return fmt.Sprintf("table %s has %d %s whose %s has no record in %s (%s); point %s at a record in %s or delete %s, and start again", st.table, n, rowsWord, st.from, target, idsPhrase(ids, n), them, target, them), false, nil
}

// rebuildRefusal is why the rebuild addForeignKey makes of table cannot
// run (the rest of the sentence after "because"), or "": what reads the
// table and would break it.
func rebuildRefusal(ctx context.Context, q querier, d dialect, table string) (string, error) {
	blockers, err := d.rebuildBlockers(ctx, q, table)
	if err != nil || len(blockers) == 0 {
		return "", err
	}
	list, them := blockers[0], "it"
	if n := len(blockers); n > 1 {
		list, them = strings.Join(blockers[:n-1], ", ")+" and "+blockers[n-1], "them"
	}
	return fmt.Sprintf("table %s is read by %s, which SQLite's rebuild of the table would break; drop %s before this migration, and make %s again after it", table, list, them, them), nil
}

// stepRefused is a step that cannot run, and says why in a sentence of its own.
type stepRefused struct{ msg string }

func (e stepRefused) Error() string { return e.msg }

// runStep runs step st, number sIdx of migration m, in q.
func runStep(ctx context.Context, q querier, d dialect, tables []*table, m Migration, sIdx int, st Step) error {
	if st.kind != stepAddForeignKey {
		_, err := q.ExecContext(ctx, st.sql(d))
		return err
	}
	target := belongsToTarget(tables, st.table, st.from)
	if target == "" {
		return stepRefused{fmt.Sprintf("migration %q cannot run step %d (%s) because no store's field on %s.%s is tagged belongs_to; tag the field data:\"belongs_to=<table>\", or remove the step.", m.Name, sIdx+1, st.describe(), st.table, st.from)}
	}
	reason, done, err := foreignKeyRefusal(ctx, q, d, st, target)
	if err != nil {
		return err
	}
	if reason == "" && !done {
		reason, err = rebuildRefusal(ctx, q, d, st.table)
		if err != nil {
			return err
		}
	}
	if reason != "" {
		return stepRefused{fmt.Sprintf("migration %q cannot run step %d (%s) because %s.", m.Name, sIdx+1, st.describe(), reason)}
	}
	if done {
		return nil
	}
	return d.addForeignKey(ctx, q, st.table, st.from, target)
}

// pendingAddForeignKey reports whether a migration not recorded as complete
// in recorded has an AddForeignKey step.
func pendingAddForeignKey(recorded []recordedMigration, migrations []Migration) bool {
	complete := map[string]bool{}
	for _, r := range recorded {
		if r.complete() {
			complete[r.name] = true
		}
	}
	for _, m := range migrations {
		if complete[m.Name] {
			continue
		}
		for _, st := range m.Steps {
			if st.kind == stepAddForeignKey {
				return true
			}
		}
	}
	return false
}

// preflightPendingMigrations checks every pending step in order against an
// in-memory projection of the live database schema before any DDL runs.
func preflightPendingMigrations(ctx context.Context, q querier, d dialect, tables []*table, pending []Migration, firstStepStart int, isMySQL bool, raw func(error) error) error {
	proj := make(map[string]map[string]bool)
	loadTable := func(name string) (map[string]bool, error) {
		if cols, ok := proj[name]; ok {
			return cols, nil
		}
		dbCols, err := d.columns(ctx, q, name)
		if err != nil {
			return nil, raw(err)
		}
		if len(dbCols) == 0 {
			proj[name] = nil
			return nil, nil
		}
		m := make(map[string]bool, len(dbCols))
		for colName := range dbCols {
			m[colName] = true
		}
		proj[name] = m
		return m, nil
	}
	failStep := func(mIdx int, m Migration, sIdx int, st Step, reason string) error {
		if isMySQL && mIdx == 0 && firstStepStart > 0 {
			return fmt.Errorf("migration %q stopped after step %d of %d on MySQL (step %d: %s); %s, so fix step %d in db.Migrate and start again.",
				m.Name, firstStepStart, len(m.Steps), sIdx+1, reason, stepsRanPhrase(firstStepStart), sIdx+1)
		}
		return fmt.Errorf("migration %q cannot run step %d (%s) because %s; fix the migration in db.Migrate, or the database if it was changed by hand, and start again.",
			m.Name, sIdx+1, st.describe(), reason)
	}
	// The tables an earlier pending step renames, drops or changes, whose rows
	// the live database does not show as the step will find them.
	touched := map[string]bool{}
	for mIdx, m := range pending {
		startStep := 0
		if mIdx == 0 && firstStepStart > 0 {
			startStep = firstStepStart
		}
		for sIdx := startStep; sIdx < len(m.Steps); sIdx++ {
			st := m.Steps[sIdx]
			switch st.kind {
			case stepRenameTable:
				fromCols, err := loadTable(st.from)
				if err != nil {
					return err
				}
				toCols, err := loadTable(st.to)
				if err != nil {
					return err
				}
				if fromCols == nil && toCols != nil {
					return failStep(mIdx, m, sIdx, st, fmt.Sprintf("table %s does not exist and table %s already exists", st.from, st.to))
				}
				if fromCols == nil {
					return failStep(mIdx, m, sIdx, st, fmt.Sprintf("table %s does not exist", st.from))
				}
				if toCols != nil {
					return failStep(mIdx, m, sIdx, st, fmt.Sprintf("table %s already exists", st.to))
				}
				proj[st.to] = fromCols
				proj[st.from] = nil
				touched[st.from], touched[st.to] = true, true
			case stepDropTable:
				cols, err := loadTable(st.table)
				if err != nil {
					return err
				}
				if cols == nil {
					return failStep(mIdx, m, sIdx, st, fmt.Sprintf("table %s does not exist", st.table))
				}
				proj[st.table] = nil
				touched[st.table] = true
			case stepRenameColumn:
				cols, err := loadTable(st.table)
				if err != nil {
					return err
				}
				if cols == nil {
					return failStep(mIdx, m, sIdx, st, fmt.Sprintf("table %s does not exist", st.table))
				}
				if !cols[st.from] && cols[st.to] {
					return failStep(mIdx, m, sIdx, st, fmt.Sprintf("column %s.%s does not exist and column %s.%s already exists", st.table, st.from, st.table, st.to))
				}
				if !cols[st.from] {
					return failStep(mIdx, m, sIdx, st, fmt.Sprintf("column %s.%s does not exist", st.table, st.from))
				}
				if cols[st.to] {
					return failStep(mIdx, m, sIdx, st, fmt.Sprintf("column %s.%s already exists", st.table, st.to))
				}
				delete(cols, st.from)
				cols[st.to] = true
				touched[st.table] = true
			case stepDropColumn:
				cols, err := loadTable(st.table)
				if err != nil {
					return err
				}
				if cols == nil {
					return failStep(mIdx, m, sIdx, st, fmt.Sprintf("table %s does not exist", st.table))
				}
				if !cols[st.from] {
					return failStep(mIdx, m, sIdx, st, fmt.Sprintf("column %s.%s does not exist", st.table, st.from))
				}
				delete(cols, st.from)
				touched[st.table] = true
			case stepAddForeignKey:
				cols, err := loadTable(st.table)
				if err != nil {
					return err
				}
				if cols == nil {
					return failStep(mIdx, m, sIdx, st, fmt.Sprintf("table %s does not exist", st.table))
				}
				if !cols[st.from] {
					return failStep(mIdx, m, sIdx, st, fmt.Sprintf("column %s.%s does not exist", st.table, st.from))
				}
				target := belongsToTarget(tables, st.table, st.from)
				if target == "" {
					return fmt.Errorf("migration %q cannot run step %d (%s) because no store's field on %s.%s is tagged belongs_to; tag the field data:\"belongs_to=<table>\", or remove the step.", m.Name, sIdx+1, st.describe(), st.table, st.from)
				}
				targetCols, err := loadTable(target)
				if err != nil {
					return err
				}
				if targetCols == nil {
					return fmt.Errorf("migration %q cannot run step %d (%s) because table %s, which %s.%s belongs to, does not exist yet; start once without the step and with the field not tagged belongs_to, so the store makes %s, then put both back.", m.Name, sIdx+1, st.describe(), target, st.table, st.from, target)
				}
				if touched[st.table] || touched[target] {
					continue // checked when the step runs, on the rows as the earlier steps leave them
				}
				reason, done, err := foreignKeyRefusal(ctx, q, d, st, target)
				if err != nil {
					return raw(err)
				}
				if reason == "" && !done {
					if reason, err = rebuildRefusal(ctx, q, d, st.table); err != nil {
						return raw(err)
					}
				}
				if reason != "" {
					return fmt.Errorf("migration %q cannot run step %d (%s) because %s.", m.Name, sIdx+1, st.describe(), reason)
				}
			}
		}
	}
	return nil
}

func runExplicitMigrations(ctx context.Context, pool *sql.DB, d dialect, tables []*table, migrations []Migration, now time.Time, url string) error {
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

	if !d.ddlInTransaction() {
		unlock, err := d.migrateLock(ctx, pool, nil)
		if err != nil {
			return raw(err)
		}
		defer unlock()

		recorded, exists, err := readAppliedMigrations(ctx, pool, d)
		if err != nil {
			return raw(err)
		}
		if len(migrations) == 0 && !exists {
			return nil
		}
		if !exists && len(migrations) > 0 {
			fresh, err := isFreshDatabaseForBaseline(ctx, pool, d, tables, migrations)
			if err != nil {
				return raw(err)
			}
			if fresh {
				if err := d.probeWrite(ctx, pool); err != nil {
					return raw(err)
				}
				if _, err := pool.ExecContext(ctx, migrationsTableCreateSQL(d)); err != nil {
					return raw(err)
				}
				insertSQL := "INSERT INTO " + d.quote(migrationsTable) + " (" + d.quote("seq") + ", " + d.quote("name") + ", " + d.quote("applied_at") + ", " + d.quote("steps_done") + ", " + d.quote("steps_total") + ", " + d.quote("digest") + ", " + d.quote("in_flight") + ", " + d.quote("baseline") + ") VALUES (?, ?, ?, ?, ?, ?, ?, ?)"
				for i, m := range migrations {
					if _, err := pool.ExecContext(ctx, insertSQL, i+1, m.Name, d.timeValue(now), len(m.Steps), len(m.Steps), stepsDigest(m.Steps), "", true); err != nil {
						return raw(err)
					}
				}
				return nil
			}
		}

		if exists {
			recorded, err = reconcileMySQLInFlight(ctx, pool, d, recorded, raw)
			if err != nil {
				return err
			}
		}

		startIdx, resumeStepsDone, err := validateMigrationHistory(recorded, migrations)
		if err != nil {
			return err
		}
		if startIdx == len(migrations) {
			return nil
		}
		if err := checkPendingMigrationStoreClashes(tables, migrations[startIdx:], resumeStepsDone); err != nil {
			return err
		}
		if err := preflightPendingMigrations(ctx, pool, d, tables, migrations[startIdx:], resumeStepsDone, true, raw); err != nil {
			return err
		}

		if err := d.probeWrite(ctx, pool); err != nil {
			return raw(err)
		}
		if _, err := pool.ExecContext(ctx, migrationsTableCreateSQL(d)); err != nil {
			return raw(err)
		}
		insertSQL := "INSERT INTO " + d.quote(migrationsTable) + " (" + d.quote("seq") + ", " + d.quote("name") + ", " + d.quote("applied_at") + ", " + d.quote("steps_done") + ", " + d.quote("steps_total") + ", " + d.quote("digest") + ", " + d.quote("in_flight") + ", " + d.quote("baseline") + ") VALUES (?, ?, ?, ?, ?, ?, ?, ?)"
		setInFlightSQL := "UPDATE " + d.quote(migrationsTable) + " SET " + d.quote("in_flight") + " = ?, " + d.quote("steps_total") + " = ? WHERE " + d.quote("name") + " = ?"
		clearInFlightSQL := "UPDATE " + d.quote(migrationsTable) + " SET " + d.quote("in_flight") + " = '' WHERE " + d.quote("name") + " = ?"
		deleteRowSQL := "DELETE FROM " + d.quote(migrationsTable) + " WHERE " + d.quote("name") + " = ?"
		updateStepSQL := "UPDATE " + d.quote(migrationsTable) + " SET " + d.quote("steps_done") + " = ?, " + d.quote("steps_total") + " = ?, " + d.quote("digest") + " = ?, " + d.quote("in_flight") + " = '' WHERE " + d.quote("name") + " = ?"

		for i := startIdx; i < len(migrations); i++ {
			m := migrations[i]
			stepStart := 0
			rowExists := false
			if i == startIdx && resumeStepsDone > 0 {
				stepStart = resumeStepsDone
				rowExists = true
			}
			if rowExists && stepStart == len(m.Steps) {
				dig := stepsDigest(m.Steps)
				if _, err := pool.ExecContext(ctx, updateStepSQL, len(m.Steps), len(m.Steps), dig, m.Name); err != nil {
					return raw(err)
				}
				continue
			}
			for sIdx := stepStart; sIdx < len(m.Steps); sIdx++ {
				st := m.Steps[sIdx]
				if !rowExists {
					if _, err := pool.ExecContext(ctx, insertSQL, i+1, m.Name, d.timeValue(now), 0, len(m.Steps), "", st.canonical(), false); err != nil {
						return raw(err)
					}
					rowExists = true
				} else {
					if _, err := pool.ExecContext(ctx, setInFlightSQL, st.canonical(), len(m.Steps), m.Name); err != nil {
						return raw(err)
					}
				}
				if err := runStep(ctx, pool, d, tables, m, sIdx, st); err != nil {
					var refused stepRefused
					if errors.As(err, &refused) {
						if sIdx > 0 {
							if _, clearErr := pool.ExecContext(ctx, clearInFlightSQL, m.Name); clearErr != nil {
								return errors.Join(err, raw(clearErr))
							}
						} else if _, delErr := pool.ExecContext(ctx, deleteRowSQL, m.Name); delErr != nil {
							return errors.Join(err, raw(delErr))
						}
						return err
					}
					if sIdx > 0 {
						_, clearErr := pool.ExecContext(ctx, clearInFlightSQL, m.Name)
						errOut := fmt.Errorf("migration %q stopped after step %d of %d on MySQL (step %d: %v); %s, so fix step %d in db.Migrate and start again.",
							m.Name, sIdx, len(m.Steps), sIdx+1, err, stepsRanPhrase(sIdx), sIdx+1)
						if clearErr != nil {
							return errors.Join(errOut, raw(clearErr))
						}
						return errOut
					}
					_, delErr := pool.ExecContext(ctx, deleteRowSQL, m.Name)
					errOut := fmt.Errorf("migration %q failed (%v); fix the migration in db.Migrate, or the database if it was changed by hand, and start again.", m.Name, err)
					if delErr != nil {
						return errors.Join(errOut, raw(delErr))
					}
					return errOut
				}
				if err := runMigrationStepHook(m.Name, sIdx+1); err != nil {
					return err
				}
				doneCount := sIdx + 1
				dig := stepsDigest(m.Steps[:doneCount])
				if _, err := pool.ExecContext(ctx, updateStepSQL, doneCount, len(m.Steps), dig, m.Name); err != nil {
					return raw(err)
				}
			}
		}
		return nil
	}

	// SQLite and PostgreSQL: every pending migration in one transaction. On
	// SQLite an AddForeignKey rebuilds its table, which it can do only with the
	// connection's foreign keys off (dropping the old table would otherwise
	// delete the rows of every table pointing at it with ON DELETE CASCADE),
	// and a connection turns them off only outside a transaction. So whether
	// one is pending is read first, unlocked, and read again inside the
	// locked transaction: when the two disagree, it starts again the other way.
	keysOff := false
	if !d.altersConstraints() && slices.ContainsFunc(migrations, func(m Migration) bool {
		return slices.ContainsFunc(m.Steps, func(st Step) bool { return st.kind == stepAddForeignKey })
	}) {
		recorded, _, err := readAppliedMigrations(ctx, pool, d)
		if err != nil {
			return raw(err)
		}
		keysOff = pendingAddForeignKey(recorded, migrations)
	}
	for try := 0; ; try++ {
		again, err := runMigrationsInTx(ctx, pool, d, tables, migrations, now, raw, keysOff)
		if !again || try > 0 {
			return err
		}
		keysOff = !keysOff
	}
}

// runMigrationsInTx runs the pending migrations on SQLite or PostgreSQL in
// one transaction, holding the migration lock, on a connection whose foreign
// keys are off when keysOff; again is true when what is pending needs the
// other setting, and nothing was changed.
func runMigrationsInTx(ctx context.Context, pool *sql.DB, d dialect, tables []*table, migrations []Migration, now time.Time, raw func(error) error, keysOff bool) (again bool, err error) {
	conn, err := pool.Conn(ctx)
	if err != nil {
		return false, raw(err)
	}
	defer conn.Close()
	if keysOff {
		if err := d.setForeignKeys(ctx, conn, false); err != nil {
			return false, raw(err)
		}
		// Runs after the transaction ends. A connection whose foreign keys
		// cannot be turned on again never goes back to the pool.
		defer func() {
			if err := d.setForeignKeys(context.WithoutCancel(ctx), conn, true); err != nil {
				_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			}
		}()
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return false, raw(err)
	}
	defer tx.Rollback()
	if err := d.probeWrite(ctx, tx); err != nil {
		return false, raw(err)
	}
	unlock, err := d.migrateLock(ctx, pool, tx)
	if err != nil {
		return false, raw(err)
	}
	defer unlock()

	recorded, exists, err := readAppliedMigrations(ctx, tx, d)
	if err != nil {
		return false, raw(err)
	}
	if len(migrations) == 0 && !exists {
		return false, nil
	}
	insertSQL := "INSERT INTO " + d.quote(migrationsTable) + " (" + d.quote("seq") + ", " + d.quote("name") + ", " + d.quote("applied_at") + ", " + d.quote("steps_done") + ", " + d.quote("steps_total") + ", " + d.quote("digest") + ", " + d.quote("in_flight") + ", " + d.quote("baseline") + ") VALUES (" + d.placeholder(1) + ", " + d.placeholder(2) + ", " + d.placeholder(3) + ", " + d.placeholder(4) + ", " + d.placeholder(5) + ", " + d.placeholder(6) + ", " + d.placeholder(7) + ", " + d.placeholder(8) + ")"
	if !exists && len(migrations) > 0 {
		fresh, err := isFreshDatabaseForBaseline(ctx, tx, d, tables, migrations)
		if err != nil {
			return false, raw(err)
		}
		if fresh {
			if _, err := tx.ExecContext(ctx, migrationsTableCreateSQL(d)); err != nil {
				return false, raw(err)
			}
			for i, m := range migrations {
				if _, err := tx.ExecContext(ctx, insertSQL, i+1, m.Name, d.timeValue(now), len(m.Steps), len(m.Steps), stepsDigest(m.Steps), "", true); err != nil {
					return false, raw(err)
				}
			}
			if err := tx.Commit(); err != nil {
				return false, raw(err)
			}
			return false, nil
		}
	}

	startIdx, resumeStepsDone, err := validateMigrationHistory(recorded, migrations)
	if err != nil {
		return false, err
	}
	if startIdx == len(migrations) {
		return false, nil
	}
	if !d.altersConstraints() && pendingAddForeignKey(recorded, migrations) != keysOff {
		return true, nil
	}
	if err := checkPendingMigrationStoreClashes(tables, migrations[startIdx:], resumeStepsDone); err != nil {
		return false, err
	}
	if err := preflightPendingMigrations(ctx, tx, d, tables, migrations[startIdx:], resumeStepsDone, false, raw); err != nil {
		return false, err
	}

	if _, err := tx.ExecContext(ctx, migrationsTableCreateSQL(d)); err != nil {
		return false, raw(err)
	}
	for i := startIdx; i < len(migrations); i++ {
		m := migrations[i]
		for sIdx, st := range m.Steps {
			if err := runStep(ctx, tx, d, tables, m, sIdx, st); err != nil {
				var refused stepRefused
				if errors.As(err, &refused) {
					return false, err
				}
				return false, fmt.Errorf("migration %q failed (%v); fix the migration in db.Migrate, or the database if it was changed by hand, and start again.", m.Name, err)
			}
		}
		if _, err := tx.ExecContext(ctx, insertSQL, i+1, m.Name, d.timeValue(now), len(m.Steps), len(m.Steps), stepsDigest(m.Steps), "", false); err != nil {
			return false, raw(err)
		}
	}
	if keysOff {
		// With the keys off nothing checked them: every one is checked now.
		broken, err := d.brokenForeignKey(ctx, tx)
		if err != nil {
			return false, raw(err)
		}
		if broken != "" {
			return false, fmt.Errorf("the pending migrations would leave %s; fix the migrations in db.Migrate, or those rows, and start again.", broken)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, raw(err)
	}
	return false, nil
}
