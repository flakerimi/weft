package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	neturl "net/url"
	"strings"
	"time"
)

// mysql is the dialect of MySQL.
type mysql struct{}

func (mysql) placeholder(int) string { return "?" }

func (mysql) quote(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

func (mysql) columnType(c *column) string {
	switch c.kind {
	case kindInteger:
		return "BIGINT"
	case kindBool:
		return "TINYINT(1)"
	case kindReal:
		return "DOUBLE"
	case kindTime:
		return "DATETIME(6)"
	case kindBlob:
		return "LONGBLOB"
	}
	if mysqlUsesVarchar(c) {
		return "VARCHAR(255)"
	}
	return "LONGTEXT"
}

func mysqlUsesVarchar(c *column) bool {
	return c.unique || (c.max > 0 && c.max <= 255)
}

func (mysql) columnCollate(*column) string { return "" }

func (mysql) zero(c *column) string {
	switch c.kind {
	case kindInteger, kindBool, kindReal:
		return "0"
	case kindBlob:
		return "(_binary'')"
	case kindTime:
		return "'0001-01-01 00:00:00.000000'"
	}
	if mysqlUsesVarchar(c) {
		return "''"
	}
	return "('')"
}

func (mysql) idColumn() string {
	return "BIGINT AUTO_INCREMENT PRIMARY KEY"
}

func (mysql) tableOptions() string {
	return " DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin"
}

const mysqlTimeLayout = "2006-01-02 15:04:05.000000"

func (mysql) timeValue(t time.Time) any {
	return t.UTC().Truncate(time.Microsecond).Format(mysqlTimeLayout)
}

func (mysql) scanTime(src any) (time.Time, error) {
	switch v := src.(type) {
	case time.Time:
		return v.UTC(), nil
	case string:
		return parseMySQLTime(v)
	case []byte:
		return parseMySQLTime(string(v))
	default:
		return time.Time{}, fmt.Errorf("%v is not a time", src)
	}
}

func parseMySQLTime(s string) (time.Time, error) {
	for _, layout := range []string{mysqlTimeLayout, "2006-01-02 15:04:05", time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a time", s)
}

func (mysql) columns(ctx context.Context, q querier, table string) (map[string]columnInfo, error) {
	const query = `
SELECT c.COLUMN_NAME,
       c.DATA_TYPE,
       c.COLUMN_TYPE,
       COALESCE(c.CHARACTER_SET_NAME, ''),
       COALESCE(c.COLLATION_NAME, ''),
       COALESCE(c.COLUMN_COMMENT, ''),
       c.IS_NULLABLE = 'NO',
       c.COLUMN_DEFAULT IS NOT NULL OR c.EXTRA LIKE '%auto_increment%',
       EXISTS (
           SELECT 1 FROM information_schema.STATISTICS s
            WHERE s.TABLE_SCHEMA = c.TABLE_SCHEMA
              AND s.TABLE_NAME = c.TABLE_NAME
              AND s.COLUMN_NAME = c.COLUMN_NAME
              AND s.INDEX_NAME = 'PRIMARY'
       ),
       c.COLUMN_KEY = 'UNI' OR EXISTS (
           SELECT 1 FROM information_schema.STATISTICS s
            WHERE s.TABLE_SCHEMA = c.TABLE_SCHEMA
              AND s.TABLE_NAME = c.TABLE_NAME
              AND s.COLUMN_NAME = c.COLUMN_NAME
              AND s.NON_UNIQUE = 0
              AND s.INDEX_NAME <> 'PRIMARY'
       )
  FROM information_schema.COLUMNS c
 WHERE c.TABLE_SCHEMA = DATABASE()
   AND c.TABLE_NAME = ?
 ORDER BY c.ORDINAL_POSITION`
	rows, err := q.QueryContext(ctx, query, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := map[string]columnInfo{}
	for rows.Next() {
		var name, dataType, colType string
		var info columnInfo
		if err := rows.Scan(&name, &dataType, &colType, &info.charset, &info.collation, &info.comment, &info.notNull, &info.dflt, &info.pk, &info.unique); err != nil {
			return nil, err
		}
		info.declared = colType
		info.typ, info.rawType = normalizeMySQLType(dataType, colType)
		cols[name] = info
	}
	return cols, rows.Err()
}

func normalizeMySQLType(dataType, colType string) (typ, raw string) {
	dt := strings.ToLower(strings.TrimSpace(dataType))
	ct := strings.ToLower(strings.TrimSpace(colType))
	switch {
	case ct == "tinyint(1)" || dt == "bool" || dt == "boolean":
		return "TINYINT(1)", "TINYINT(1)"
	case dt == "bigint":
		return "BIGINT", "BIGINT"
	case dt == "double":
		return "DOUBLE", "DOUBLE"
	case dt == "datetime":
		return "DATETIME(6)", "DATETIME(6)"
	case dt == "longblob":
		return "LONGBLOB", "LONGBLOB"
	case ct == "varchar(255)":
		return "LONGTEXT", "VARCHAR(255)"
	case dt == "longtext":
		return "LONGTEXT", "LONGTEXT"
	}
	up := strings.ToUpper(colType)
	return up, up
}

func (mysql) madeIndexes(ctx context.Context, q querier, table string) ([]string, error) {
	const query = `
SELECT DISTINCT INDEX_NAME
  FROM information_schema.STATISTICS
 WHERE TABLE_SCHEMA = DATABASE()
   AND TABLE_NAME = ?
   AND INDEX_NAME <> 'PRIMARY'
 ORDER BY INDEX_NAME`
	rows, err := q.QueryContext(ctx, query, table)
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

func (mysql) hasUniquePair(ctx context.Context, q querier, table, colA, colB string) (bool, error) {
	const query = `
SELECT INDEX_NAME, COALESCE(COLUMN_NAME, '')
  FROM information_schema.STATISTICS
 WHERE TABLE_SCHEMA = DATABASE()
   AND TABLE_NAME = ?
   AND NON_UNIQUE = 0
 ORDER BY INDEX_NAME, SEQ_IN_INDEX`
	rows, err := q.QueryContext(ctx, query, table)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	colsByIdx := map[string][]string{}
	for rows.Next() {
		var idx, col string
		if err := rows.Scan(&idx, &col); err != nil {
			return false, err
		}
		colsByIdx[idx] = append(colsByIdx[idx], col)
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	for _, cols := range colsByIdx {
		if (cols[0] == colA && len(cols) == 2 && cols[1] == colB) || (cols[0] == colB && len(cols) == 2 && cols[1] == colA) {
			return true, nil
		}
	}
	return false, nil
}

func (mysql) foreignKeys(ctx context.Context, q querier, table string) (map[string][]foreignKeyInfo, error) {
	const query = `
SELECT k.CONSTRAINT_NAME,
       k.COLUMN_NAME,
       k.REFERENCED_TABLE_NAME,
       COALESCE(k.REFERENCED_COLUMN_NAME, ''),
       COALESCE(r.DELETE_RULE, 'NO ACTION')
  FROM information_schema.KEY_COLUMN_USAGE AS k
  LEFT JOIN information_schema.REFERENTIAL_CONSTRAINTS AS r
    ON r.CONSTRAINT_SCHEMA = k.TABLE_SCHEMA
   AND r.TABLE_NAME = k.TABLE_NAME
   AND r.CONSTRAINT_NAME = k.CONSTRAINT_NAME
 WHERE k.TABLE_SCHEMA = DATABASE()
   AND k.TABLE_NAME = ?
   AND k.REFERENCED_TABLE_NAME IS NOT NULL
 ORDER BY k.CONSTRAINT_NAME`
	rows, err := q.QueryContext(ctx, query, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	fks := map[string][]foreignKeyInfo{}
	for rows.Next() {
		var conName, col, target, refCol, delRule string
		if err := rows.Scan(&conName, &col, &target, &refCol, &delRule); err != nil {
			return nil, err
		}
		fks[col] = append(fks[col], foreignKeyInfo{
			name:     conName,
			target:   target,
			column:   refCol,
			onDelete: strings.ToUpper(strings.TrimSpace(delRule)),
		})
	}
	return fks, rows.Err()
}

func (mysql) foreignKeyViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "Error 1451") ||
		strings.Contains(msg, "Error 1452") ||
		strings.Contains(msg, "a foreign key constraint fails")
}

func (mysql) index(ctx context.Context, q querier, name string) (indexInfo, bool, error) {
	var info indexInfo
	const query = `
SELECT TABLE_NAME,
       NON_UNIQUE = 0,
       COALESCE(COLUMN_NAME, '')
  FROM information_schema.STATISTICS
 WHERE TABLE_SCHEMA = DATABASE()
   AND INDEX_NAME = ?
   AND INDEX_NAME <> 'PRIMARY'
 ORDER BY SEQ_IN_INDEX`
	rows, err := q.QueryContext(ctx, query, name)
	if err != nil {
		return info, false, err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var col string
		if err := rows.Scan(&info.table, &info.unique, &col); err != nil {
			return info, false, err
		}
		if col == "" {
			info.partial = true
		}
		info.columns = append(info.columns, col)
		found = true
	}
	return info, found, rows.Err()
}

func (mysql) uniqueColumn(err error, table string) (string, bool) {
	if err == nil {
		return "", false
	}
	msg := err.Error()
	if !strings.Contains(msg, "Error 1062") && !strings.Contains(msg, "Duplicate entry") {
		return "", false
	}
	// MySQL 8 formats key as 'table.table_col_unique' or 'table_col_unique'.
	prefix := table + "_"
	const suffix = "_unique'"
	if i := strings.LastIndex(msg, prefix); i >= 0 {
		rest := msg[i+len(prefix):]
		if j := strings.Index(rest, suffix); j > 0 {
			return rest[:j], true
		}
	}
	return "", false
}

func (mysql) busy(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "Error 1205") ||
		strings.Contains(msg, "Error 1213") ||
		strings.Contains(msg, "Error 1040") ||
		strings.Contains(msg, "Lock wait timeout exceeded") ||
		strings.Contains(msg, "Deadlock found")
}

func (mysql) settingsProblem(context.Context, *sql.DB, string, bool) error {
	return nil
}

func (mysql) outsideTx(ctx context.Context, conn *sql.Conn) bool {
	var inTx int
	if err := conn.QueryRowContext(ctx, "SELECT @@in_transaction").Scan(&inTx); err != nil {
		return false
	}
	return inTx == 0
}

func (mysql) dsn(url string) (dsn, file string, memory bool, notes []string, err error) {
	dsn = url
	if strings.HasPrefix(url, "mysql://") {
		u, err := neturl.Parse(url)
		if err != nil || u.Host == "" {
			return "", "", false, nil, fmt.Errorf("DB_URL %s is not a valid MySQL URL; write it like mysql://user:pass@127.0.0.1:3306/dbname.", redactURL(url))
		}
		user := ""
		if u.User != nil {
			uname := u.User.Username()
			if pass, hasPass := u.User.Password(); hasPass {
				user = uname + ":" + pass + "@"
			} else {
				user = uname + "@"
			}
		}
		q := ""
		if u.RawQuery != "" {
			q = "?" + u.RawQuery
		}
		dsn = user + "tcp(" + u.Host + ")" + u.Path + q
	}
	base, query, _ := strings.Cut(dsn, "?")
	vals, _ := neturl.ParseQuery(query)
	if vals == nil {
		vals = neturl.Values{}
	}
	vals.Set("parseTime", "true")
	vals.Set("loc", "UTC")
	vals.Set("multiStatements", "false")
	if vals.Get("innodb_lock_wait_timeout") == "" {
		vals.Set("innodb_lock_wait_timeout", "5")
	}
	return base + "?" + vals.Encode(), "", false, nil, nil
}

func (mysql) readOnly(string) bool { return false }

func (mysql) cannotWrite(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "Error 1290") ||
		strings.Contains(msg, "Error 1836") ||
		strings.Contains(msg, "--read-only")
}

func (mysql) probeWrite(ctx context.Context, q querier) error {
	var ro int
	if err := q.QueryRowContext(ctx, "SELECT @@read_only OR @@super_read_only").Scan(&ro); err != nil {
		return err
	}
	if ro != 0 {
		return errors.New("Error 1290: The MySQL server is running with the --read-only option")
	}
	return nil
}

var mysqlLikeEscapes = strings.NewReplacer(`!`, `!!`, `%`, `!%`, `_`, `!_`)

func (d mysql) contains(name string, n int) string {
	return "LOWER(" + d.quote(name) + ") LIKE LOWER(" + d.placeholder(n) + ") ESCAPE '!'"
}

func (mysql) containsText(s string) string {
	return "%" + mysqlLikeEscapes.Replace(s) + "%"
}

func (mysql) supportsReturning() bool { return false }

func (mysql) supportsPartialUniqueIndex() bool { return false }

func (mysql) migrateLock(ctx context.Context, db *sql.DB, _ *sql.Tx) (func(), error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	var got sql.NullInt64
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK('warp_migrate', 30)").Scan(&got); err != nil {
		conn.Close()
		return nil, err
	}
	if !got.Valid || got.Int64 != 1 {
		conn.Close()
		return nil, errors.New("Error 1205: Lock wait timeout exceeded; try restarting transaction")
	}
	return func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		conn.ExecContext(c, "DO RELEASE_LOCK('warp_migrate')")
		conn.Close()
	}, nil
}

func (d mysql) dropIndexSQL(table, name string) string {
	return "DROP INDEX " + d.quote(name) + " ON " + d.quote(table)
}

func (mysql) forUpdate() string { return " FOR UPDATE" }

func (mysql) forShare() string { return " FOR SHARE" }

func (m mysql) addForeignKey(ctx context.Context, q querier, table, column, target string) error {
	_, err := q.ExecContext(ctx, "ALTER TABLE "+m.quote(table)+" ADD CONSTRAINT "+m.quote(table+"_"+column+"_fkey")+" FOREIGN KEY ("+m.quote(column)+") REFERENCES "+m.quote(target)+" ("+m.quote("id")+") ON DELETE RESTRICT")
	return err
}

func (mysql) altersConstraints() bool { return true }

// deletedFlagDef is the MySQL generated column definition for soft-delete
// unique indexes: 0 while the record lives, NULL once deleted_at is set, so
// (col, 0) is unique among live rows and (col, NULL) lets any number of
// soft-deleted rows share a value.
func (d mysql) deletedFlagDef() string {
	return d.quote(deletedFlagColumn) + " TINYINT AS (CASE WHEN " + d.quote("deleted_at") + " IS NULL THEN 0 ELSE NULL END) VIRTUAL"
}

func (mysql) inlineReferences() bool { return false }

func (m mysql) softColumns() []namedColumn {
	return []namedColumn{{deletedFlagColumn, m.deletedFlagDef()}}
}

// typeMatches takes LONGTEXT for a text field, which a column of text over
// 255 characters is, except for a unique one, which MySQL indexes only as
// VARCHAR(255).
func (m mysql) typeMatches(c *column, info columnInfo) bool {
	if c.kind == kindText && c.unique && strings.EqualFold(info.rawType, "LONGTEXT") {
		return false
	}
	return strings.EqualFold(info.typ, m.columnType(c)) || (c.kind == kindText && strings.EqualFold(info.typ, "LONGTEXT"))
}

func (m mysql) columnRefusal(t *table, c *column, info columnInfo) error {
	if c.kind == kindText && c.unique && strings.EqualFold(info.rawType, "LONGTEXT") {
		nullDef := " NOT NULL DEFAULT ''"
		if c.null {
			nullDef = ""
		}
		return fmt.Errorf("table %s has column %s as LONGTEXT, and %s is unique, which MySQL indexes on VARCHAR(255); shorten any value over 255 characters and run ALTER TABLE %s MODIFY %s VARCHAR(255) COLLATE utf8mb4_0900_bin%s; or remove unique.",
			t.name, c.name, c.field, m.quote(t.name), m.quote(c.name), nullDef)
	}
	if !m.typeMatches(c, info) {
		return typeRefusal(t, c, info, m.columnType(c))
	}
	if _, _, differs := m.collationDiff(c, info); differs {
		return fmt.Errorf("table %s has column %s with collation %s, and Warp needs utf8mb4_0900_bin; run ALTER TABLE %s CONVERT TO CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_bin; before starting.",
			t.name, c.name, info.collation, m.quote(t.name))
	}
	return nil
}

func (mysql) collationDiff(c *column, info columnInfo) (string, string, bool) {
	if c.kind == kindText && info.collation != "" && !strings.EqualFold(info.collation, "utf8mb4_0900_bin") {
		return "COLLATE " + info.collation, "COLLATE utf8mb4_0900_bin", true
	}
	return "", "", false
}

func (m mysql) renameTableSQL(from, to string) string {
	return "RENAME TABLE " + m.quote(from) + " TO " + m.quote(to)
}

func (mysql) ddlInTransaction() bool { return false }

func (m mysql) dropForeignKeyClause(name string) string { return "DROP FOREIGN KEY " + m.quote(name) }

func (mysql) rowidColumn(columnInfo, int) bool { return false }

func (m mysql) dropNotNullSQL(table, col, decl string, info columnInfo) string {
	return "ALTER TABLE " + m.quote(table) + " MODIFY COLUMN " + m.quote(col) + " " + mysqlColumnDef(decl, info, "NULL")
}

// columnNote: a comment with a backslash cannot be written back as it was.
func (mysql) columnNote(info columnInfo) string {
	if strings.Contains(info.comment, `\`) {
		return " (and re-add its comment)"
	}
	return ""
}

func (m mysql) setDefaultSQL(table, col, base, decl string, info columnInfo) (string, bool) {
	jt, c := m.quote(table), m.quote(col)
	switch base {
	case "TINYTEXT", "TEXT", "MEDIUMTEXT", "LONGTEXT":
		return fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s %s", jt, c, mysqlColumnDef(decl, info, "NOT NULL DEFAULT ('')")), true
	case "TINYBLOB", "BLOB", "MEDIUMBLOB", "LONGBLOB":
		return fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s %s", jt, c, mysqlColumnDef(decl, info, "NOT NULL DEFAULT (_binary'')")), true
	case "JSON":
		return fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s %s", jt, c, mysqlColumnDef(decl, info, "NOT NULL DEFAULT ('{}')")), true
	case "VARCHAR", "CHAR":
		return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT ''", jt, c), true
	case "VARBINARY", "BINARY":
		return fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s %s", jt, c, mysqlColumnDef(decl, info, "NOT NULL DEFAULT (_binary'')")), true
	case "TINYINT", "SMALLINT", "MEDIUMINT", "INT", "INTEGER", "BIGINT", "FLOAT", "DOUBLE", "DOUBLE PRECISION", "REAL", "DECIMAL", "DEC", "NUMERIC":
		return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT 0", jt, c), true
	case "BOOL", "BOOLEAN":
		return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT 0", jt, c), true
	case "DATETIME":
		return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT '0001-01-01 00:00:00.000000'", jt, c), true
	case "DATE":
		return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT '0001-01-01'", jt, c), true
	case "TIME":
		return fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT '00:00:00'", jt, c), true
	}
	return "", false
}

// mysqlColumnDef is a column's definition as MODIFY COLUMN writes it anew:
// its declared type, character set and collation, tail, and its comment.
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

func (mysql) readOnlyTx() bool { return true }

// rebuildBlockers: nothing, since addForeignKey alters the table in place.
func (mysql) rebuildBlockers(context.Context, querier, string) ([]string, error) { return nil, nil }

func (m mysql) joinTableSQL(jt, colA, tableA, colB, tableB string) string {
	typ := m.columnType(&column{kind: kindInteger})
	return "CREATE TABLE IF NOT EXISTS " + m.quote(jt) + " (" +
		m.quote(colA) + " " + typ + " NOT NULL, " +
		m.quote(colB) + " " + typ + " NOT NULL, " +
		"UNIQUE KEY " + m.quote(jt+"_unique") + " (" + m.quote(colA) + ", " + m.quote(colB) + "), " +
		"FOREIGN KEY (" + m.quote(colA) + ") REFERENCES " + m.quote(tableA) + " (" + m.quote("id") + ") ON DELETE CASCADE, " +
		"FOREIGN KEY (" + m.quote(colB) + ") REFERENCES " + m.quote(tableB) + " (" + m.quote("id") + ") ON DELETE CASCADE" +
		")" + m.tableOptions()
}

func (mysql) setForeignKeys(context.Context, *sql.Conn, bool) error { return nil }

func (mysql) brokenForeignKey(context.Context, querier) (string, error) { return "", nil }
