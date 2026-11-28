package data

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"
)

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
		mistakes = append(mistakes, "data.Migrate was called after the app started; call it in a module's Register.")
	} else {
		for idx, m := range migrations {
			num := len(db.migrations) + idx + 1
			if m.Name == "" {
				mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration #%d has no name; give each Migration a unique name, such as \"2026_01_rename_sku\".", num))
				continue
			}
			if db.migNames[m.Name] {
				mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q is listed twice; give each Migration a unique name.", m.Name))
				continue
			}
			db.migNames[m.Name] = true
			if len(m.Steps) == 0 {
				mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q has no steps; add at least one Step, such as data.RenameColumn or data.DropColumn.", m.Name))
				continue
			}
			stepOK := true
			for sIdx, st := range m.Steps {
				switch st.kind {
				case stepRenameTable:
					if st.from == migrationsTable || st.to == migrationsTable {
						mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q targets %q, which warp/data keeps its migration history in; target an app table instead.", m.Name, migrationsTable))
						stepOK = false
						continue
					}
					if !tableName.MatchString(st.from) {
						mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q RenameTable from %q is not a table name; use lower-case letters, digits and _, such as %s.", m.Name, st.from, suggestTable(st.from)))
						stepOK = false
					}
					if !tableName.MatchString(st.to) {
						mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q RenameTable to %q is not a table name; use lower-case letters, digits and _, such as %s.", m.Name, st.to, suggestTable(st.to)))
						stepOK = false
					}
					if tableName.MatchString(st.from) && tableName.MatchString(st.to) && st.from == st.to {
						mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q RenameTable(%q, %q) names the same table twice; give two different table names.", m.Name, st.from, st.to))
						stepOK = false
					}
				case stepDropTable:
					if st.table == migrationsTable {
						mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q targets %q, which warp/data keeps its migration history in; target an app table instead.", m.Name, migrationsTable))
						stepOK = false
						continue
					}
					if !tableName.MatchString(st.table) {
						mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q DropTable %q is not a table name; use lower-case letters, digits and _, such as %s.", m.Name, st.table, suggestTable(st.table)))
						stepOK = false
					}
				case stepRenameColumn:
					if st.table == migrationsTable {
						mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q targets %q, which warp/data keeps its migration history in; target an app table instead.", m.Name, migrationsTable))
						stepOK = false
						continue
					}
					if !tableName.MatchString(st.table) {
						mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q RenameColumn table %q is not a table name; use lower-case letters, digits and _, such as %s.", m.Name, st.table, suggestTable(st.table)))
						stepOK = false
					}
					if !tableName.MatchString(st.from) {
						mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q RenameColumn from %q is not a column name; use lower-case letters, digits and _, such as %s.", m.Name, st.from, suggestTable(st.from)))
						stepOK = false
					}
					if !tableName.MatchString(st.to) {
						mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q RenameColumn to %q is not a column name; use lower-case letters, digits and _, such as %s.", m.Name, st.to, suggestTable(st.to)))
						stepOK = false
					}
					if tableName.MatchString(st.from) && tableName.MatchString(st.to) {
						if st.from == st.to {
							mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q RenameColumn(%q, %q, %q) names the same column twice; give two different column names.", m.Name, st.table, st.from, st.to))
							stepOK = false
						} else if isProtectedRecordCol(st.from) {
							mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q RenameColumn targets %q on %s, which data.Record keeps; target one of the model's own columns.", m.Name, st.from, st.table))
							stepOK = false
						} else if isProtectedRecordCol(st.to) {
							mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q RenameColumn targets %q on %s, which data.Record keeps; target one of the model's own columns.", m.Name, st.to, st.table))
							stepOK = false
						}
					}
				case stepDropColumn:
					if st.table == migrationsTable {
						mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q targets %q, which warp/data keeps its migration history in; target an app table instead.", m.Name, migrationsTable))
						stepOK = false
						continue
					}
					if !tableName.MatchString(st.table) {
						mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q DropColumn table %q is not a table name; use lower-case letters, digits and _, such as %s.", m.Name, st.table, suggestTable(st.table)))
						stepOK = false
					}
					if !tableName.MatchString(st.from) {
						mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q DropColumn column %q is not a column name; use lower-case letters, digits and _, such as %s.", m.Name, st.from, suggestTable(st.from)))
						stepOK = false
					} else if isProtectedRecordCol(st.from) {
						mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q DropColumn targets %q on %s, which data.Record keeps; target one of the model's own columns.", m.Name, st.from, st.table))
						stepOK = false
					}
				default:
					mistakes = append(mistakes, fmt.Sprintf("data.Migrate: migration %q step #%d is an empty data.Step; build each step with data.RenameTable, data.DropTable, data.RenameColumn or data.DropColumn.", m.Name, sIdx+1))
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
	return "CREATE TABLE IF NOT EXISTS " + d.quote(migrationsTable) + " (" +
		d.quote("seq") + " INTEGER NOT NULL, " +
		d.quote("name") + " VARCHAR(255) PRIMARY KEY, " +
		d.quote("applied_at") + " " + d.columnType(timeCol) + " NOT NULL" +
		")" + d.tableOptions()
}

func readAppliedMigrations(ctx context.Context, q querier, d dialect) (names []string, exists bool, err error) {
	cols, err := d.columns(ctx, q, migrationsTable)
	if err != nil || len(cols) == 0 {
		return nil, false, err
	}
	qStr := "SELECT " + d.quote("name") + " FROM " + d.quote(migrationsTable) + " ORDER BY " + d.quote("seq") + " ASC, " + d.quote("name") + " ASC"
	rows, err := q.QueryContext(ctx, qStr)
	if err != nil {
		return nil, true, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, true, err
		}
		names = append(names, name)
	}
	return names, true, rows.Err()
}

func runExplicitMigrations(ctx context.Context, pool *sql.DB, d dialect, migrations []Migration, now time.Time, url string) error {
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

	applied, exists, err := readAppliedMigrations(ctx, pool, d)
	if err != nil {
		return raw(err)
	}
	if len(migrations) == 0 && !exists {
		return nil
	}

	// Verify every recorded migration in _warp_migrations is present in migrations in the same prefix order.
	regByName := make(map[string]int, len(migrations))
	for i, m := range migrations {
		regByName[m.Name] = i
	}
	for i, name := range applied {
		idx, ok := regByName[name]
		if !ok || idx != i {
			return fmt.Errorf("Migration %q ran on this database but is not in the app; keep it in db.Migrate.", name)
		}
	}
	if len(applied) == len(migrations) {
		return nil
	}

	_, isMy := d.(mysql)
	if isMy {
		unlock, err := d.migrateLock(ctx, pool, nil)
		if err != nil {
			return raw(err)
		}
		defer unlock()
		if err := d.probeWrite(ctx, pool); err != nil {
			return raw(err)
		}
		if _, err := pool.ExecContext(ctx, migrationsTableCreateSQL(d)); err != nil {
			return raw(err)
		}
		insertSQL := "INSERT INTO " + d.quote(migrationsTable) + " (" + d.quote("seq") + ", " + d.quote("name") + ", " + d.quote("applied_at") + ") VALUES (?, ?, ?)"
		for i := len(applied); i < len(migrations); i++ {
			m := migrations[i]
			for _, st := range m.Steps {
				if _, err := pool.ExecContext(ctx, st.sql(d)); err != nil {
					return fmt.Errorf("migration %q failed (%v); fix the migration in db.Migrate and start again.", m.Name, err)
				}
			}
			if _, err := pool.ExecContext(ctx, insertSQL, i+1, m.Name, d.timeValue(now)); err != nil {
				return raw(err)
			}
		}
		return nil
	}

	// SQLite and PostgreSQL support transactional DDL: run each unapplied migration atomically in its own transaction.
	for i := len(applied); i < len(migrations); i++ {
		m := migrations[i]
		tx, err := pool.BeginTx(ctx, nil)
		if err != nil {
			return raw(err)
		}
		if err := d.probeWrite(ctx, tx); err != nil {
			tx.Rollback()
			return raw(err)
		}
		unlock, err := d.migrateLock(ctx, pool, tx)
		if err != nil {
			tx.Rollback()
			return raw(err)
		}
		if _, err := tx.ExecContext(ctx, migrationsTableCreateSQL(d)); err != nil {
			unlock()
			tx.Rollback()
			return raw(err)
		}
		for _, st := range m.Steps {
			if _, err := tx.ExecContext(ctx, st.sql(d)); err != nil {
				unlock()
				tx.Rollback()
				return fmt.Errorf("migration %q failed (%v); fix the migration in db.Migrate and start again.", m.Name, err)
			}
		}
		insertSQL := "INSERT INTO " + d.quote(migrationsTable) + " (" + d.quote("seq") + ", " + d.quote("name") + ", " + d.quote("applied_at") + ") VALUES (" + d.placeholder(1) + ", " + d.placeholder(2) + ", " + d.placeholder(3) + ")"
		if _, err := tx.ExecContext(ctx, insertSQL, i+1, m.Name, d.timeValue(now)); err != nil {
			unlock()
			tx.Rollback()
			return raw(err)
		}
		if err := tx.Commit(); err != nil {
			unlock()
			return raw(err)
		}
		unlock()
	}
	return nil
}
