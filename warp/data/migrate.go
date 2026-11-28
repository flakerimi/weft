package data

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	migHookMu sync.Mutex
	migHook   func(migName string, stepNum int) error
)

// SetMigrationStepHook registers a test callback invoked on MySQL after step
// stepNum (1-based) of migration migName commits its DDL and before steps_done
// is updated in _warp_migrations. Pass nil to clear.
func SetMigrationStepHook(fn func(migName string, stepNum int) error) {
	migHookMu.Lock()
	defer migHookMu.Unlock()
	migHook = fn
}

func runMigrationStepHook(migName string, stepNum int) error {
	migHookMu.Lock()
	fn := migHook
	migHookMu.Unlock()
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
}

type stepKind int

const (
	stepInvalid stepKind = iota
	stepRenameTable
	stepDropTable
	stepRenameColumn
	stepDropColumn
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
	}
	return "invalid"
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
					if st.from == migrationsTable || st.to == migrationsTable {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q targets %q, which warp/data keeps its migration history in; target an app table instead.", m.Name, migrationsTable))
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
					if st.table == migrationsTable {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q targets %q, which warp/data keeps its migration history in; target an app table instead.", m.Name, migrationsTable))
						stepOK = false
						continue
					}
					if !tableName.MatchString(st.table) {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q DropTable %q is not a table name; use lower-case letters, digits and _, such as %s.", m.Name, st.table, suggestTable(st.table)))
						stepOK = false
					}
				case stepRenameColumn:
					if st.table == migrationsTable {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q targets %q, which warp/data keeps its migration history in; target an app table instead.", m.Name, migrationsTable))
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
					if st.table == migrationsTable {
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q targets %q, which warp/data keeps its migration history in; target an app table instead.", m.Name, migrationsTable))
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
				default:
					mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q step #%d is an empty data.Step; build each step with data.RenameTable, data.DropTable, data.RenameColumn or data.DropColumn.", m.Name, sIdx+1))
					stepOK = false
				}
			}
			if stepOK {
				db.migrations = append(db.migrations, Migration{Name: m.Name, Steps: slices.Clone(m.Steps)})
			}
		}
	}
	db.mu.Unlock()
	for _, msg := range mistakes {
		db.app.Mistake("%s", msg)
	}
	if !started {
		db.validateMigrationStoreClashes()
	}
}

// validateMigrationStoreClashes checks whether any registered migration's final
// effect drops or renames away a table or column that a registered store still
// keeps (including deleted_at on a SoftRecord), reporting each clash once via
// db.app.Mistake. Note: within one migration, a column that is dropped and then
// renamed into from another column (a swap: DropColumn(t, "name") followed by
// RenameColumn(t, "full_name", "name")) ends with "name" present, so it is not
// a clash.
func (db *DB) validateMigrationStoreClashes() {
	db.mu.Lock()
	if db.migClashReported == nil {
		db.migClashReported = map[string]bool{}
	}
	tablesByName := make(map[string]*table, len(db.tables))
	for _, t := range db.tables {
		tablesByName[t.name] = t
	}
	var mistakes []string
	for _, m := range db.migrations {
		// Track which columns and tables are restored by a subsequent rename in the same migration (e.g. a swap).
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
		for sIdx, st := range m.Steps {
			key := fmt.Sprintf("%s#%d", m.Name, sIdx)
			switch st.kind {
			case stepRenameTable:
				if t := tablesByName[st.from]; t != nil && !restoredTable[st.from] {
					if !db.migClashReported[key] {
						db.migClashReported[key] = true
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q renames table %s, which the %s store (%s) still keeps; register the store as %s, or remove the RenameTable.", m.Name, st.from, t.name, t.model, st.to))
					}
				}
			case stepDropTable:
				if t := tablesByName[st.table]; t != nil && !restoredTable[st.table] {
					if !db.migClashReported[key] {
						db.migClashReported[key] = true
						mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q drops table %s, which the %s store (%s) still keeps; remove the store, or remove the DropTable.", m.Name, st.table, t.name, t.model))
					}
				}
			case stepRenameColumn:
				if t := tablesByName[st.table]; t != nil && !restoredCol[st.table+"."+st.from] {
					if c := t.col(st.from); c != nil {
						if !db.migClashReported[key] {
							db.migClashReported[key] = true
							fieldLabel := c.field
							if t.soft && st.from == "deleted_at" {
								fieldLabel = t.model + ".deleted_at"
							}
							mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q renames %s.%s, which %s of the %s store still keeps; rename the field to json:%q, or remove the RenameColumn.", m.Name, st.table, st.from, fieldLabel, t.name, st.to))
						}
					}
				}
			case stepDropColumn:
				if t := tablesByName[st.table]; t != nil && !restoredCol[st.table+"."+st.from] {
					if c := t.col(st.from); c != nil {
						if !db.migClashReported[key] {
							db.migClashReported[key] = true
							fieldLabel := c.field
							if t.soft && st.from == "deleted_at" {
								fieldLabel = t.model + ".deleted_at"
							}
							mistakes = append(mistakes, fmt.Sprintf("db.Migrate: migration %q drops %s.%s, which %s of the %s store still keeps; remove the field, or remove the DropColumn.", m.Name, st.table, st.from, fieldLabel, t.name))
						}
					}
				}
			}
		}
	}
	db.mu.Unlock()
	for _, msg := range mistakes {
		db.app.Mistake("%s", msg)
	}
}

func (st Step) sql(d dialect) string {
	_, isMy := d.(mysql)
	switch st.kind {
	case stepRenameTable:
		if isMy {
			return "RENAME TABLE " + d.quote(st.from) + " TO " + d.quote(st.to)
		}
		return "ALTER TABLE " + d.quote(st.from) + " RENAME TO " + d.quote(st.to)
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
		d.quote("digest") + " " + d.columnType(textCol) + " NOT NULL, " +
		d.quote("baseline") + " " + d.columnType(boolCol) + " NOT NULL DEFAULT " + d.zero(boolCol) +
		")" + d.tableOptions()
}

type recordedMigration struct {
	seq       int
	name      string
	stepsDone int
	digest    string
	baseline  bool
}

func readAppliedMigrations(ctx context.Context, q querier, d dialect) (rowsOut []recordedMigration, exists bool, err error) {
	cols, err := d.columns(ctx, q, migrationsTable)
	if err != nil || len(cols) == 0 {
		return nil, false, err
	}
	_, hasStepsDone := cols["steps_done"]
	_, hasDigest := cols["digest"]
	_, hasBaseline := cols["baseline"]
	sel := d.quote("seq") + ", " + d.quote("name")
	if hasStepsDone {
		sel += ", " + d.quote("steps_done")
	}
	if hasDigest {
		sel += ", " + d.quote("digest")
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
		if hasDigest {
			dest = append(dest, &r.digest)
		}
		if hasBaseline {
			dest = append(dest, &r.baseline)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, true, err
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

// validateMigrationHistory checks recorded _warp_migrations rows against the
// app's registered migrations list. It returns the index of the first migration
// in migrations that is not yet completely applied (and for MySQL, whether that
// migration is partially applied with stepsDone > 0).
func validateMigrationHistory(recorded []recordedMigration, migrations []Migration) (startIdx int, resumeStepsDone int, err error) {
	regByName := make(map[string]int, len(migrations))
	for i, m := range migrations {
		regByName[m.Name] = i
	}
	// First check if any recorded migration is missing from the app.
	for _, rec := range recorded {
		if _, ok := regByName[rec.name]; !ok {
			return 0, 0, fmt.Errorf("Migration %q ran on this database but is not in the app; keep it in db.Migrate.", rec.name)
		}
	}
	// Next check if the recorded migrations appear in the same relative order at the start of migrations.
	for i, rec := range recorded {
		idx := regByName[rec.name]
		if idx != i {
			for j := i + 1; j < len(recorded); j++ {
				if regByName[recorded[j].name] < idx {
					return 0, 0, fmt.Errorf("migration %q ran before %q on this database; keep db.Migrate in the order they ran.", rec.name, recorded[j].name)
				}
			}
			if i < len(migrations) {
				return 0, 0, fmt.Errorf("migration %q ran before %q on this database; keep db.Migrate in the order they ran.", rec.name, migrations[i].Name)
			}
			return 0, 0, fmt.Errorf("Migration %q ran on this database but is not in the app; keep it in db.Migrate.", rec.name)
		}
		m := migrations[i]
		// If this migration is still in progress on MySQL (0 <= rec.stepsDone < len(m.Steps) and !rec.baseline and rec.digest != fullDigest):
		fullDigest := stepsDigest(m.Steps)
		if !rec.baseline && rec.stepsDone < len(m.Steps) && rec.digest != fullDigest {
			if rec.stepsDone > len(m.Steps) {
				return 0, 0, fmt.Errorf("migration %q ran on this database with other steps; keep its steps as they ran, and put the change in a new migration.", rec.name)
			}
			doneDigest := stepsDigest(m.Steps[:rec.stepsDone])
			if rec.digest != "" && rec.digest != doneDigest {
				return 0, 0, fmt.Errorf("migration %q ran on this database with other steps; keep its steps as they ran, and put the change in a new migration.", rec.name)
			}
			if i != len(recorded)-1 {
				return 0, 0, fmt.Errorf("migration %q ran on this database with other steps; keep its steps as they ran, and put the change in a new migration.", rec.name)
			}
			return i, rec.stepsDone, nil
		}
		if !rec.baseline && rec.stepsDone < len(m.Steps) && rec.digest == fullDigest && i == len(recorded)-1 {
			return i, rec.stepsDone, nil
		}
		// Completely applied migration: verify its digest matches fullDigest.
		if rec.digest != "" && rec.digest != fullDigest {
			return 0, 0, fmt.Errorf("migration %q ran on this database with other steps; keep its steps as they ran, and put the change in a new migration.", rec.name)
		}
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
	}
	return false, nil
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

	_, isMy := d.(mysql)
	if isMy {
		// Acquire the session lock first so concurrent startups serialize before reading history!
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
				insertSQL := "INSERT INTO " + d.quote(migrationsTable) + " (" + d.quote("seq") + ", " + d.quote("name") + ", " + d.quote("applied_at") + ", " + d.quote("steps_done") + ", " + d.quote("digest") + ", " + d.quote("baseline") + ") VALUES (?, ?, ?, ?, ?, ?)"
				for i, m := range migrations {
					if _, err := pool.ExecContext(ctx, insertSQL, i+1, m.Name, d.timeValue(now), len(m.Steps), stepsDigest(m.Steps), true); err != nil {
						return raw(err)
					}
				}
				return nil
			}
		}

		startIdx, resumeStepsDone, err := validateMigrationHistory(recorded, migrations)
		if err != nil {
			return err
		}
		if startIdx == len(migrations) {
			return nil
		}

		if err := d.probeWrite(ctx, pool); err != nil {
			return raw(err)
		}
		if _, err := pool.ExecContext(ctx, migrationsTableCreateSQL(d)); err != nil {
			return raw(err)
		}
		insertSQL := "INSERT INTO " + d.quote(migrationsTable) + " (" + d.quote("seq") + ", " + d.quote("name") + ", " + d.quote("applied_at") + ", " + d.quote("steps_done") + ", " + d.quote("digest") + ", " + d.quote("baseline") + ") VALUES (?, ?, ?, ?, ?, ?)"
		updateStepSQL := "UPDATE " + d.quote(migrationsTable) + " SET " + d.quote("steps_done") + " = ?, " + d.quote("digest") + " = ? WHERE " + d.quote("name") + " = ?"

		for i := startIdx; i < len(migrations); i++ {
			m := migrations[i]
			stepStart := 0
			if i == startIdx && resumeStepsDone > 0 {
				stepStart = resumeStepsDone
			} else if i == startIdx && len(recorded) > startIdx {
				// Row was inserted with steps_done = 0 before a failure on step 1.
				stepStart = 0
			} else {
				if _, err := pool.ExecContext(ctx, insertSQL, i+1, m.Name, d.timeValue(now), 0, "", false); err != nil {
					return raw(err)
				}
			}
			for sIdx := stepStart; sIdx < len(m.Steps); sIdx++ {
				st := m.Steps[sIdx]
				if i == startIdx && sIdx == stepStart && len(recorded) > startIdx {
					alreadyDone, err := inspectStepStateOnMySQL(ctx, pool, d, m.Name, sIdx+1, st)
					if err != nil {
						return err
					}
					if alreadyDone {
						doneCount := sIdx + 1
						dig := stepsDigest(m.Steps[:doneCount])
						if _, err := pool.ExecContext(ctx, updateStepSQL, doneCount, dig, m.Name); err != nil {
							return raw(err)
						}
						continue
					}
				}
				if _, err := pool.ExecContext(ctx, st.sql(d)); err != nil {
					if sIdx > 0 {
						return fmt.Errorf("migration %q stopped after step %d of %d on MySQL; steps 1..%d ran and are recorded, so fix step %d in db.Migrate and start again.",
							m.Name, sIdx, len(m.Steps), sIdx, sIdx+1)
					}
					return fmt.Errorf("migration %q failed (%v); fix the migration in db.Migrate, or the database if it was changed by hand, and start again.", m.Name, err)
				}
				if err := runMigrationStepHook(m.Name, sIdx+1); err != nil {
					return err
				}
				doneCount := sIdx + 1
				dig := stepsDigest(m.Steps[:doneCount])
				if _, err := pool.ExecContext(ctx, updateStepSQL, doneCount, dig, m.Name); err != nil {
					return raw(err)
				}
			}
		}
		return nil
	}

	// SQLite and PostgreSQL: acquire the transaction and migration lock FIRST, then read and validate history inside the locked transaction!
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return raw(err)
	}
	defer tx.Rollback()
	if err := d.probeWrite(ctx, tx); err != nil {
		return raw(err)
	}
	unlock, err := d.migrateLock(ctx, pool, tx)
	if err != nil {
		return raw(err)
	}
	defer unlock()

	recorded, exists, err := readAppliedMigrations(ctx, tx, d)
	if err != nil {
		return raw(err)
	}
	if len(migrations) == 0 && !exists {
		return nil
	}
	insertSQL := "INSERT INTO " + d.quote(migrationsTable) + " (" + d.quote("seq") + ", " + d.quote("name") + ", " + d.quote("applied_at") + ", " + d.quote("steps_done") + ", " + d.quote("digest") + ", " + d.quote("baseline") + ") VALUES (" + d.placeholder(1) + ", " + d.placeholder(2) + ", " + d.placeholder(3) + ", " + d.placeholder(4) + ", " + d.placeholder(5) + ", " + d.placeholder(6) + ")"
	if !exists && len(migrations) > 0 {
		fresh, err := isFreshDatabaseForBaseline(ctx, tx, d, tables, migrations)
		if err != nil {
			return raw(err)
		}
		if fresh {
			if _, err := tx.ExecContext(ctx, migrationsTableCreateSQL(d)); err != nil {
				return raw(err)
			}
			for i, m := range migrations {
				if _, err := tx.ExecContext(ctx, insertSQL, i+1, m.Name, d.timeValue(now), len(m.Steps), stepsDigest(m.Steps), true); err != nil {
					return raw(err)
				}
			}
			if err := tx.Commit(); err != nil {
				return raw(err)
			}
			return nil
		}
	}

	startIdx, _, err := validateMigrationHistory(recorded, migrations)
	if err != nil {
		return err
	}
	if startIdx == len(migrations) {
		return nil
	}

	if _, err := tx.ExecContext(ctx, migrationsTableCreateSQL(d)); err != nil {
		return raw(err)
	}
	for i := startIdx; i < len(migrations); i++ {
		m := migrations[i]
		for _, st := range m.Steps {
			if _, err := tx.ExecContext(ctx, st.sql(d)); err != nil {
				return fmt.Errorf("migration %q failed (%v); fix the migration in db.Migrate, or the database if it was changed by hand, and start again.", m.Name, err)
			}
		}
		if _, err := tx.ExecContext(ctx, insertSQL, i+1, m.Name, d.timeValue(now), len(m.Steps), stepsDigest(m.Steps), false); err != nil {
			return raw(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return raw(err)
	}
	return nil
}
