package data

import (
	"reflect"
	"slices"
	"time"
)

// SoftRecord is what a model embeds, by value, in place of Record when Delete
// should mark a record deleted rather than remove its row. DeletedAt is nil
// while the record lives, and set by Delete in UTC; a soft-deleted record is
// hidden from Get, First, Count, List, All and Update, and its unique values
// may be taken by a new record.
type SoftRecord struct {
	Record
	DeletedAt *time.Time `json:"deleted_at,omitempty" warp:"readonly"`
}

var softRecordType = reflect.TypeFor[SoftRecord]()

const deletedFlagColumn = "deleted_flag"

// deletedFlagSQL is the MySQL generated column definition for soft-delete
// unique indexes: 0 while the record lives, NULL once deleted_at is set, so
// (col, 0) is unique among live rows and (col, NULL) lets any number of
// soft-deleted rows share a value.
func (d mysql) deletedFlagDef() string {
	return d.quote(deletedFlagColumn) + " TINYINT AS (CASE WHEN " + d.quote("deleted_at") + " IS NULL THEN 0 ELSE NULL END) VIRTUAL"
}

// isOwnUniqueIndex reports whether info is the unique index Warp makes for col
// on table t under dialect d.
func (t *table) isOwnUniqueIndex(d dialect, info indexInfo, col string) bool {
	if info.table != t.name || !info.unique {
		return false
	}
	if !t.soft {
		return !info.partial && slices.Equal(info.columns, []string{col})
	}
	if !d.supportsPartialUniqueIndex() { // MySQL uses (col, deleted_flag)
		return !info.partial && slices.Equal(info.columns, []string{col, deletedFlagColumn})
	}
	return info.partial && slices.Equal(info.columns, []string{col})
}

// isOwnEarlierUniqueIndex reports whether info is a single-column non-partial
// unique index Warp made for col before table t became a SoftRecord.
func (t *table) isOwnEarlierUniqueIndex(info indexInfo, col string) bool {
	return t.soft && info.table == t.name && info.unique && !info.partial && slices.Equal(info.columns, []string{col})
}

// ownUniqueColumn reports the column name if name and info are a unique index
// Warp made on table t under dialect d.
func (t *table) ownUniqueColumn(d dialect, name string, info indexInfo) (string, bool) {
	if !info.unique || len(info.columns) == 0 {
		return "", false
	}
	col := info.columns[0]
	if name != t.name+"_"+col+"_unique" {
		return "", false
	}
	if !t.soft {
		if info.partial || len(info.columns) != 1 {
			return "", false
		}
		return col, true
	}
	if !d.supportsPartialUniqueIndex() {
		if info.partial || !slices.Equal(info.columns, []string{col, deletedFlagColumn}) {
			return "", false
		}
		return col, true
	}
	if !info.partial || len(info.columns) != 1 {
		return "", false
	}
	return col, true
}
