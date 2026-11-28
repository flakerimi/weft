package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
)

// Difference is one place where the live database and the app's models
// disagree.
type Difference struct {
	Table    string `json:"table"`
	Item     string `json:"item"`     // "table", column name, index name, or migration name
	Database string `json:"database"` // what the database has ("missing", "TEXT NOT NULL", ...)
	Model    string `json:"model"`    // what the model expects ("table", "REAL NOT NULL", "not in model", ...)
}

// Diff compares the live database with the registered stores and migrations,
// changing nothing in the database.
func (db *DB) Diff(ctx context.Context) ([]Difference, error) {
	if db == nil {
		return nil, errors.New("data.Module() is not registered; add it to app/modules.go.")
	}
	if err := db.app.Err(); err != nil {
		return nil, err
	}
	db.mu.Lock()
	tables := slices.Clone(db.tables)
	migrations := slices.Clone(db.migrations)
	openConn, openDialect := db.sql, db.dialect
	db.mu.Unlock()

	if err := checkStartupRelations(tables); err != nil {
		return nil, err
	}
	tables = orderTablesForMigration(tables)

	// If the database is already open (e.g. Diff called in a test after Start), use its pool directly.
	if openConn != nil && openDialect != nil {
		return diffDatabase(ctx, openConn, openDialect, tables, migrations)
	}

	cfg := db.app.Config()
	driver, url := cfg.Get("DB_DRIVER"), cfg.Get("DB_URL")
	var d dialect
	sqlDriver := driver
	switch driver {
	case "":
		return nil, errors.New("DB_DRIVER is not set; add DB_DRIVER=sqlite and DB_URL=file:data/app.db to .env.")
	case "sqlite":
		d = sqlite{}
		if !slices.Contains(sql.Drivers(), "sqlite") {
			return nil, errors.New(`no database driver is named "sqlite"; import one in main.go, such as _ "modernc.org/sqlite".`)
		}
	case "postgres":
		d = postgres{}
		switch {
		case slices.Contains(sql.Drivers(), "pgx"):
			sqlDriver = "pgx"
		case slices.Contains(sql.Drivers(), "postgres"):
			sqlDriver = "postgres"
		default:
			return nil, errors.New(`no database driver is named "postgres"; import one in main.go, such as _ "github.com/jackc/pgx/v5/stdlib".`)
		}
	case "mysql":
		d = mysql{}
		if !slices.Contains(sql.Drivers(), "mysql") {
			return nil, errors.New(`no database driver is named "mysql"; import one in main.go, such as _ "github.com/go-sql-driver/mysql".`)
		}
	default:
		return nil, fmt.Errorf("DB_DRIVER is %q, and Warp speaks sqlite, postgres and mysql; set DB_DRIVER to one of those in .env.", driver)
	}
	if url == "" {
		return nil, errors.New("DB_URL is not set; add DB_URL=file:data/app.db to .env.")
	}
	safeURL := redactURL(url)
	cannot := func(err error) error {
		return fmt.Errorf("the database at %s cannot be opened (%v); check DB_URL in .env.", safeURL, err)
	}
	if driver == "sqlite" {
		if path, query, _ := strings.Cut(url, "?"); path == "file:" && !strings.Contains("&"+query+"&", "&mode=memory&") {
			return nil, errors.New("DB_URL is file: with no file name, which SQLite opens as a temporary database lost when the app stops; name a file, as file:data/app.db, or write :memory: for a database in memory.")
		}
	}
	dsn, file, memory, _, err := d.dsn(url)
	if err != nil {
		return nil, err
	}
	// For SQLite, if the database file does not exist yet, report all tables and
	// migrations as missing without creating the file or directory.
	if file != "" {
		if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) {
			return diffMissingDatabase(tables, migrations), nil
		}
	}
	conn, err := sql.Open(sqlDriver, dsn)
	if err != nil {
		return nil, cannot(err)
	}
	defer conn.Close()
	if memory {
		conn.SetMaxOpenConns(1)
	}
	if err := ping(ctx, conn, d); err != nil {
		if d.busy(err) {
			return nil, fmt.Errorf("the database at %s is locked by another process; stop that process, or wait and start again.", safeURL)
		}
		return nil, cannot(err)
	}
	return diffDatabase(ctx, conn, d, tables, migrations)
}

func diffMissingDatabase(tables []*table, migrations []Migration) []Difference {
	var diffs []Difference
	for _, m := range migrations {
		diffs = append(diffs, Difference{
			Table:    migrationsTable,
			Item:     m.Name,
			Database: "missing",
			Model:    "migration",
		})
	}
	for _, t := range tables {
		diffs = append(diffs, Difference{
			Table:    t.name,
			Item:     "table",
			Database: "missing",
			Model:    "table",
		})
	}
	seenJoin := map[string]bool{}
	for _, t := range tables {
		for _, rel := range t.manyToMany {
			jt, _, _ := joinTableInfo(t.name, rel.target)
			if !seenJoin[jt] {
				seenJoin[jt] = true
				diffs = append(diffs, Difference{
					Table:    jt,
					Item:     "table",
					Database: "missing",
					Model:    "table",
				})
			}
		}
	}
	return diffs
}

func formatColSpec(typ string, notNull bool) string {
	if notNull {
		return typ + " NOT NULL"
	}
	return typ
}

func diffDatabase(ctx context.Context, q querier, d dialect, tables []*table, migrations []Migration) ([]Difference, error) {
	var diffs []Difference
	_, isMy := d.(mysql)

	// 1. Compare explicit migrations in _warp_migrations.
	applied, exists, err := readAppliedMigrations(ctx, q, d)
	if err != nil {
		return nil, err
	}
	if len(migrations) > 0 || exists {
		appliedByName := make(map[string]recordedMigration, len(applied))
		for _, rec := range applied {
			appliedByName[rec.name] = rec
		}
		regSet := make(map[string]bool, len(migrations))
		for _, m := range migrations {
			regSet[m.Name] = true
			rec, ok := appliedByName[m.Name]
			if !ok {
				diffs = append(diffs, Difference{
					Table:    migrationsTable,
					Item:     m.Name,
					Database: "missing",
					Model:    "migration",
				})
				continue
			}
			fullDigest := stepsDigest(m.Steps)
			if !rec.complete() {
				diffs = append(diffs, Difference{
					Table:    migrationsTable,
					Item:     m.Name,
					Database: fmt.Sprintf("step %d of %d", rec.stepsDone, len(m.Steps)),
					Model:    "migration",
				})
			} else if (rec.stepsTotal > 0 && len(m.Steps) != rec.stepsTotal) || (rec.digest != "" && rec.digest != fullDigest) {
				diffs = append(diffs, Difference{
					Table:    migrationsTable,
					Item:     m.Name,
					Database: "changed steps",
					Model:    "migration",
				})
			}
		}
		for _, rec := range applied {
			if !regSet[rec.name] {
				diffs = append(diffs, Difference{
					Table:    migrationsTable,
					Item:     rec.name,
					Database: "applied",
					Model:    "not in db.Migrate",
				})
			}
		}
	}

	// 2. Compare each store's table, columns, and unique indexes.
	for _, t := range tables {
		have, err := d.columns(ctx, q, t.name)
		if err != nil {
			return nil, err
		}
		if len(have) == 0 {
			diffs = append(diffs, Difference{
				Table:    t.name,
				Item:     "table",
				Database: "missing",
				Model:    "table",
			})
			continue
		}
		for _, c := range t.cols {
			wantType := d.columnType(c)
			wantNotNull := !c.null
			wantSpec := formatColSpec(wantType, wantNotNull)
			info, ok := have[c.name]
			if !ok {
				diffs = append(diffs, Difference{
					Table:    t.name,
					Item:     c.name,
					Database: "missing",
					Model:    wantSpec,
				})
				continue
			}
			dbType := info.typ
			if info.rawType != "" {
				dbType = info.rawType
			}
			typeMismatch := !strings.EqualFold(info.typ, wantType) && !(isMy && c.kind == kindText && strings.EqualFold(info.typ, "LONGTEXT"))
			if isMy && c.kind == kindText && c.unique && strings.EqualFold(info.rawType, "LONGTEXT") {
				typeMismatch = true
			}
			nullMismatch := c.null && info.notNull
			if typeMismatch {
				if !nullMismatch && info.notNull == wantNotNull {
					diffs = append(diffs, Difference{
						Table:    t.name,
						Item:     c.name,
						Database: dbType,
						Model:    wantType,
					})
				} else {
					diffs = append(diffs, Difference{
						Table:    t.name,
						Item:     c.name,
						Database: formatColSpec(dbType, info.notNull),
						Model:    wantSpec,
					})
				}
			} else if nullMismatch {
				diffs = append(diffs, Difference{
					Table:    t.name,
					Item:     c.name,
					Database: formatColSpec(dbType, info.notNull),
					Model:    wantSpec,
				})
			}
		}
		for _, name := range slices.Sorted(maps.Keys(have)) {
			if t.soft && isMy && name == deletedFlagColumn {
				continue
			}
			if t.col(name) == nil {
				info := have[name]
				dbType := info.typ
				if info.rawType != "" {
					dbType = info.rawType
				}
				diffs = append(diffs, Difference{
					Table:    t.name,
					Item:     name,
					Database: dbType,
					Model:    "not in model",
				})
			}
		}
		for _, c := range t.cols {
			if !c.unique {
				continue
			}
			idxName := t.indexName(c)
			info, ok, err := d.index(ctx, q, idxName)
			if err != nil {
				return nil, err
			}
			if !ok {
				diffs = append(diffs, Difference{
					Table:    t.name,
					Item:     idxName,
					Database: "missing",
					Model:    "unique index",
				})
			} else if !t.isOwnUniqueIndex(d, info, c.name) {
				diffs = append(diffs, Difference{
					Table:    t.name,
					Item:     idxName,
					Database: "index on (" + strings.Join(info.columns, ", ") + ")",
					Model:    "unique index",
				})
			}
		}
		made, err := d.madeIndexes(ctx, q, t.name)
		if err != nil {
			return nil, err
		}
		for _, idxName := range made {
			info, ok, err := d.index(ctx, q, idxName)
			if err != nil {
				return nil, err
			}
			col, isOwn := t.ownUniqueColumn(d, idxName, info)
			if !ok || !isOwn {
				continue
			}
			if c := t.col(col); c != nil && c.unique {
				continue
			}
			diffs = append(diffs, Difference{
				Table:    t.name,
				Item:     idxName,
				Database: "unique index",
				Model:    "not in model",
			})
		}
	}

	// 3. Compare many_to_many join tables.
	seenJoin := map[string]bool{}
	for _, t := range tables {
		for _, rel := range t.manyToMany {
			jt, colA, colB := joinTableInfo(t.name, rel.target)
			if seenJoin[jt] {
				continue
			}
			seenJoin[jt] = true
			haveJoin, err := d.columns(ctx, q, jt)
			if err != nil {
				return nil, err
			}
			if len(haveJoin) == 0 {
				diffs = append(diffs, Difference{
					Table:    jt,
					Item:     "table",
					Database: "missing",
					Model:    "table",
				})
				continue
			}
			intCol := &column{kind: kindInteger}
			wantColType := d.columnType(intCol) + " NOT NULL"
			for _, colName := range []string{colA, colB} {
				if _, ok := haveJoin[colName]; !ok {
					diffs = append(diffs, Difference{
						Table:    jt,
						Item:     colName,
						Database: "missing",
						Model:    wantColType,
					})
				}
			}
		}
	}

	return diffs, nil
}

// FormatDiff formats differences as the table weft db prints, or
// "The database matches the app's records.\n" when diffs is empty.
func FormatDiff(diffs []Difference) string {
	if len(diffs) == 0 {
		return "The database matches the app's records.\n"
	}
	rows := [][]string{{"TABLE", "ITEM", "DATABASE", "MODEL"}}
	for _, d := range diffs {
		rows = append(rows, []string{d.Table, d.Item, d.Database, d.Model})
	}
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], len([]rune(cell)))
		}
	}
	var b strings.Builder
	for _, row := range rows {
		for i, cell := range row {
			if i == len(row)-1 {
				b.WriteString(cell)
				break
			}
			b.WriteString(cell)
			b.WriteString(strings.Repeat(" ", widths[i]-len([]rune(cell))+2))
		}
		b.WriteString("\n")
	}
	return b.String()
}
