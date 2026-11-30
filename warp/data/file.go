package data

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flakerimi/weft/warp"
)

const filesTable = "_warp_files"

// DefaultMaxFileSize is the default upload size limit (10 MiB) when neither
// the field's max= nor STORAGE_MAX_MB is set.
const DefaultMaxFileSize int64 = 10 << 20

// File is an uploaded file attached to a record's *data.File field.
// On write, a request sends {"id": n} (from POST /api/files/<table>/<field>) or
// null; on read, the store populates ID, Name, Type, Size and URL
// (/api/files/<table>/<id>/<field>).
type File struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
	URL  string `json:"url,omitempty"`
}

// FileFieldDescribe describes a *data.File field's format ("image" or "file"),
// accepted MIME types, max size in bytes, and upload path, for warp.Describe.
func FileFieldDescribe(owner reflect.Type, sf reflect.StructField) (format, accept string, maxBytes int64, upload string, ok bool) {
	if sf.Type != filePtrType && sf.Type != fileValType {
		return "", "", 0, "", false
	}
	spec, mistakes := parseFileTag(owner.Name()+"."+sf.Name, sf.Tag.Get("data"))
	if !spec.isFile || len(mistakes) > 0 {
		return "", "", 0, "", false
	}
	jsonKey, _, _ := strings.Cut(sf.Tag.Get("json"), ",")
	fileInfoMu.Lock()
	tableName := fileTableByModel[owner]
	defaultMax := fileDefaultMax
	fileInfoMu.Unlock()
	if spec.kind == "image" {
		format = "image"
		accept = strings.Join(imageMimeTypes, ",")
	} else {
		format = "file"
		accept = strings.Join(spec.accept, ",")
	}
	maxBytes = spec.maxBytes
	if maxBytes <= 0 {
		maxBytes = defaultMax
	}
	if tableName != "" && jsonKey != "" {
		upload = "/api/files/" + tableName + "/" + jsonKey
	}
	return format, accept, maxBytes, upload, true
}

func init() {
	warp.RegisterFileDescriber(FileFieldDescribe)
}

// FileStore is the disk storage backend provided by storage.Module() through
// warp.Provide.
type FileStore interface {
	Save(ctx context.Context, r io.Reader) (key, sha256 string, size int64, err error)
	Open(key string) (io.ReadSeekCloser, error)
	Remove(key string) error
}

// FileMaxSizer is an optional interface a FileStore can implement to report
// the configured STORAGE_MAX_MB limit in bytes.
type FileMaxSizer interface {
	MaxBytes() int64
}

var (
	filePtrType = reflect.TypeFor[*File]()
	fileValType = reflect.TypeFor[File]()

	imageMimeTypes = []string{
		"image/png",
		"image/jpeg",
		"image/gif",
		"image/webp",
	}
)

// fileSpec holds the parsed data:"image,..." or data:"file,..." rules on a
// *data.File column.
type fileSpec struct {
	isFile   bool
	kind     string   // "image" or "file"
	accept   []string // allowed MIME patterns; for "image", imageMimeTypes
	maxBytes int64    // from max=5MB; 0 when unset (uses STORAGE_MAX_MB)
	public   bool     // public tag option
}

// parseFileTag parses a data:"image,max=5MB,public" or
// data:"file,accept=application/pdf,max=20MB,public" tag on a *data.File field.
func parseFileTag(fieldLabel, tag string) (fileSpec, []string) {
	var spec fileSpec
	var mistakes []string
	if strings.TrimSpace(tag) == "" {
		mistakes = append(mistakes, fmt.Sprintf("%s is a *data.File with no data tag; tag it data:\"image\" or data:\"file\".", fieldLabel))
		return spec, mistakes
	}
	parts := strings.Split(tag, ",")
	first := strings.TrimSpace(parts[0])
	switch first {
	case "image":
		spec.isFile = true
		spec.kind = "image"
		spec.accept = slices.Clone(imageMimeTypes)
	case "file":
		spec.isFile = true
		spec.kind = "file"
	default:
		mistakes = append(mistakes, fmt.Sprintf("%s is a *data.File tagged data:%q; start the data tag with image or file, such as data:\"image,max=5MB\".", fieldLabel, tag))
		return spec, mistakes
	}
	for _, raw := range parts[1:] {
		part := strings.TrimSpace(raw)
		if part == "" {
			continue
		}
		switch {
		case part == "public":
			spec.public = true
		case strings.HasPrefix(part, "max="):
			val := strings.TrimPrefix(part, "max=")
			n, ok := parseByteSize(val)
			if !ok || n <= 0 {
				mistakes = append(mistakes, fmt.Sprintf("%s has %q in data:%q; write max= with a positive size in KB or MB, such as max=5MB.", fieldLabel, part, tag))
				continue
			}
			spec.maxBytes = n
		case strings.HasPrefix(part, "accept="):
			if spec.kind == "image" {
				mistakes = append(mistakes, fmt.Sprintf("%s is an image field and has %q; an image field accepts PNG, JPEG, GIF and WebP, so remove accept= or use data:\"file,...\".", fieldLabel, part))
				continue
			}
			val := strings.TrimSpace(strings.TrimPrefix(part, "accept="))
			if val == "" {
				mistakes = append(mistakes, fmt.Sprintf("%s has empty accept= in data:%q; give a MIME type such as accept=application/pdf.", fieldLabel, tag))
				continue
			}
			for item := range strings.SplitSeq(val, "|") {
				item = strings.ToLower(strings.TrimSpace(item))
				if item != "" {
					spec.accept = append(spec.accept, item)
				}
			}
		default:
			mistakes = append(mistakes, fmt.Sprintf("%s has %q in data:%q; use max=, public, or (on a file field) accept=.", fieldLabel, part, tag))
		}
	}
	return spec, mistakes
}

// parseByteSize parses "5MB", "500KB", "1048576", or "20B" into bytes.
func parseByteSize(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	upper := strings.ToUpper(s)
	mult := int64(1)
	switch {
	case strings.HasSuffix(upper, "MB"):
		mult = 1 << 20
		s = strings.TrimSpace(s[:len(s)-2])
	case strings.HasSuffix(upper, "KB"):
		mult = 1 << 10
		s = strings.TrimSpace(s[:len(s)-2])
	case strings.HasSuffix(upper, "B"):
		s = strings.TrimSpace(s[:len(s)-1])
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 || n > (1<<62)/mult {
		return 0, false
	}
	return n * mult, true
}

// matchesAccept reports whether sniffed (from http.DetectContentType, e.g.
// "image/png" or "text/plain; charset=utf-8") is allowed by spec.
func (spec fileSpec) matchesAccept(sniffed string) (baseMime string, ok bool) {
	baseMime, _, err := mime.ParseMediaType(sniffed)
	if err != nil || baseMime == "" {
		baseMime = strings.ToLower(strings.TrimSpace(sniffed))
		if i := strings.IndexByte(baseMime, ';'); i >= 0 {
			baseMime = strings.TrimSpace(baseMime[:i])
		}
	}
	if spec.kind == "image" {
		return baseMime, slices.Contains(imageMimeTypes, baseMime)
	}
	if len(spec.accept) == 0 {
		return baseMime, true
	}
	for _, pat := range spec.accept {
		if pat == "*/*" || pat == "*" || pat == baseMime {
			return baseMime, true
		}
		if strings.HasSuffix(pat, "/*") && strings.HasPrefix(baseMime, pat[:len(pat)-1]) {
			return baseMime, true
		}
	}
	return baseMime, false
}

// filesTableCreateSQL returns the CREATE TABLE statement for _warp_files on dialect d.
func filesTableCreateSQL(d dialect) string {
	intCol := &column{kind: kindInteger}
	textCol := &column{kind: kindText}
	uniqueKeyCol := &column{name: "key", kind: kindText, unique: true, max: 64}
	timeCol := &column{name: "created_at", kind: kindTime}
	return "CREATE TABLE IF NOT EXISTS " + d.quote(filesTable) + " (" +
		d.quote("id") + " " + d.idColumn() + ", " +
		d.quote("key") + " " + d.columnType(uniqueKeyCol) + d.columnCollate(uniqueKeyCol) + " NOT NULL UNIQUE, " +
		d.quote("name") + " " + d.columnType(textCol) + d.columnCollate(textCol) + " NOT NULL, " +
		d.quote("type") + " " + d.columnType(textCol) + d.columnCollate(textCol) + " NOT NULL, " +
		d.quote("size") + " " + d.columnType(intCol) + " NOT NULL, " +
		d.quote("sha256") + " " + d.columnType(textCol) + d.columnCollate(textCol) + " NOT NULL, " +
		d.quote("status") + " " + d.columnType(textCol) + d.columnCollate(textCol) + " NOT NULL, " +
		d.quote("owner_table") + " " + d.columnType(textCol) + d.columnCollate(textCol) + " NOT NULL, " +
		d.quote("owner_id") + " " + d.columnType(intCol) + ", " +
		d.quote("owner_field") + " " + d.columnType(textCol) + d.columnCollate(textCol) + " NOT NULL, " +
		d.quote("created_by") + " " + d.columnType(intCol) + ", " +
		d.quote("created_at") + " " + d.columnType(timeCol) + " NOT NULL" +
		")" + d.tableOptions()
}

// tablesHaveFiles reports whether any table in tables has a *data.File column.
func tablesHaveFiles(tables []*table) bool {
	for _, t := range tables {
		if t.hasFiles() {
			return true
		}
	}
	return false
}

func (t *table) hasFiles() bool {
	for _, c := range t.cols {
		if c.file.isFile {
			return true
		}
	}
	return false
}

// UserIDFunc returns the signed-in user's ID from ctx when auth is active.
// warp/auth registers it at init so warp/data does not import warp/auth.
var currentUserID func(ctx context.Context) (int64, bool)

// RegisterUserIDLookup registers the function warp/data uses to read the
// signed-in user's ID from a request context.
func RegisterUserIDLookup(fn func(ctx context.Context) (int64, bool)) {
	currentUserID = fn
}

type fileRow struct {
	id         int64
	key        string
	name       string
	typ        string
	size       int64
	sha256     string
	status     string
	ownerTable string
	ownerID    sql.NullInt64
	ownerField string
	createdBy  sql.NullInt64
	createdAt  time.Time
}

// SweepPendingFiles removes pending files in _warp_files created more than
// maxAge before db.Now(), deleting both their rows and their disk bytes via fs.
func SweepPendingFiles(ctx context.Context, db *DB, fs FileStore, maxAge time.Duration) error {
	if db == nil || fs == nil {
		return nil
	}
	conn, d := db.handle()
	if conn == nil {
		return nil
	}
	have, err := d.columns(ctx, conn, filesTable)
	if err != nil || len(have) == 0 {
		return err
	}
	cutoff := d.timeValue(db.Now().Add(-maxAge))
	selSQL := "SELECT " + d.quote("id") + ", " + d.quote("key") +
		" FROM " + d.quote(filesTable) +
		" WHERE " + d.quote("status") + " = " + d.placeholder(1) +
		" AND " + d.quote("created_at") + " < " + d.placeholder(2)
	rows, err := conn.QueryContext(ctx, selSQL, "pending", cutoff)
	if err != nil {
		return unavailable(ctx, d, err)
	}
	type deadFile struct {
		id  int64
		key string
	}
	var dead []deadFile
	for rows.Next() {
		var df deadFile
		if err := rows.Scan(&df.id, &df.key); err != nil {
			rows.Close()
			return err
		}
		dead = append(dead, df)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	delSQL := "DELETE FROM " + d.quote(filesTable) +
		" WHERE " + d.quote("id") + " = " + d.placeholder(1) +
		" AND " + d.quote("status") + " = " + d.placeholder(2)
	for _, df := range dead {
		res, err := conn.ExecContext(ctx, delSQL, df.id, "pending")
		if err != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n > 0 {
			_ = fs.Remove(df.key)
		}
	}
	return nil
}

// loadFiles populates every *data.File column on items in batch and sets
// URL to /api/files/<table>/<id>/<field>.
func (t *table) loadFiles(ctx context.Context, q querier, d dialect, items []reflect.Value) error {
	if !t.hasFiles() || len(items) == 0 {
		return nil
	}
	var fileCols []*column
	for _, c := range t.cols {
		if c.file.isFile {
			fileCols = append(fileCols, c)
		}
	}
	var ids []int64
	seen := map[int64]bool{}
	for _, rv := range items {
		for _, c := range fileCols {
			fv := rv.FieldByIndex(c.index)
			if !fv.IsNil() {
				id := fv.Elem().FieldByName("ID").Int()
				if id > 0 && !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	marks := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		marks[i] = d.placeholder(i + 1)
		args[i] = id
	}
	sqlText := "SELECT " + d.quote("id") + ", " + d.quote("name") + ", " + d.quote("type") + ", " + d.quote("size") +
		" FROM " + d.quote(filesTable) +
		" WHERE " + d.quote("id") + " IN (" + strings.Join(marks, ", ") + ")"
	rows, err := q.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return unavailable(ctx, d, err)
	}
	defer rows.Close()
	byID := make(map[int64]File, len(ids))
	for rows.Next() {
		var f File
		if err := rows.Scan(&f.ID, &f.Name, &f.Type, &f.Size); err != nil {
			return unavailable(ctx, d, err)
		}
		byID[f.ID] = f
	}
	if err := rows.Err(); err != nil {
		return unavailable(ctx, d, err)
	}
	for _, rv := range items {
		recID := rv.FieldByIndex(t.record).FieldByName("ID").Int()
		for _, c := range fileCols {
			fv := rv.FieldByIndex(c.index)
			if fv.IsNil() {
				continue
			}
			id := fv.Elem().FieldByName("ID").Int()
			if loaded, ok := byID[id]; ok {
				loaded.URL = fmt.Sprintf("/api/files/%s/%d/%s", t.name, recID, c.name)
				fv.Set(reflect.ValueOf(&loaded))
			} else {
				fv.SetZero()
			}
		}
	}
	return nil
}

// validatePendingFiles checks that every non-nil *data.File column in cols on rv
// has a positive ID (and no extra client-supplied fields if sent over HTTP) and
// refers to a pending row in _warp_files for this table, field, and user (when
// auth is active on the request). It locks the _warp_files row FOR UPDATE when
// inTx is true.
func (t *table) validatePendingFiles(ctx context.Context, db *DB, q querier, d dialect, rv reflect.Value, cols []*column, update bool, existingFileIDs map[string]int64) error {
	authListed := db.app != nil && db.app.HasModule("auth")
	var reqUserID int64
	var hasReqUser bool
	if currentUserID != nil {
		reqUserID, hasReqUser = currentUserID(ctx)
	}
	hasHTTPReq := warp.Request(ctx) != nil

	for _, c := range t.cols {
		if !c.file.isFile {
			continue
		}
		if update && !slices.Contains(cols, c) {
			continue
		}
		fv := rv.FieldByIndex(c.index)
		if fv.IsNil() {
			continue
		}
		f := fv.Interface().(*File)
		if f.ID <= 0 || f.Name != "" || f.Type != "" || f.Size != 0 || f.URL != "" {
			return warp.Invalid(map[string]string{c.name: "Upload the file again."})
		}
		// If this is an update and the field still holds the record's own attached file ID, allow it unchanged.
		if update && existingFileIDs[c.name] == f.ID {
			continue
		}
		sqlText := "SELECT " + d.quote("status") + ", " + d.quote("owner_table") + ", " + d.quote("owner_field") + ", " + d.quote("created_by") +
			" FROM " + d.quote(filesTable) +
			" WHERE " + d.quote("id") + " = " + d.placeholder(1) + d.forUpdate()
		var status, ownerTable, ownerField string
		var createdBy sql.NullInt64
		err := q.QueryRowContext(ctx, sqlText, f.ID).Scan(&status, &ownerTable, &ownerField, &createdBy)
		if errors.Is(err, sql.ErrNoRows) {
			return warp.Invalid(map[string]string{c.name: "Upload the file again."})
		}
		if err != nil {
			return unavailable(ctx, d, err)
		}
		if status != "pending" || ownerTable != t.name || ownerField != c.name {
			return warp.Invalid(map[string]string{c.name: "Upload the file again."})
		}
		if authListed && hasHTTPReq {
			if createdBy.Valid && (!hasReqUser || createdBy.Int64 != reqUserID) {
				return warp.Invalid(map[string]string{c.name: "Upload the file again."})
			}
			if !createdBy.Valid && hasReqUser {
				return warp.Invalid(map[string]string{c.name: "Upload the file again."})
			}
		}
	}
	return nil
}

// attachPendingFiles marks newly attached files in _warp_files as 'attached' with
// owner_id = recordID.
func (t *table) attachPendingFiles(ctx context.Context, q querier, d dialect, recordID int64, rv reflect.Value, cols []*column, update bool, existingFileIDs map[string]int64) error {
	updSQL := "UPDATE " + d.quote(filesTable) +
		" SET " + d.quote("status") + " = " + d.placeholder(1) + ", " + d.quote("owner_id") + " = " + d.placeholder(2) +
		" WHERE " + d.quote("id") + " = " + d.placeholder(3)
	for _, c := range t.cols {
		if !c.file.isFile {
			continue
		}
		if update && !slices.Contains(cols, c) {
			continue
		}
		fv := rv.FieldByIndex(c.index)
		if fv.IsNil() {
			continue
		}
		id := fv.Interface().(*File).ID
		if update && existingFileIDs[c.name] == id {
			continue
		}
		if _, err := q.ExecContext(ctx, updSQL, "attached", recordID, id); err != nil {
			return unavailable(ctx, d, err)
		}
	}
	return nil
}

// readRecordFileIDs returns the current file IDs (by column name) on record id
// of table t.
func (t *table) readRecordFileIDs(ctx context.Context, q querier, d dialect, id int64) (map[string]int64, error) {
	var fileCols []*column
	for _, c := range t.cols {
		if c.file.isFile {
			fileCols = append(fileCols, c)
		}
	}
	if len(fileCols) == 0 {
		return nil, nil
	}
	names := make([]string, len(fileCols))
	for i, c := range fileCols {
		names[i] = d.quote(c.name)
	}
	sqlText := "SELECT " + strings.Join(names, ", ") + " FROM " + d.quote(t.name) +
		" WHERE " + d.quote("id") + " = " + d.placeholder(1) + t.activeClause(d) + d.forUpdate()
	dest := make([]sql.NullInt64, len(fileCols))
	ptrs := make([]any, len(fileCols))
	for i := range dest {
		ptrs[i] = &dest[i]
	}
	err := q.QueryRowContext(ctx, sqlText, id).Scan(ptrs...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, unavailable(ctx, d, err)
	}
	out := make(map[string]int64, len(fileCols))
	for i, c := range fileCols {
		if dest[i].Valid && dest[i].Int64 > 0 {
			out[c.name] = dest[i].Int64
		}
	}
	return out, nil
}

// deleteFilesAndRemoveAfterCommit deletes the rows in _warp_files with ids in
// the current transaction and schedules removal of their bytes from FileStore
// after the transaction commits.
func (db *DB) deleteFilesAndRemoveAfterCommit(ctx context.Context, q querier, d dialect, fileIDs []int64) error {
	if len(fileIDs) == 0 {
		return nil
	}
	marks := make([]string, len(fileIDs))
	args := make([]any, len(fileIDs))
	for i, id := range fileIDs {
		marks[i] = d.placeholder(i + 1)
		args[i] = id
	}
	selSQL := "SELECT " + d.quote("key") + " FROM " + d.quote(filesTable) +
		" WHERE " + d.quote("id") + " IN (" + strings.Join(marks, ", ") + ")"
	rows, err := q.QueryContext(ctx, selSQL, args...)
	if err != nil {
		return unavailable(ctx, d, err)
	}
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	delSQL := "DELETE FROM " + d.quote(filesTable) +
		" WHERE " + d.quote("id") + " IN (" + strings.Join(marks, ", ") + ")"
	if _, err := q.ExecContext(ctx, delSQL, args...); err != nil {
		return unavailable(ctx, d, err)
	}
	if len(keys) > 0 && db.app != nil {
		if fs, ok := warp.Lookup[FileStore](db.app); ok && fs != nil {
			warp.AfterCommitFor(ctx, db, func(context.Context) {
				for _, k := range keys {
					_ = fs.Remove(k)
				}
			})
		}
	}
	return nil
}

// registerFileRoutes registers POST /api/files/<table>/<field> and
// GET /api/files/<table>/{id}/<field> for every *data.File column on store.t.
func registerFileRoutes[T any](app *warp.App, store *Store[T], segment string, nameFn func(action string) string, createOpts, showOpts []warp.RouteOption) {
	if store == nil || store.t == nil || !store.t.hasFiles() {
		return
	}
	recordTableFileMeta(reflect.TypeFor[T](), store.t.name, app)
	for _, col := range store.t.cols {
		if !col.file.isFile {
			continue
		}
		c := col
		upPath := "/files/" + store.t.name + "/" + c.name
		upOpts := slices.Clone(createOpts)
		upOpts = append(upOpts, warp.Name(nameFn("upload_"+c.name)), warp.Streaming(), warp.Requires("storage", "storage.Module()"))
		app.Handle("POST "+upPath, store.handleFileUpload(app, c), upOpts...)

		getPath := "/files/" + store.t.name + "/{id}/" + c.name
		var getOpts []warp.RouteOption
		if !c.file.public {
			getOpts = slices.Clone(showOpts)
		}
		getOpts = append(getOpts, warp.Name(nameFn("file_"+c.name)), warp.Requires("storage", "storage.Module()"))
		app.Handle("GET "+getPath, store.handleFileServe(app, c), getOpts...)
	}
}

type countingLimitReader struct {
	r     io.Reader
	limit int64
	read  int64
	over  bool
}

func (c *countingLimitReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += int64(n)
	if c.read > c.limit {
		c.over = true
		return 0, errFileTooLarge
	}
	return n, err
}

var errFileTooLarge = errors.New("file exceeds max size")

func (s *Store[T]) fileMaxBytes(app *warp.App, c *column) int64 {
	if c.file.maxBytes > 0 {
		return c.file.maxBytes
	}
	if fs, ok := warp.Lookup[FileStore](app); ok && fs != nil {
		if ms, ok := fs.(FileMaxSizer); ok && ms.MaxBytes() > 0 {
			return ms.MaxBytes()
		}
	}
	if v := app.Config().Get("STORAGE_MAX_MB"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n << 20
		}
	}
	return DefaultMaxFileSize
}

func formatSizeLimit(limit int64) string {
	if limit >= 1<<20 && limit%(1<<20) == 0 {
		return fmt.Sprintf("%d MB", limit>>20)
	}
	if limit >= 1<<10 && limit%(1<<10) == 0 {
		return fmt.Sprintf("%d KB", limit>>10)
	}
	return fmt.Sprintf("%d bytes", limit)
}

func (s *Store[T]) handleFileUpload(app *warp.App, c *column) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fs, ok := warp.Lookup[FileStore](app)
		if !ok || fs == nil {
			warp.WriteError(w, r, errors.New("storage: no FileStore provided; list storage.Module() in app/modules.go"))
			return
		}
		maxBytes := s.fileMaxBytes(app, c)
		// Call 9: An upload's own deadline is the size limit at 64 KB/s or 2 minutes, whichever is longer.
		uploadTimeout := max(2*time.Minute, time.Duration((maxBytes+(64<<10)-1)/(64<<10))*time.Second)
		rc := http.NewResponseController(w)
		_ = rc.SetReadDeadline(time.Now().Add(uploadTimeout))
		_ = rc.SetWriteDeadline(time.Now().Add(uploadTimeout))

		ctx, cancel := context.WithTimeout(r.Context(), uploadTimeout)
		defer cancel()
		r = r.WithContext(ctx)

		mr, err := r.MultipartReader()
		if err != nil {
			warp.WriteError(w, r, warp.BadRequest("Send the file as multipart/form-data in the \"file\" field."))
			return
		}
		part, err := mr.NextPart()
		for err == nil && part.FormName() != "file" {
			_ = part.Close()
			part, err = mr.NextPart()
		}
		if err != nil || part == nil {
			warp.WriteError(w, r, warp.Invalid(map[string]string{"file": "Choose a file to upload."}))
			return
		}
		defer part.Close()

		origName := filepath.Base(strings.TrimSpace(part.FileName()))
		if origName == "" || origName == "." || origName == "/" || origName == "\\" {
			origName = "file"
		}

		// Read up to 512 bytes first to sniff content type with http.DetectContentType.
		var head [512]byte
		nHead, readErr := io.ReadFull(part, head[:])
		if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
			warp.WriteError(w, r, warp.BadRequest("The uploaded file could not be read; try uploading it again."))
			return
		}
		if nHead == 0 {
			warp.WriteError(w, r, warp.Invalid(map[string]string{"file": "The file is empty; choose a file with content."}))
			return
		}
		if int64(nHead) > maxBytes {
			warp.WriteError(w, r, warp.TooLarge(fmt.Sprintf("The file is larger than %s; choose a smaller file.", formatSizeLimit(maxBytes))))
			return
		}
		sniffed := http.DetectContentType(head[:nHead])
		// Also refuse SVG even if DetectContentType sniffs it as text/xml or text/plain on an image field.
		baseMime, allowed := c.file.matchesAccept(sniffed)
		if !allowed {
			if c.file.kind == "image" {
				warp.WriteError(w, r, warp.Invalid(map[string]string{"type": "Send a PNG, JPEG, GIF or WebP image."}))
			} else {
				warp.WriteError(w, r, warp.Invalid(map[string]string{"type": fmt.Sprintf("This field accepts %s.", strings.Join(c.file.accept, ", "))}))
			}
			return
		}

		combined := io.MultiReader(bytes.NewReader(head[:nHead]), part)
		limited := &countingLimitReader{r: combined, limit: maxBytes}
		key, sum, size, saveErr := fs.Save(ctx, limited)
		if saveErr != nil {
			if errors.Is(saveErr, errFileTooLarge) || limited.over {
				warp.WriteError(w, r, warp.TooLarge(fmt.Sprintf("The file is larger than %s; choose a smaller file.", formatSizeLimit(maxBytes))))
				return
			}
			warp.WriteError(w, r, saveErr)
			return
		}

		var createdBy any
		if currentUserID != nil {
			if uid, ok := currentUserID(ctx); ok && uid > 0 {
				createdBy = uid
			}
		}

		var pending File
		txErr := s.db.Tx(ctx, func(txCtx context.Context) error {
			q, d, err := s.ready(txCtx)
			if err != nil {
				return err
			}
			now := d.timeValue(s.db.now())
			cols := []string{
				d.quote("key"), d.quote("name"), d.quote("type"), d.quote("size"),
				d.quote("sha256"), d.quote("status"), d.quote("owner_table"),
				d.quote("owner_field"), d.quote("created_by"), d.quote("created_at"),
			}
			marks := make([]string, len(cols))
			for i := range marks {
				marks[i] = d.placeholder(i + 1)
			}
			insSQL := "INSERT INTO " + d.quote(filesTable) + " (" + strings.Join(cols, ", ") + ") VALUES (" + strings.Join(marks, ", ") + ")"
			args := []any{key, origName, baseMime, size, sum, "pending", s.t.name, c.name, createdBy, now}
			var fileID int64
			if d.supportsReturning() {
				if err := q.QueryRowContext(txCtx, insSQL+" RETURNING "+d.quote("id"), args...).Scan(&fileID); err != nil {
					return unavailable(txCtx, d, err)
				}
			} else {
				res, err := q.ExecContext(txCtx, insSQL, args...)
				if err != nil {
					return unavailable(txCtx, d, err)
				}
				fileID, err = res.LastInsertId()
				if err != nil {
					return err
				}
			}
			pending = File{
				ID:   fileID,
				Name: origName,
				Type: baseMime,
				Size: size,
			}
			return nil
		})
		if txErr != nil {
			// Step 3: Bytes written for an upload whose transaction never commits are removed.
			_ = fs.Remove(key)
			warp.WriteError(w, r, txErr)
			return
		}
		warp.WriteJSON(w, http.StatusCreated, &pending)
	})
}

func (s *Store[T]) handleFileServe(app *warp.App, c *column) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fs, ok := warp.Lookup[FileStore](app)
		if !ok || fs == nil {
			warp.WriteError(w, r, errors.New("storage: no FileStore provided; list storage.Module() in app/modules.go"))
			return
		}
		recID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || recID <= 0 {
			warp.WriteError(w, r, warp.NotFound(fmt.Sprintf("Nothing is at %s.", r.URL.Path)))
			return
		}
		q, d, err := s.ready(r.Context())
		if err != nil {
			warp.WriteError(w, r, err)
			return
		}
		// Look up the record's file ID on active (non-soft-deleted) records and join _warp_files.
		sqlText := "SELECT f." + d.quote("key") + ", f." + d.quote("name") + ", f." + d.quote("type") + ", f." + d.quote("sha256") +
			" FROM " + d.quote(s.t.name) + " AS r" +
			" JOIN " + d.quote(filesTable) + " AS f ON f." + d.quote("id") + " = r." + d.quote(c.name) +
			" WHERE r." + d.quote("id") + " = " + d.placeholder(1)
		if s.t.soft {
			sqlText += " AND r." + d.quote("deleted_at") + " IS NULL"
		}
		var key, name, typ, sum string
		err = q.QueryRowContext(r.Context(), sqlText, recID).Scan(&key, &name, &typ, &sum)
		if errors.Is(err, sql.ErrNoRows) {
			warp.WriteError(w, r, s.notFound(recID))
			return
		}
		if err != nil {
			warp.WriteError(w, r, unavailable(r.Context(), d, err))
			return
		}

		content, err := fs.Open(key)
		if err != nil {
			warp.WriteError(w, r, warp.NotFound(fmt.Sprintf("No file was found for %s %d.", s.t.singular, recID)))
			return
		}
		defer content.Close()

		h := w.Header()
		h.Set("ETag", `"`+sum+`"`)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "sandbox")
		h.Set("Content-Type", typ)
		disp := "attachment"
		if slices.Contains(imageMimeTypes, typ) || typ == "application/pdf" {
			disp = "inline"
		}
		if dispParams := mime.FormatMediaType(disp, map[string]string{"filename": name}); dispParams != "" {
			h.Set("Content-Disposition", dispParams)
		} else {
			h.Set("Content-Disposition", disp)
		}
		http.ServeContent(w, r, "", time.Time{}, content)
	})
}

var (
	fileInfoMu       sync.Mutex
	fileTableByModel = map[reflect.Type]string{}
	fileDefaultMax   = DefaultMaxFileSize
)

func recordTableFileMeta(rt reflect.Type, tableName string, app *warp.App) {
	for rt.Kind() == reflect.Pointer {
		rt = rt.Elem()
	}
	maxB := DefaultMaxFileSize
	if app != nil {
		if v := app.Config().Get("STORAGE_MAX_MB"); v != "" {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
				maxB = n << 20
			}
		}
	}
	fileInfoMu.Lock()
	fileTableByModel[rt] = tableName
	fileDefaultMax = maxB
	fileInfoMu.Unlock()
}
