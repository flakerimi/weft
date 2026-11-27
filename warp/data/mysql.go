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

func (mysql) columnType(k kind) string {
	switch k {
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
	return "VARCHAR(255)"
}

func (mysql) zero(k kind) string {
	switch k {
	case kindInteger, kindBool, kindReal:
		return "0"
	case kindBlob:
		return "(_binary'')"
	case kindTime:
		return "'0001-01-01 00:00:00.000000'"
	}
	return "''"
}

func (mysql) idColumn() string {
	return "BIGINT AUTO_INCREMENT PRIMARY KEY"
}

const mysqlTimeLayout = "2006-01-02 15:04:05.000000"

func (mysql) timeValue(t time.Time) any {
	return t.UTC().Format(mysqlTimeLayout)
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
SELECT COLUMN_NAME,
       DATA_TYPE,
       COLUMN_TYPE,
       IS_NULLABLE = 'NO',
       COLUMN_DEFAULT IS NOT NULL OR EXTRA LIKE '%auto_increment%',
       COLUMN_KEY = 'PRI'
  FROM information_schema.COLUMNS
 WHERE TABLE_SCHEMA = DATABASE()
   AND TABLE_NAME = ?
 ORDER BY ORDINAL_POSITION`
	rows, err := q.QueryContext(ctx, query, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := map[string]columnInfo{}
	for rows.Next() {
		var name, dataType, colType string
		var info columnInfo
		if err := rows.Scan(&name, &dataType, &colType, &info.notNull, &info.dflt, &info.pk); err != nil {
			return nil, err
		}
		info.typ = normalizeMySQLType(dataType, colType)
		cols[name] = info
	}
	return cols, rows.Err()
}

func normalizeMySQLType(dataType, colType string) string {
	dt := strings.ToLower(strings.TrimSpace(dataType))
	ct := strings.ToLower(strings.TrimSpace(colType))
	switch {
	case ct == "tinyint(1)" || dt == "bool" || dt == "boolean":
		return "TINYINT(1)"
	case dt == "bigint" || dt == "int" || dt == "integer" || dt == "smallint" || dt == "mediumint" || dt == "tinyint":
		return "BIGINT"
	case dt == "double" || dt == "float" || dt == "real" || dt == "decimal" || dt == "numeric":
		return "DOUBLE"
	case dt == "datetime" || dt == "timestamp":
		return "DATETIME(6)"
	case dt == "longblob" || dt == "blob" || dt == "mediumblob" || dt == "tinyblob" || dt == "varbinary" || dt == "binary":
		return "LONGBLOB"
	case dt == "varchar" || dt == "text" || dt == "longtext" || dt == "mediumtext" || dt == "tinytext" || dt == "char":
		return "VARCHAR(255)"
	}
	return strings.ToUpper(colType)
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

func (mysql) dsn(url string) (dsn, file string, memory bool, notes []string) {
	dsn = url
	if rest, ok := strings.CutPrefix(url, "mysql://"); ok {
		if u, err := neturl.Parse(url); err == nil && u.Host != "" {
			user := ""
			if u.User != nil {
				user = u.User.String() + "@"
			}
			q := ""
			if u.RawQuery != "" {
				q = "?" + u.RawQuery
			}
			dsn = user + "tcp(" + u.Host + ")" + u.Path + q
		} else {
			dsn = rest
		}
	}
	base, query, _ := strings.Cut(dsn, "?")
	vals, _ := neturl.ParseQuery(query)
	if vals == nil {
		vals = neturl.Values{}
	}
	vals.Set("parseTime", "true")
	vals.Set("loc", "UTC")
	vals.Set("multiStatements", "false")
	if vals.Get("collation") == "" {
		vals.Set("collation", "utf8mb4_bin")
	}
	return base + "?" + vals.Encode(), "", false, nil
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

func (d mysql) contains(name string, n int) string {
	return "LOWER(" + d.quote(name) + ") LIKE LOWER(" + d.placeholder(n) + `) ESCAPE '\\'`
}

func (mysql) containsText(s string) string {
	return "%" + likeEscapes.Replace(s) + "%"
}

func (mysql) supportsReturning() bool { return false }

func (d mysql) dropIndexSQL(table, name string) string {
	return "DROP INDEX " + d.quote(name) + " ON " + d.quote(table)
}
