package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	neturl "net/url"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// dialect is what the store needs to know of one database engine. The store
// writes standard SQL and takes everything engine-specific from here, so the
// next engine adds a dialect and does not touch the store.
type dialect interface {
	// placeholder is the n-th value's placeholder, counted from 1.
	placeholder(n int) string
	// quote writes name as a quoted identifier.
	quote(name string) string
	// columnType is the column type a field is kept in.
	columnType(c *column) string
	// columnCollate is the collation clause a column definition adds, or "".
	columnCollate(c *column) string
	// zero is the literal default of a NOT NULL column.
	zero(c *column) string
	// idColumn is the type and constraints of the id column.
	idColumn() string
	// tableOptions is the clause appended to CREATE TABLE, or "".
	tableOptions() string
	// timeValue is how a time is written; scanTime reads it back, in UTC.
	timeValue(t time.Time) any
	scanTime(src any) (time.Time, error)
	// columns reads the table's columns by name; none when the table does
	// not exist.
	columns(ctx context.Context, q querier, table string) (map[string]columnInfo, error)
	// index reads the index named name, wherever it is; ok is false when
	// there is none.
	index(ctx context.Context, q querier, name string) (info indexInfo, ok bool, err error)
	// madeIndexes lists the names of the indexes on table that were made by
	// CREATE INDEX, not by a constraint of the table's own.
	madeIndexes(ctx context.Context, q querier, table string) ([]string, error)
	// hasUniquePair reports whether table has a non-partial unique index or
	// constraint covering exactly (colA, colB).
	hasUniquePair(ctx context.Context, q querier, table, colA, colB string) (bool, error)
	// foreignKeys reads the foreign keys on table, keyed by column name.
	foreignKeys(ctx context.Context, q querier, table string) (map[string][]foreignKeyInfo, error)
	// foreignKeyViolation reports whether err is a foreign-key constraint
	// violation from the database engine.
	foreignKeyViolation(err error) bool
	// uniqueColumn reports the column of table whose unique index err
	// violates.
	uniqueColumn(err error, table string) (string, bool)
	// busy reports whether err says another connection holds the database.
	busy(err error) bool
	// settingsProblem reads back, on connections of pool, each setting the
	// store relies on, and returns the sentence naming DB_URL when one is not
	// what the store needs; url is the DB_URL as written, memory whether the
	// database lives in memory.
	settingsProblem(ctx context.Context, pool *sql.DB, url string, memory bool) error
	// outsideTx reports whether conn is outside any transaction, asking the
	// connection itself and leaving it as it found it; false when it is
	// inside one or cannot tell.
	outsideTx(ctx context.Context, conn *sql.Conn) bool
	// dsn is the driver's name for url with the settings every connection
	// needs, the database's file (none for memory), whether the database
	// lives in memory, where one connection must hold it, a sentence for
	// each setting of url's that Warp's replaced, and an error when url
	// cannot be parsed.
	dsn(url string) (dsn, file string, memory bool, notes []string, err error)
	// readOnly reports whether url opens the database for reading alone.
	readOnly(url string) bool
	// cannotWrite reports whether err says the database cannot be written.
	cannotWrite(err error) bool
	// probeWrite writes to the database, in the transaction q, changing
	// nothing, so that one the app cannot write is found at start.
	probeWrite(ctx context.Context, q querier) error
	// contains is the condition that the column named name holds the n-th
	// value, written by containsText, ignoring case as far as the engine does.
	contains(name string, n int) string
	// containsText is the value contains takes for the text s, every wildcard
	// in s escaped so that it is taken literally.
	containsText(s string) string
	// supportsReturning reports whether INSERT/UPDATE ... RETURNING is
	// supported.
	supportsReturning() bool
	// supportsPartialUniqueIndex reports whether CREATE UNIQUE INDEX IF NOT
	// EXISTS and partial unique indexes (WHERE deleted_at IS NULL) are
	// supported.
	supportsPartialUniqueIndex() bool
	// migrateLock serialises concurrent startup migrations on db and returns
	// a function to release any session lock held outside tx.
	migrateLock(ctx context.Context, db *sql.DB, tx *sql.Tx) (unlock func(), err error)
	// dropIndexSQL is the statement that drops the index named name on table.
	dropIndexSQL(table, name string) string
	// forUpdate is the row-locking clause appended to a SELECT inside a
	// transaction (e.g. " FOR UPDATE" on PostgreSQL and MySQL, "" on SQLite).
	forUpdate() string
	// forShare is the shared row-locking clause appended to a SELECT inside a
	// transaction (e.g. " FOR SHARE" on PostgreSQL and MySQL, "" on SQLite).
	forShare() string
	// addForeignKey makes column of table reference target (id) ON DELETE
	// RESTRICT, in the transaction q, keeping the table's rows, indexes and
	// other constraints; where ALTER TABLE cannot (altersConstraints), it
	// rebuilds the table, which needs a connection whose foreign keys are off.
	addForeignKey(ctx context.Context, q querier, table, column, target string) error
	// altersConstraints reports whether ALTER TABLE can add or change a
	// column's foreign key or NOT NULL; false on SQLite, whose table must be
	// rebuilt for that.
	altersConstraints() bool
	// setForeignKeys turns the checking of foreign keys on conn on or off,
	// outside any transaction; nothing where no rebuild needs it.
	setForeignKeys(ctx context.Context, conn *sql.Conn, on bool) error
	// brokenForeignKey names the first row in the database, in q, whose
	// foreign key points at no record ("row 7 of products, whose foreign key
	// to categories points at no record"), or is "" when there is none; it
	// is asked after a migration that ran with the foreign keys off.
	brokenForeignKey(ctx context.Context, q querier) (string, error)
	// inlineReferences reports whether a column's definition carries its
	// REFERENCES clause; false where the table needs a FOREIGN KEY of its own
	// (MySQL ignores one in a column).
	inlineReferences() bool
	// softColumns are the columns a SoftRecord's table has besides its
	// fields (MySQL's deleted_flag, which its unique indexes cover).
	softColumns() []namedColumn
	// typeMatches reports whether the column the database has, info, holds
	// what c needs.
	typeMatches(c *column, info columnInfo) bool
	// columnRefusal is why the store cannot keep c in the column info of t,
	// or nil: another type, or what else the engine needs of the column.
	columnRefusal(t *table, c *column, info columnInfo) error
	// collationDiff says what the database has and what c needs when the
	// column info compares text otherwise than the store does.
	collationDiff(c *column, info columnInfo) (database, model string, differs bool)
	// renameTableSQL renames the table from to.
	renameTableSQL(from, to string) string
	// ddlInTransaction reports whether a transaction holds DDL; false where
	// each statement commits (MySQL), so a migration records every step.
	ddlInTransaction() bool
	// dropForeignKeyClause is the ALTER TABLE clause dropping the foreign
	// key named name.
	dropForeignKeyClause(name string) string
	// rowidColumn reports whether the column info, one of pkCount primary
	// key columns, is filled by the engine with no default (SQLite's lone
	// INTEGER PRIMARY KEY).
	rowidColumn(info columnInfo, pkCount int) bool
	// dropNotNullSQL lets the column col of table, declared decl, be NULL.
	dropNotNullSQL(table, col, decl string, info columnInfo) string
	// columnNote is what advice that defines the column info anew must add,
	// or "".
	columnNote(info columnInfo) string
	// setDefaultSQL gives the column col of table, whose type is base (upper
	// case, no size), the zero of its type as its default; ok is false for a
	// type with none.
	setDefaultSQL(table, col, base, decl string, info columnInfo) (sql string, ok bool)
	// readOnlyTx reports whether Diff reads in a read-only transaction; false
	// on SQLite, whose read-only connection needs none.
	readOnlyTx() bool
	// joinTableSQL makes the many_to_many join table jt of colA, pointing at
	// tableA, and colB, at tableB.
	joinTableSQL(jt, colA, tableA, colB, tableB string) string
	// rebuildBlockers names what reads table and would break the rebuild
	// addForeignKey makes of it ("view cheap_products"), in q; none where it
	// alters the table in place.
	rebuildBlockers(ctx context.Context, q querier, table string) ([]string, error)
}

// namedColumn is a column's name and its definition.
type namedColumn struct{ name, def string }

// typeRefusal is the refusal of a column the database has as another type
// than the one c needs, want.
func typeRefusal(t *table, c *column, info columnInfo, want string) error {
	shown := info.typ
	if info.rawType != "" {
		shown = info.rawType
	}
	return fmt.Errorf("table %s has column %s as %s, and %s needs %s; change the field back, or alter the column yourself, since Warp never changes or drops a column.",
		t.name, c.name, shown, c.field, want)
}

// referencingJoinTableSQL is a join table whose columns carry their
// REFERENCES, as SQLite and PostgreSQL write it.
func referencingJoinTableSQL(d dialect, jt, colA, tableA, colB, tableB string) string {
	typ := d.columnType(&column{kind: kindInteger})
	return "CREATE TABLE IF NOT EXISTS " + d.quote(jt) + " (" +
		d.quote(colA) + " " + typ + " NOT NULL REFERENCES " + d.quote(tableA) + " (" + d.quote("id") + ") ON DELETE CASCADE, " +
		d.quote(colB) + " " + typ + " NOT NULL REFERENCES " + d.quote(tableB) + " (" + d.quote("id") + ") ON DELETE CASCADE, " +
		"UNIQUE (" + d.quote(colA) + ", " + d.quote(colB) + ")" +
		")"
}

// columnInfo is what the database says of one column.
type columnInfo struct {
	typ       string // the declared type
	rawType   string // the engine's specific type (e.g. VARCHAR(255) vs LONGTEXT on MySQL)
	declared  string // the verbatim COLUMN_TYPE as information_schema gives it on MySQL
	charset   string // the column's character set on MySQL
	collation string // the column's collation on engines that track it per column
	comment   string // the column's comment on MySQL
	notNull   bool
	dflt      bool // it has a default
	pk        bool // it is part of the primary key
	unique    bool // it has a unique index or constraint outside the primary key
}

// indexInfo is what the database says of one index.
type indexInfo struct {
	table           string
	unique, partial bool
	columns         []string // in order; "" for an expression
}

// foreignKeyInfo is what the database says of one single-column foreign key.
type foreignKeyInfo struct {
	name     string // constraint name ("" on SQLite)
	target   string // referenced table name
	column   string // referenced column name ("id" when empty on SQLite)
	onDelete string // upper-case delete rule: "RESTRICT", "NO ACTION", "CASCADE", "SET NULL", "SET DEFAULT"
}

// sqlite is the dialect of SQLite.
type sqlite struct{}

func (sqlite) placeholder(int) string { return "?" }

func (sqlite) quote(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

func (sqlite) columnType(c *column) string {
	switch c.kind {
	case kindInteger, kindBool:
		return "INTEGER"
	case kindReal:
		return "REAL"
	case kindBlob:
		return "BLOB"
	}
	return "TEXT" // text and times
}

func (sqlite) columnCollate(*column) string { return "" }

func (d sqlite) zero(c *column) string {
	switch c.kind {
	case kindInteger, kindBool, kindReal:
		return "0"
	case kindBlob:
		return "X''"
	case kindTime:
		return "'" + d.timeValue(time.Time{}).(string) + "'"
	}
	return "''"
}

func (sqlite) idColumn() string { return "INTEGER PRIMARY KEY AUTOINCREMENT" }

func (sqlite) tableOptions() string { return "" }

// timeLayout is RFC 3339 with all nine digits of the nanoseconds, so that
// every time has one width and the text sorts as the times do.
const timeLayout = "2006-01-02T15:04:05.000000000Z07:00"

func (sqlite) timeValue(t time.Time) any {
	return t.UTC().Truncate(time.Microsecond).Format(timeLayout)
}

func (sqlite) scanTime(src any) (time.Time, error) {
	var s string
	switch v := src.(type) {
	case string:
		s = v
	case []byte:
		s = string(v)
	case time.Time: // a driver that reads times itself
		return v.UTC(), nil
	default:
		return time.Time{}, fmt.Errorf("%v is not a time", src)
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a time", s)
	}
	return t.UTC(), nil
}

func (sqlite) columns(ctx context.Context, q querier, table string) (map[string]columnInfo, error) {
	rows, err := q.QueryContext(ctx, `SELECT "name", "type", "notnull", "dflt_value" IS NOT NULL, "pk" > 0 FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := map[string]columnInfo{}
	for rows.Next() {
		var name string
		var info columnInfo
		if err := rows.Scan(&name, &info.typ, &info.notNull, &info.dflt, &info.pk); err != nil {
			return nil, err
		}
		cols[name] = info
	}
	return cols, rows.Err()
}

func (sqlite) madeIndexes(ctx context.Context, q querier, table string) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT "name" FROM pragma_index_list(?) WHERE "origin" = 'c' ORDER BY "name"`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func (d sqlite) hasUniquePair(ctx context.Context, q querier, table, colA, colB string) (bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT "name" FROM pragma_index_list(?) WHERE "unique" = 1 AND "partial" = 0`, table)
	if err != nil {
		return false, err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return false, err
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, err
	}
	rows.Close()
	for _, name := range names {
		crows, err := q.QueryContext(ctx, `SELECT COALESCE("name", '') FROM pragma_index_info(?) ORDER BY "seqno"`, name)
		if err != nil {
			return false, err
		}
		var cols []string
		for crows.Next() {
			var c string
			if err := crows.Scan(&c); err != nil {
				crows.Close()
				return false, err
			}
			cols = append(cols, c)
		}
		if err := crows.Err(); err != nil {
			crows.Close()
			return false, err
		}
		crows.Close()
		if slices.Equal(cols, []string{colA, colB}) || slices.Equal(cols, []string{colB, colA}) {
			return true, nil
		}
	}
	return false, nil
}

func (sqlite) foreignKeys(ctx context.Context, q querier, table string) (map[string][]foreignKeyInfo, error) {
	rows, err := q.QueryContext(ctx, `SELECT "from", "table", COALESCE("to", ''), COALESCE("on_delete", 'NO ACTION') FROM pragma_foreign_key_list(?) ORDER BY "id", "seq"`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	fks := map[string][]foreignKeyInfo{}
	for rows.Next() {
		var from, target, to, onDelete string
		if err := rows.Scan(&from, &target, &to, &onDelete); err != nil {
			return nil, err
		}
		if to == "" {
			to = "id"
		}
		onDelete = strings.ToUpper(strings.TrimSpace(onDelete))
		if onDelete == "" {
			onDelete = "NO ACTION"
		}
		fks[from] = append(fks[from], foreignKeyInfo{
			target:   target,
			column:   to,
			onDelete: onDelete,
		})
	}
	return fks, rows.Err()
}

func (sqlite) foreignKeyViolation(err error) bool {
	if err == nil {
		return false
	}
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		switch coded.Code() {
		case 787:
			return true
		case 1811:
			return strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
		}
	}
	return strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}

func (sqlite) index(ctx context.Context, q querier, name string) (indexInfo, bool, error) {
	var info indexInfo
	err := q.QueryRowContext(ctx, `SELECT m."tbl_name", l."unique", l."partial" FROM "sqlite_master" AS m `+
		`JOIN pragma_index_list(m."tbl_name") AS l ON l."name" = m."name" WHERE m."type" = 'index' AND m."name" = ?`, name).
		Scan(&info.table, &info.unique, &info.partial)
	if errors.Is(err, sql.ErrNoRows) {
		return info, false, nil
	}
	if err != nil {
		return info, false, err
	}
	rows, err := q.QueryContext(ctx, `SELECT "name" FROM pragma_index_info(?) ORDER BY "seqno"`, name)
	if err != nil {
		return info, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var col sql.NullString // NULL for an expression
		if err := rows.Scan(&col); err != nil {
			return info, false, err
		}
		info.columns = append(info.columns, col.String)
	}
	return info, true, rows.Err()
}

// uniqueColumn reads SQLite's own words, "UNIQUE constraint failed:
// products.name", which the drivers pass on; dbtest fails if they change. An
// index on several columns lists them with ", " and is not one column.
func (sqlite) uniqueColumn(err error, table string) (string, bool) {
	_, rest, ok := strings.Cut(err.Error(), "UNIQUE constraint failed: "+table+".")
	if !ok {
		return "", false
	}
	if i := strings.Index(rest, " ("); i >= 0 { // the driver's result code
		rest = rest[:i]
	}
	if rest == "" || strings.Contains(rest, ", ") {
		return "", false
	}
	return rest, true
}

// busy reports whether err says another connection held the database past
// the busy timeout, which trying again in a moment may cure. It reads the
// driver's result code when an error in the chain has one (Code() int, as
// modernc.org/sqlite's errors do): SQLITE_BUSY, 5, in any of its extended
// forms (BUSY_RECOVERY, BUSY_SNAPSHOT, BUSY_TIMEOUT). SQLITE_LOCKED, a
// conflict within one connection, is not: trying again never cures it. With
// no code in the chain (mattn/go-sqlite3's errors have none) it reads the
// words SQLite writes for it, "database is locked", as the whole message of
// the innermost error, so that a value quoted in an error never matches.
func (sqlite) busy(err error) bool {
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		return coded.Code()&0xff == sqliteBusy
	}
	for {
		inner := errors.Unwrap(err)
		if inner == nil {
			break
		}
		err = inner
	}
	return err.Error() == "database is locked"
}

// settingsProblem asks the database rather than trusting the parse of
// DB_URL: a _pragma is SQL, which no rewriting can follow in every spelling
// (two statements, a quoted name, a comment). On three connections (one for
// a database in memory, which has one), held at once, since every connection
// runs the settings anew, it reads back:
//   - busy_timeout, which must be at least busyTimeout and at most
//     maxBusyTimeout;
//   - journal_mode, which must be wal (memory for a database in memory);
//   - foreign_keys, which must be 1;
//   - locking_mode, which must be normal.
//
// A _pragma that sets locking_mode otherwise than normal is refused by what
// is read back. journal_mode cannot be read back so: the drivers run a
// _pragma on each new connection before Warp's _journal_mode, so every
// connection ends in WAL, and a journal_mode(DELETE) before it switches the
// file out of WAL whenever a connection opens alone, under another
// process's feet. So pragmaJournal reads a _pragma's journal_mode itself:
// WAL, in any case, starts; a mention in a comment starts; any other value,
// or a spelling it cannot read, is refused. A spelling it reads wrong (a
// comment marker inside a quoted string) is caught by the database: the
// first connection holds a read while the second and third open, and a
// connection cannot turn the journal out of WAL while another reads, so its
// open fails as busy, which is refused too.
//
// The transaction lock mode cannot be read back: a connection does not say
// how its driver begins a transaction. It holds because SQL cannot set it (no
// pragma does), and dsn drops the one key the drivers read it from, _txlock,
// in every form their parser accepts (any escape of the key; the key's case
// is the drivers' to match, and they match it exactly).
func (sqlite) settingsProblem(ctx context.Context, pool *sql.DB, url string, memory bool) error {
	_, query, _ := strings.Cut(url, "?")
	for part := range strings.SplitSeq(query, "&") {
		key, value, _ := strings.Cut(part, "=")
		if unescaped, err := neturl.QueryUnescape(key); err == nil {
			key = unescaped
		}
		if unescaped, err := neturl.QueryUnescape(value); err == nil {
			value = unescaped
		}
		if key == "_pragma" {
			if err := pragmaJournal(value); err != nil {
				return err
			}
		}
	}
	n := 3
	if memory {
		n = 1
	}
	var conns []*sql.Conn
	var reading *sql.Conn // the first, while it holds a read
	defer func() {
		if reading != nil {
			reading.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		}
		for _, c := range conns {
			c.Close()
		}
	}()
	for i := range n {
		c, err := pool.Conn(ctx)
		if err != nil {
			return openProblem(i, err, url)
		}
		conns = append(conns, c)
		var wait, fk int
		var journal, locking string
		for _, read := range []struct {
			pragma string
			into   any
		}{{"busy_timeout", &wait}, {"journal_mode", &journal}, {"foreign_keys", &fk}, {"locking_mode", &locking}} {
			if err := c.QueryRowContext(ctx, "PRAGMA "+read.pragma).Scan(read.into); err != nil {
				return fmt.Errorf("the database's %s cannot be read (%v); check the settings in DB_URL.", read.pragma, err)
			}
		}
		journal, locking = strings.ToLower(journal), strings.ToLower(locking)
		switch {
		case wait < busyTimeout:
			return fmt.Errorf("DB_URL sets busy_timeout to %d, and the store needs at least %d; remove it from DB_URL.", wait, busyTimeout)
		case wait > maxBusyTimeout:
			return fmt.Errorf("DB_URL sets busy_timeout to %d, and the store allows at most %d; remove it from DB_URL.", wait, maxBusyTimeout)
		case journal != "wal" && !(memory && journal == "memory"):
			return fmt.Errorf("DB_URL sets journal_mode to %s, and the store needs wal; remove it from DB_URL.", journal)
		case fk != 1:
			return fmt.Errorf("DB_URL sets foreign_keys to %d, and the store needs 1; remove it from DB_URL.", fk)
		case locking != "normal":
			return fmt.Errorf("DB_URL sets locking_mode to %s, and the store needs normal; remove it from DB_URL.", locking)
		}
		// The first connection holds a read while the next ones open, as the
		// app's own connections do under load. A _pragma that turns the
		// journal out of WAL as a connection opens, which no reading of its
		// text can be sure to see, needs the database to itself for that,
		// so such a connection cannot open; settings that keep WAL need no
		// lock to open.
		if i == 0 && n > 1 {
			if _, err := c.ExecContext(ctx, "BEGIN"); err != nil {
				return fmt.Errorf("the database cannot be read (%v); check the settings in DB_URL.", err)
			}
			reading = c
			var tables int
			if err := c.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master").Scan(&tables); err != nil {
				return fmt.Errorf("the database cannot be read (%v); check the settings in DB_URL.", err)
			}
		}
	}
	return nil
}

// openProblem is the sentence for connection i of settingsProblem, which
// could not be opened. One after the first that is busy while the first
// reads is a _pragma turning the journal out of WAL, when DB_URL has one;
// anything else names the connection.
func openProblem(i int, err error, url string) error {
	if i > 0 && (sqlite{}).busy(err) && hasPragma(url) {
		return errors.New("DB_URL's _pragma sets journal_mode on each new connection, which cannot open while another reads, and the store needs wal; remove journal_mode from DB_URL.")
	}
	return fmt.Errorf("connection %d to the database cannot be opened (%v); check the settings in DB_URL.", i+1, err)
}

// hasPragma says whether url's query has a _pragma key, in any escape.
func hasPragma(url string) bool {
	_, query, _ := strings.Cut(url, "?")
	for part := range strings.SplitSeq(query, "&") {
		key, _, _ := strings.Cut(part, "=")
		if unescaped, err := neturl.QueryUnescape(key); err == nil {
			key = unescaped
		}
		if key == "_pragma" {
			return true
		}
	}
	return false
}

// pragmaJournal is the refusal of a _pragma value (SQL run after PRAGMA)
// that sets journal_mode to anything but WAL, or names it where it cannot be
// read; nil otherwise. Comments are left out first. Each statement is read
// as [PRAGMA] [schema .] name (= value | (value)), the name and the value
// in quotes, brackets or backticks or not, in any case.
func pragmaJournal(pragma string) error {
	sql := stripComments(pragma)
	if !strings.Contains(strings.ToLower(sql), "journal_mode") {
		return nil
	}
	for stmt := range strings.SplitSeq(sql, ";") {
		if !strings.Contains(strings.ToLower(stmt), "journal_mode") {
			continue
		}
		name, value, set, ok := readPragma(stmt)
		switch {
		case !ok || name != "journal_mode":
			return fmt.Errorf("DB_URL has _pragma=%s, which names journal_mode in a way Warp cannot read; write it as journal_mode(WAL), or remove it from DB_URL.", pragma)
		case set && !strings.EqualFold(value, "wal"):
			return fmt.Errorf("DB_URL sets journal_mode to %s in _pragma=%s, and the store needs wal; remove it from DB_URL.", strings.ToLower(value), pragma)
		}
	}
	return nil
}

// stripComments is SQL with its /* */ and -- comments left out, each as a
// space.
func stripComments(sql string) string {
	var b strings.Builder
	for i := 0; i < len(sql); {
		switch {
		case strings.HasPrefix(sql[i:], "/*"):
			end := strings.Index(sql[i+2:], "*/")
			if end < 0 {
				return b.String()
			}
			b.WriteByte(' ')
			i += 2 + end + 2
		case strings.HasPrefix(sql[i:], "--"):
			end := strings.IndexByte(sql[i:], '\n')
			if end < 0 {
				return b.String()
			}
			b.WriteByte(' ')
			i += end
		default:
			b.WriteByte(sql[i])
			i++
		}
	}
	return b.String()
}

// readPragma reads one pragma statement: its name, in lower case and out of
// its quotes, and the value it sets, out of its quotes; set is false for a
// question (no value), and ok false when the statement is not that shape.
func readPragma(stmt string) (name, value string, set, ok bool) {
	s := strings.TrimSpace(stmt)
	if len(s) > 6 && strings.EqualFold(s[:6], "pragma") && (s[6] == ' ' || s[6] == '\t' || s[6] == '\n') {
		s = strings.TrimSpace(s[6:])
	}
	word := func(s string) (string, string, bool) {
		if s == "" {
			return "", "", false
		}
		if close, quoted := map[byte]byte{'"': '"', '[': ']', '`': '`', '\'': '\''}[s[0]]; quoted {
			end := strings.IndexByte(s[1:], close)
			if end < 0 {
				return "", "", false
			}
			return s[1 : 1+end], strings.TrimSpace(s[2+end:]), true
		}
		end := strings.IndexFunc(s, func(r rune) bool {
			return !(r == '_' || r == '-' || r == '+' || unicode.IsLetter(r) || unicode.IsDigit(r))
		})
		if end < 0 {
			end = len(s)
		}
		return s[:end], strings.TrimSpace(s[end:]), end > 0
	}
	name, rest, ok := word(s)
	if !ok {
		return "", "", false, false
	}
	if strings.HasPrefix(rest, ".") { // a schema
		if name, rest, ok = word(strings.TrimSpace(rest[1:])); !ok {
			return "", "", false, false
		}
	}
	name = strings.ToLower(name)
	switch {
	case rest == "":
		return name, "", false, true
	case strings.HasPrefix(rest, "="):
		value, rest, ok = word(strings.TrimSpace(rest[1:]))
	case strings.HasPrefix(rest, "("):
		value, rest, ok = word(strings.TrimSpace(rest[1:]))
		if ok && rest != ")" {
			return "", "", false, false
		}
		rest = ""
	default:
		return "", "", false, false
	}
	if !ok || rest != "" {
		return "", "", false, false
	}
	return name, value, true, true
}

// outsideTx asks SQLite whether the connection is in autocommit mode, outside
// any transaction: a BEGIN succeeds only then, and is rolled back at once.
// BEGIN (deferred) and ROLLBACK take no lock, so neither waits on another
// connection.
func (sqlite) outsideTx(ctx context.Context, conn *sql.Conn) bool {
	if _, err := conn.ExecContext(ctx, "BEGIN"); err != nil {
		return false // already inside one, or the connection is not well
	}
	_, err := conn.ExecContext(ctx, "ROLLBACK")
	return err == nil
}

// sqliteBusy is SQLITE_BUSY, the low byte of each of its extended codes.
const sqliteBusy = 5

// settings are set on every connection the pool opens, through the DSN, which
// the driver applies to each new connection: foreign keys on, the WAL journal
// so that readers and a writer do not block each other, and transactions
// that take the write lock when they begin, so two of them never deadlock
// upgrading a read; beside them, busyTimeout. The names are the ones both
// modernc.org/sqlite and mattn/go-sqlite3 read.
const settings = "_foreign_keys=1&_journal_mode=WAL&_txlock=immediate"

// busyTimeout is how many milliseconds a connection waits for a lock before
// "database is locked". The store relies on it: the app's own writers take
// turns by waiting it out.
const busyTimeout = 5000

// maxBusyTimeout is the most a DB_URL may raise the busy timeout to: a
// request waits that long for the write lock at worst.
const maxBusyTimeout = 60000

// ownSettings are the keys of settings the store relies on, with the
// drivers' aliases for them, and Warp's value for each: dsn drops them from
// a DB_URL, so Warp's values are the connection's whatever the URL says.
var ownSettings = map[string]string{
	"_txlock": "immediate", "_journal_mode": "WAL", "_journal": "WAL", "_foreign_keys": "1", "_fk": "1",
}

// The forms of a DB_URL that set the busy timeout, as the drivers read them
// (modernc.org/sqlite v1.63.0, sqlite.go, applyQueryParams; mattn/go-sqlite3
// reads the first two):
//   - _busy_timeout=N, and its alias _timeout=N, which wins when both are
//     given; only the first value of a key repeated is read;
//   - _pragma=busy_timeout(N) and _pragma=busy_timeout=N, run as "PRAGMA
//     busy_timeout…" after the two keys above, so any of them wins over
//     those; every _pragma given is run, in any case, with spaces, a schema
//     before the name and the value quoted, as SQL takes them.
//
// Every key and value may be percent-escaped, a + is a space. A DB_URL may
// raise the busy timeout above busyTimeout, up to maxBusyTimeout, and never
// lower it: dsn drops every one of these and writes the largest of Warp's and
// theirs, at most maxBusyTimeout. A value
// that is not a whole number from 0 to 2147483647 (SQLite's int; a larger
// one is read as none) counts as not given.
var busyKeys = []string{"_busy_timeout", "_timeout"}

// pragmaBusy reads a _pragma value that sets the busy timeout: ok when it
// is one, and its value as written.
func pragmaBusy(pragma string) (value string, ok bool) {
	p := strings.ToLower(strings.TrimSpace(pragma))
	if i := strings.IndexByte(p, '.'); i >= 0 && !strings.ContainsAny(p[:i], "=( ") {
		p = strings.TrimSpace(p[i+1:]) // a schema: main.busy_timeout
	}
	rest, ok := strings.CutPrefix(p, "busy_timeout")
	if !ok {
		return "", false
	}
	rest = strings.TrimSpace(rest)
	switch {
	case strings.HasPrefix(rest, "="):
		value = rest[1:]
	case strings.HasPrefix(rest, "(") && strings.HasSuffix(rest, ")"):
		value = rest[1 : len(rest)-1]
	case rest == "":
		return "", false // a question, PRAGMA busy_timeout, which sets nothing
	default:
		value = rest // not SQL the driver can run; read as a value not given
	}
	value = strings.Trim(strings.TrimSpace(value), `'"`)
	return value, true
}

// waitOf reads a busy timeout as SQLite takes it, ok false when it is not a
// whole number SQLite keeps.
func waitOf(value string) (int, bool) {
	n, err := strconv.ParseInt(strings.TrimPrefix(value, "+"), 10, 64)
	if err != nil || n > math.MaxInt32 {
		return 0, false
	}
	return int(max(n, 0)), true
}

func (sqlite) readOnly(url string) bool {
	_, query, _ := strings.Cut(url, "?")
	return strings.Contains("&"+query+"&", "&mode=ro&")
}

// sqliteReadOnly is SQLITE_READONLY, the low byte of each of its extended
// codes.
const sqliteReadOnly = 8

// cannotWrite reads the driver's code as busy does, or SQLite's own words
// for it when the error has none.
func (sqlite) cannotWrite(err error) bool {
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		return coded.Code()&0xff == sqliteReadOnly
	}
	return strings.Contains(err.Error(), "attempt to write a readonly database")
}

// probeWrite sets the schema's user version to what it is, which writes.
func (sqlite) probeWrite(ctx context.Context, q querier) error {
	var version int
	if err := q.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	_, err := q.ExecContext(ctx, "PRAGMA user_version = "+strconv.Itoa(version))
	return err
}

func (sqlite) dsn(url string) (dsn, file string, memory bool, notes []string, err error) {
	path, query, _ := strings.Cut(url, "?")
	var kept []string
	wait := busyTimeout
	for part := range strings.SplitSeq(query, "&") {
		if part == "" {
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		if unescaped, err := neturl.QueryUnescape(key); err == nil {
			key = unescaped
		}
		if unescaped, err := neturl.QueryUnescape(value); err == nil {
			value = unescaped
		}
		if own, ok := ownSettings[key]; ok {
			if !strings.EqualFold(value, own) {
				notes = append(notes, fmt.Sprintf("DB_URL sets %s=%s, which Warp sets itself; Warp's %s is used, since the store relies on it.", key, value, own))
			}
			continue
		}
		given, isBusy := value, slices.Contains(busyKeys, key)
		if key == "_pragma" {
			given, isBusy = pragmaBusy(value)
		}
		if isBusy {
			written := key + "=" + value
			n, ok := waitOf(given)
			switch {
			case !ok:
				notes = append(notes, fmt.Sprintf("DB_URL sets %s, which is not a busy timeout SQLite keeps; Warp's %d is used.", written, busyTimeout))
			case n < busyTimeout:
				notes = append(notes, fmt.Sprintf("DB_URL sets %s, below Warp's %d; %d is used, since the app's own writers wait on it.", written, busyTimeout, busyTimeout))
			case n > maxBusyTimeout:
				notes = append(notes, fmt.Sprintf("DB_URL sets %s, above the %d a DB_URL may raise it to; %d is used.", written, maxBusyTimeout, maxBusyTimeout))
				n = maxBusyTimeout
			}
			if ok {
				wait = max(wait, n)
			}
			continue
		}
		kept = append(kept, part)
	}
	kept = append(kept, "_busy_timeout="+strconv.Itoa(wait), settings)
	dsn = path + "?" + strings.Join(kept, "&")
	values := "&" + query + "&"
	if path == ":memory:" || path == "file::memory:" || path == "file:" || path == "" || strings.Contains(values, "&mode=memory&") {
		return dsn, "", true, notes, nil
	}
	if rest, ok := strings.CutPrefix(path, "file:"); ok { // a URI, percent-escaped
		path = strings.TrimPrefix(rest, "//") // file:///srv/app.db has no host
		if unescaped, err := neturl.PathUnescape(path); err == nil {
			path = unescaped
		}
		path = uriFile(path, runtime.GOOS == "windows")
	}
	return dsn, path, false, notes, nil
}

// readOnlyDSN builds an SQLite DSN for read-only schema inspection (db.Diff and
// weft db) without _journal_mode, _txlock, or _foreign_keys so opening an
// existing database never modifies its journal header or creates -wal/-shm
// files on a DELETE-mode database.
func (sqlite) readOnlyDSN(url string) (dsn, file string, memory bool) {
	path, query, _ := strings.Cut(url, "?")
	var kept []string
	wait := busyTimeout
	for part := range strings.SplitSeq(query, "&") {
		if part == "" {
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		if unescaped, err := neturl.QueryUnescape(key); err == nil {
			key = unescaped
		}
		if unescaped, err := neturl.QueryUnescape(value); err == nil {
			value = unescaped
		}
		if _, ok := ownSettings[key]; ok || strings.EqualFold(key, "_txlock") || strings.EqualFold(key, "immutable") {
			continue
		}
		if strings.EqualFold(key, "mode") {
			if strings.EqualFold(value, "memory") {
				kept = append(kept, "mode=memory")
			}
			continue
		}
		given, isBusy := value, slices.Contains(busyKeys, key)
		if key == "_pragma" {
			given, isBusy = pragmaBusy(value)
			if !isBusy {
				low := strings.ToLower(value)
				if strings.Contains(low, "journal_mode") || strings.Contains(low, "locking_mode") || strings.Contains(low, "foreign_keys") {
					continue
				}
			}
		}
		if isBusy {
			if n, ok := waitOf(given); ok {
				wait = max(wait, min(n, maxBusyTimeout))
			}
			continue
		}
		kept = append(kept, part)
	}
	values := "&" + query + "&"
	if path == ":memory:" || path == "file::memory:" || path == "file:" || path == "" || strings.Contains(values, "&mode=memory&") {
		kept = append(kept, "_busy_timeout="+strconv.Itoa(wait))
		return path + "?" + strings.Join(kept, "&"), "", true
	}
	filePath := path
	if rest, ok := strings.CutPrefix(path, "file:"); ok {
		filePath = strings.TrimPrefix(rest, "//")
		if unescaped, err := neturl.PathUnescape(filePath); err == nil {
			filePath = unescaped
		}
		filePath = uriFile(filePath, runtime.GOOS == "windows")
	} else {
		path = "file:" + path
	}
	kept = append([]string{"mode=ro", "_busy_timeout=" + strconv.Itoa(wait)}, kept...)
	return path + "?" + strings.Join(kept, "&"), filePath, false
}

// uriFile is the file a file: URI's path names. On Windows SQLite reads a
// path that starts with a drive after its slash, /C:/srv/app.db, as that
// drive's, C:/srv/app.db, so Warp makes that file's folder and not \C:\srv.
func uriFile(path string, windows bool) string {
	if windows && len(path) >= 3 && path[0] == '/' && path[2] == ':' && (len(path) == 3 || path[3] == '/') &&
		('a' <= path[1] && path[1] <= 'z' || 'A' <= path[1] && path[1] <= 'Z') {
		return path[1:]
	}
	return path
}

// contains uses LIKE, which in SQLite ignores the case of ASCII letters alone,
// with \ as its escape character.
func (d sqlite) contains(name string, n int) string {
	return d.quote(name) + " LIKE " + d.placeholder(n) + ` ESCAPE '\'`
}

// likeEscapes escapes the escape character and LIKE's two wildcards.
var likeEscapes = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func (sqlite) containsText(s string) string { return "%" + likeEscapes.Replace(s) + "%" }

func (sqlite) supportsReturning() bool { return true }

func (sqlite) supportsPartialUniqueIndex() bool { return true }

func (sqlite) migrateLock(context.Context, *sql.DB, *sql.Tx) (func(), error) {
	return func() {}, nil
}

func (d sqlite) dropIndexSQL(_, name string) string { return "DROP INDEX " + d.quote(name) }

func (sqlite) forUpdate() string { return "" }

func (sqlite) forShare() string { return "" }

// addForeignKey rebuilds the table, as SQLite's ALTER TABLE page describes
// for a change ALTER TABLE cannot make, on a connection whose foreign keys
// are off: a table of a new name made from the table's own CREATE TABLE
// with the foreign key added, the rows copied, the old table dropped, the
// new one renamed to its name, its indexes and triggers made again, its
// AUTOINCREMENT sequence kept, and then PRAGMA foreign_key_check on it.
func (s sqlite) addForeignKey(ctx context.Context, q querier, table, column, target string) error {
	var create string
	if err := q.QueryRowContext(ctx, `SELECT "sql" FROM sqlite_master WHERE "type" = 'table' AND "name" = ?`, table).Scan(&create); err != nil {
		return err
	}
	open, end := strings.Index(create, "("), strings.LastIndex(create, ")")
	if open < 0 || end < open {
		return fmt.Errorf("SQLite gives table %s the definition %q, which has no column list", table, create)
	}
	readAll := func(query string, args ...any) ([]string, error) {
		rows, err := q.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, rows.Err()
	}
	// The indexes and triggers go with the table when it is dropped.
	again, err := readAll(`SELECT "sql" FROM sqlite_master WHERE "tbl_name" = ? AND "type" IN ('index', 'trigger') AND "sql" IS NOT NULL ORDER BY "type", "name"`, table)
	if err != nil {
		return err
	}
	// The stored columns, in order: a generated one is not copied.
	cols, err := readAll(`SELECT "name" FROM pragma_table_xinfo(?) WHERE "hidden" = 0 ORDER BY "cid"`, table)
	if err != nil {
		return err
	}
	var seq sql.NullInt64
	if err := q.QueryRowContext(ctx, `SELECT "seq" FROM sqlite_sequence WHERE "name" = ?`, table).Scan(&seq); err != nil && !errors.Is(err, sql.ErrNoRows) && !strings.Contains(err.Error(), "no such table") {
		return err
	}
	list := make([]string, len(cols))
	for i, c := range cols {
		list[i] = s.quote(c)
	}
	names := strings.Join(list, ", ")
	rebuilt := "_warp_rebuild_" + table
	steps := []string{
		"CREATE TABLE " + s.quote(rebuilt) + " " + create[open:end] + ", FOREIGN KEY (" + s.quote(column) + ") REFERENCES " + s.quote(target) + " (" + s.quote("id") + ") ON DELETE RESTRICT" + create[end:],
		"INSERT INTO " + s.quote(rebuilt) + " (" + names + ") SELECT " + names + " FROM " + s.quote(table),
		"DROP TABLE " + s.quote(table),
		"ALTER TABLE " + s.quote(rebuilt) + " RENAME TO " + s.quote(table),
	}
	for _, st := range append(steps, again...) {
		if _, err := q.ExecContext(ctx, st); err != nil {
			return err
		}
	}
	if seq.Valid {
		if _, err := q.ExecContext(ctx, `UPDATE sqlite_sequence SET "seq" = max("seq", ?) WHERE "name" = ?`, seq.Int64, table); err != nil {
			return err
		}
	}
	rows, err := q.QueryContext(ctx, `SELECT "rowid", "parent" FROM pragma_foreign_key_check(?)`, table)
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		var rowid int64
		var parent string
		if err := rows.Scan(&rowid, &parent); err != nil {
			return err
		}
		return fmt.Errorf("row %d of %s points at no record in %s", rowid, table, parent)
	}
	return rows.Err()
}

func (sqlite) altersConstraints() bool { return false }

func (sqlite) inlineReferences() bool { return true }

func (sqlite) softColumns() []namedColumn { return nil }

func (s sqlite) typeMatches(c *column, info columnInfo) bool {
	return strings.EqualFold(info.typ, s.columnType(c))
}

func (s sqlite) columnRefusal(t *table, c *column, info columnInfo) error {
	if !s.typeMatches(c, info) {
		return typeRefusal(t, c, info, s.columnType(c))
	}
	return nil
}

func (sqlite) collationDiff(*column, columnInfo) (string, string, bool) { return "", "", false }

func (s sqlite) renameTableSQL(from, to string) string {
	return "ALTER TABLE " + s.quote(from) + " RENAME TO " + s.quote(to)
}

func (sqlite) ddlInTransaction() bool { return true }

func (s sqlite) dropForeignKeyClause(name string) string { return "DROP CONSTRAINT " + s.quote(name) }

// rebuildBlockers asks SQLite itself. It renames the rebuilt table only once
// the old one is dropped, and with legacy_alter_table off it refuses while a
// view, or a trigger of another table, reads a table by that name (a trigger
// on the table itself goes with it and is made again). So the rebuild's own
// drop and rename are tried inside a savepoint that is always rolled back:
// SQLite names the first object in the way ("error in view cheap: no such
// table: main.products"), which is set aside in the same savepoint, and the
// rename tried again, until it passes. Nothing is changed.
func (s sqlite) rebuildBlockers(ctx context.Context, q querier, table string) (blockers []string, err error) {
	var create string
	if err := q.QueryRowContext(ctx, `SELECT "sql" FROM sqlite_master WHERE "type" = 'table' AND "name" = ?`, table).Scan(&create); err != nil {
		return nil, err
	}
	open := strings.Index(create, "(")
	if open < 0 {
		return nil, fmt.Errorf("SQLite gives table %s the definition %q, which has no column list", table, create)
	}
	if _, err := q.ExecContext(ctx, `SAVEPOINT "warp_rebuild_probe"`); err != nil {
		return nil, err
	}
	defer func() {
		_, rollbackErr := q.ExecContext(context.WithoutCancel(ctx), `ROLLBACK TO "warp_rebuild_probe"`)
		_, releaseErr := q.ExecContext(context.WithoutCancel(ctx), `RELEASE "warp_rebuild_probe"`)
		if err == nil {
			err = errors.Join(rollbackErr, releaseErr)
		}
	}()
	rebuilt := "_warp_rebuild_" + table
	for _, st := range []string{
		"CREATE TABLE " + s.quote(rebuilt) + " " + create[open:],
		"DROP TABLE " + s.quote(table),
	} {
		if _, err := q.ExecContext(ctx, st); err != nil {
			return nil, err
		}
	}
	inTheWay := regexp.MustCompile(`error in (view|trigger) (.+?): `)
	views, triggers := []string{}, []string{}
	for {
		_, err := q.ExecContext(ctx, "ALTER TABLE "+s.quote(rebuilt)+" RENAME TO "+s.quote(table))
		if err == nil {
			break
		}
		m := inTheWay.FindStringSubmatch(err.Error())
		if m == nil || slices.Contains(views, m[2]) || slices.Contains(triggers, m[2]) {
			return nil, err
		}
		if m[1] == "view" {
			views = append(views, m[2])
		} else {
			triggers = append(triggers, m[2])
		}
		if _, err := q.ExecContext(ctx, "DROP "+strings.ToUpper(m[1])+" "+s.quote(m[2])); err != nil {
			return nil, err
		}
	}
	slices.Sort(views)
	slices.Sort(triggers)
	for _, v := range views {
		blockers = append(blockers, "view "+v)
	}
	for _, tr := range triggers {
		blockers = append(blockers, "trigger "+tr)
	}
	return blockers, nil
}

func (sqlite) rowidColumn(info columnInfo, pkCount int) bool {
	return info.pk && pkCount == 1 && strings.EqualFold(info.typ, "INTEGER")
}

func (s sqlite) dropNotNullSQL(table, col, _ string, _ columnInfo) string {
	return "ALTER TABLE " + s.quote(table) + " ALTER COLUMN " + s.quote(col) + " DROP NOT NULL"
}

func (sqlite) columnNote(columnInfo) string { return "" }

// setDefaultSQL is never asked of SQLite, whose advice is to rebuild.
func (sqlite) setDefaultSQL(_, _, _, _ string, _ columnInfo) (string, bool) { return "", false }

func (sqlite) readOnlyTx() bool { return false }

func (s sqlite) joinTableSQL(jt, colA, tableA, colB, tableB string) string {
	return referencingJoinTableSQL(s, jt, colA, tableA, colB, tableB)
}

func (sqlite) setForeignKeys(ctx context.Context, conn *sql.Conn, on bool) error {
	want := 0
	if on {
		want = 1
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = "+strconv.Itoa(want)); err != nil {
		return err
	}
	var got int
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&got); err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("PRAGMA foreign_keys is %d, not %d", got, want)
	}
	return nil
}

func (sqlite) brokenForeignKey(ctx context.Context, q querier) (string, error) {
	rows, err := q.QueryContext(ctx, `SELECT "table", "rowid", "parent" FROM pragma_foreign_key_check`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	if !rows.Next() {
		return "", rows.Err()
	}
	var table, parent string
	var rowid sql.NullInt64
	if err := rows.Scan(&table, &rowid, &parent); err != nil {
		return "", err
	}
	return fmt.Sprintf("row %d of %s, whose foreign key to %s points at no record", rowid.Int64, table, parent), nil
}
