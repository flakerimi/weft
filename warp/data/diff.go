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
	"sync"
)

var (
	diffHookMu sync.Mutex
	diffHook   func(ctx context.Context, q interface {
		ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
		QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	}) error
)

// TestingDiffHook registers a callback invoked inside db.Diff's read
// transaction. Pass nil to clear. For tests only; an app never sets it.
func TestingDiffHook(fn func(ctx context.Context, q interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}) error) {
	diffHookMu.Lock()
	defer diffHookMu.Unlock()
	diffHook = fn
}

func runDiffHook(ctx context.Context, q querier) error {
	diffHookMu.Lock()
	fn := diffHook
	diffHookMu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(ctx, q)
}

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
		if _, isSq := openDialect.(sqlite); !isSq {
			tx, err := openConn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
			if err != nil {
				return nil, err
			}
			defer tx.Rollback()
			return diffDatabase(ctx, tx, openDialect, tables, migrations)
		}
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
		if d.busy(err) {
			return fmt.Errorf("the database at %s is locked by another process; stop that process, or wait and start again.", safeURL)
		}
		if d.cannotWrite(err) {
			return fmt.Errorf("the database at %s could not be read without changing it (%v); make its folder writable or copy the database and its -wal file to a writable folder.", safeURL, err)
		}
		return fmt.Errorf("the database at %s cannot be opened (%v); check DB_URL in .env.", safeURL, err)
	}
	var dsn, file string
	var memory bool
	if driver == "sqlite" {
		if path, query, _ := strings.Cut(url, "?"); path == "file:" && !strings.Contains("&"+query+"&", "&mode=memory&") {
			return nil, errors.New("DB_URL is file: with no file name, which SQLite opens as a temporary database lost when the app stops; name a file, as file:data/app.db, or write :memory: for a database in memory.")
		}
		dsn, file, memory = sqlite{}.readOnlyDSN(url)
	} else {
		var err error
		dsn, file, memory, _, err = d.dsn(url)
		if err != nil {
			return nil, err
		}
	}
	// For SQLite, if the database file does not exist yet, report all tables as
	// missing and migrations as baselined at start without creating the file or directory.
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
		return nil, cannot(err)
	}
	var txOpts *sql.TxOptions
	if driver != "sqlite" {
		txOpts = &sql.TxOptions{ReadOnly: true}
	}
	tx, err := conn.BeginTx(ctx, txOpts)
	if err != nil {
		return nil, cannot(err)
	}
	defer tx.Rollback()
	diffs, err := diffDatabase(ctx, tx, d, tables, migrations)
	if err != nil {
		return nil, cannot(err)
	}
	return diffs, nil
}

func diffMissingDatabase(tables []*table, migrations []Migration) []Difference {
	var diffs []Difference
	for _, m := range migrations {
		diffs = append(diffs, Difference{
			Table:    migrationsTable,
			Item:     m.Name,
			Database: "none (baselined at start)",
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
	if err := runDiffHook(ctx, q); err != nil {
		return nil, err
	}
	var diffs []Difference
	_, isMy := d.(mysql)

	// 1. Compare explicit migrations in _warp_migrations.
	applied, exists, err := readAppliedMigrations(ctx, q, d)
	if err != nil {
		return nil, err
	}
	if len(migrations) > 0 || exists {
		fresh := false
		if !exists && len(migrations) > 0 {
			fresh, err = isFreshDatabaseForBaseline(ctx, q, d, tables, migrations)
			if err != nil {
				return nil, err
			}
		}
		if fresh {
			for _, m := range migrations {
				diffs = append(diffs, Difference{
					Table:    migrationsTable,
					Item:     m.Name,
					Database: "none (baselined at start)",
					Model:    "migration",
				})
			}
		} else {
			appliedByName := make(map[string]recordedMigration, len(applied))
			appliedPos := make(map[string]int, len(applied))
			for i, rec := range applied {
				appliedByName[rec.name] = rec
				appliedPos[rec.name] = i
			}
			regByName := make(map[string]int, len(migrations))
			for i, m := range migrations {
				regByName[m.Name] = i
			}
			// Check for recorded migrations that are out of order relative to db.Migrate.
			outOfOrder := make(map[string]bool)
			for i, rec := range applied {
				if idx, ok := regByName[rec.name]; ok && idx != i {
					outOfOrder[rec.name] = true
					diffs = append(diffs, Difference{
						Table:    migrationsTable,
						Item:     rec.name,
						Database: fmt.Sprintf("applied #%d", i+1),
						Model:    fmt.Sprintf("listed #%d in db.Migrate", idx+1),
					})
				}
			}
			for _, m := range migrations {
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
					total := rec.stepsTotal
					if total == 0 {
						total = len(m.Steps)
					}
					diffs = append(diffs, Difference{
						Table:    migrationsTable,
						Item:     m.Name,
						Database: fmt.Sprintf("step %d of %d", rec.stepsDone, total),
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
				if _, ok := regByName[rec.name]; !ok {
					diffs = append(diffs, Difference{
						Table:    migrationsTable,
						Item:     rec.name,
						Database: "applied",
						Model:    "not in db.Migrate",
					})
				}
			}
		}
	}

	// 2. Compare each store's table, columns, collation, deleted_flag, unique indexes, and foreign keys.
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
			nullMismatch := c.name != "id" && !info.pk && (c.null == info.notNull)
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
			if isMy && c.kind == kindText && info.collation != "" && !strings.EqualFold(info.collation, "utf8mb4_0900_bin") {
				diffs = append(diffs, Difference{
					Table:    t.name,
					Item:     c.name,
					Database: "COLLATE " + info.collation,
					Model:    "COLLATE utf8mb4_0900_bin",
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
		if my, ok := d.(mysql); ok && t.soft {
			if _, ok := have[deletedFlagColumn]; !ok {
				diffs = append(diffs, Difference{
					Table:    t.name,
					Item:     deletedFlagColumn,
					Database: "missing",
					Model:    strings.TrimPrefix(my.deletedFlagDef(), my.quote(deletedFlagColumn)+" "),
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
		fks, err := d.foreignKeys(ctx, q, t.name)
		if err != nil {
			return nil, err
		}
		for _, c := range t.cols {
			if _, ok := have[c.name]; !ok {
				continue
			}
			colFKs := fks[c.name]
			if c.belongsTo != "" {
				wantRef := "REFERENCES " + c.belongsTo + " (id) ON DELETE RESTRICT"
				if len(colFKs) == 0 {
					diffs = append(diffs, Difference{
						Table:    t.name,
						Item:     c.name,
						Database: "no foreign key",
						Model:    wantRef,
					})
					continue
				}
				for _, fk := range colFKs {
					if fk.target != c.belongsTo || fk.column != "id" || (fk.onDelete != "RESTRICT" && fk.onDelete != "NO ACTION") {
						gotRef := fmt.Sprintf("REFERENCES %s (%s) ON DELETE %s", fk.target, fk.column, fk.onDelete)
						diffs = append(diffs, Difference{
							Table:    t.name,
							Item:     c.name,
							Database: gotRef,
							Model:    wantRef,
						})
					}
				}
			} else {
				for _, fk := range colFKs {
					gotRef := fmt.Sprintf("REFERENCES %s (%s) ON DELETE %s", fk.target, fk.column, fk.onDelete)
					diffs = append(diffs, Difference{
						Table:    t.name,
						Item:     c.name,
						Database: gotRef,
						Model:    "no foreign key",
					})
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(have)) {
			if t.col(name) == nil {
				for _, fk := range fks[name] {
					gotRef := fmt.Sprintf("REFERENCES %s (%s) ON DELETE %s", fk.target, fk.column, fk.onDelete)
					diffs = append(diffs, Difference{
						Table:    t.name,
						Item:     name,
						Database: gotRef,
						Model:    "no foreign key",
					})
				}
			}
		}
	}

	// 3. Compare many_to_many join tables using the shared inspectJoinTable helper.
	seenJoin := map[string]bool{}
	for _, t := range tables {
		for _, rel := range t.manyToMany {
			jt, _, _ := joinTableInfo(t.name, rel.target)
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
			joinDiffs, _, err := inspectJoinTable(ctx, q, d, t.name, rel.target, haveJoin)
			if err != nil {
				return nil, err
			}
			diffs = append(diffs, joinDiffs...)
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
