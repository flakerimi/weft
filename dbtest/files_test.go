package dbtest

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flakerimi/weft/internal/datahook"
	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/auth"
	"github.com/flakerimi/weft/warp/auth/authtest"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/events"
	"github.com/flakerimi/weft/warp/mail"
	"github.com/flakerimi/weft/warp/middleware"
	"github.com/flakerimi/weft/warp/storage"
	"github.com/flakerimi/weft/warp/warptest"
)

// A valid 1x1 PNG file (67 bytes), whose first 8 bytes are the PNG signature
// so http.DetectContentType returns "image/png".
var validPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

var validPDF = []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n%%EOF\n")

type FileProduct struct {
	data.Record
	Name   string     `json:"name" warp:"required,max=120"`
	Cover  *data.File `json:"cover" data:"image,max=5MB"`
	Badge  *data.File `json:"badge" data:"image,max=1KB,public"`
	Manual *data.File `json:"manual" data:"file,accept=application/pdf,max=2MB"`
	Note   *data.File `json:"note" data:"file,accept=text/plain,max=1MB"`
	Raw    *data.File `json:"raw" data:"file"`
}

type OpenFileSubmission struct {
	data.Record
	Title string     `json:"title" warp:"required"`
	Photo *data.File `json:"photo" data:"image,max=5MB"`
}

type SoftFileProduct struct {
	data.SoftRecord
	Name  string     `json:"name" warp:"required,max=120"`
	Cover *data.File `json:"cover" data:"image,max=5MB"`
}

type OtherFileDoc struct {
	data.Record
	Title string     `json:"title" warp:"required"`
	Cover *data.File `json:"cover" data:"image,max=5MB"`
}

type runningFilesApp struct {
	c          *warptest.Client
	app        *warp.App
	db         *data.DB
	storageDir string
	products   *data.Store[FileProduct]
	soft       *data.Store[SoftFileProduct]
	docs       *data.Store[OtherFileDoc]
}

func startFilesApp(t *testing.T, vars map[string]string, storageOpts ...storage.Option) *runningFilesApp {
	t.Helper()
	storageDir := filepath.Join(t.TempDir(), "storage")
	av := authEnv(t, vars)
	av["STORAGE"] = "local"
	av["STORAGE_DIR"] = storageDir
	av["STORAGE_MAX_MB"] = "10"

	var products *data.Store[FileProduct]
	var soft *data.Store[SoftFileProduct]
	var docs *data.Store[OtherFileDoc]
	var restricted *data.Store[OtherFileDoc]
	c := warptest.New(t, av,
		middleware.Module(middleware.LogTo(io.Discard)),
		data.Module(),
		mail.Module(),
		events.Module(),
		storage.Module(storageOpts...),
		auth.Module(),
		moduleFunc{"products", func(app *warp.App) {
			db := data.For(app)
			products = data.NewStore[FileProduct](db, "file_products")
			soft = data.NewStore[SoftFileProduct](db, "soft_file_products")
			docs = data.NewStore[OtherFileDoc](db, "other_file_docs")
			restricted = data.NewStore[OtherFileDoc](db, "restricted_file_docs")
			openSubs := data.NewStore[OpenFileSubmission](db, "open_file_subs")
			data.Resource(app, "/file_products", products, data.PerAction(auth.Per("products")))
			data.Resource(app, "/soft_file_products", soft, data.PerAction(auth.Per("products")))
			data.Resource(app, "/other_file_docs", docs, data.PerAction(auth.Per("products")))
			data.Resource(app, "/restricted_file_docs", restricted, data.Each(auth.Can("users:read")))
			data.Resource(app, "/open_file_subs", openSubs)
		}},
	)
	return &runningFilesApp{
		c:          c,
		app:        c.App,
		db:         data.For(c.App),
		storageDir: storageDir,
		products:   products,
		soft:       soft,
		docs:       docs,
	}
}

func uploadMultipart(t *testing.T, cl *warptest.Client, path, filename, contentType string, content []byte) *warptest.Response {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, filename))
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	part, err := mw.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://warptest.local"+path, &body)
	req.Header.Set("Origin", "http://warptest.local")
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return cl.Do(req)
}

func countDiskFiles(t *testing.T, dir string) int {
	t.Helper()
	count := 0
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			count++
		}
		return nil
	})
	return count
}

func TestUploadAttachServe(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		fa := startFilesApp(t, vars)
		authtest.Owner(t, fa.c)
		owner := fa.c

		// 1. Upload a PNG to POST /api/files/file_products/cover.
		upRes := uploadMultipart(t, owner, "/api/files/file_products/cover", "lamp.png", "image/png", validPNG)
		if upRes.Status != http.StatusCreated {
			t.Fatalf("upload status = %d, want 201 (%s)", upRes.Status, upRes.Body)
		}
		var pending data.File
		upRes.JSON(&pending)
		if pending.ID <= 0 || pending.Name != "lamp.png" || pending.Type != "image/png" || pending.Size != int64(len(validPNG)) || pending.URL != "" {
			t.Fatalf("pending file = %+v, want id>0, name=lamp.png, type=image/png, size=%d, url=\"\"", pending, len(validPNG))
		}

		// Upload a PDF and a text file too, to test inline vs attachment.
		pdfRes := uploadMultipart(t, owner, "/api/files/file_products/manual", "guide.pdf", "application/pdf", validPDF)
		if pdfRes.Status != http.StatusCreated {
			t.Fatalf("pdf upload status = %d (%s)", pdfRes.Status, pdfRes.Body)
		}
		var pendingPDF data.File
		pdfRes.JSON(&pendingPDF)

		noteBytes := []byte("plain text note contents\n")
		noteRes := uploadMultipart(t, owner, "/api/files/file_products/note", "readme.txt", "text/plain", noteBytes)
		if noteRes.Status != http.StatusCreated {
			t.Fatalf("note upload status = %d (%s)", noteRes.Status, noteRes.Body)
		}
		var pendingNote data.File
		noteRes.JSON(&pendingNote)

		// 2. Create a product attaching all three files.
		createRes := owner.Post("/api/file_products", map[string]any{
			"name":   "Desk Lamp",
			"cover":  map[string]any{"id": pending.ID},
			"manual": map[string]any{"id": pendingPDF.ID},
			"note":   map[string]any{"id": pendingNote.ID},
		})
		if createRes.Status != http.StatusCreated {
			t.Fatalf("create status = %d, want 201 (%s)", createRes.Status, createRes.Body)
		}
		var created FileProduct
		createRes.JSON(&created)
		wantCoverURL := fmt.Sprintf("/api/files/file_products/%d/cover", created.ID)
		if created.Cover == nil || created.Cover.ID != pending.ID || created.Cover.URL != wantCoverURL || created.Cover.Name != "lamp.png" {
			t.Fatalf("created.Cover = %+v, want ID=%d URL=%q", created.Cover, pending.ID, wantCoverURL)
		}

		// Show and List also populate Cover with its URL.
		showRes := owner.Get(fmt.Sprintf("/api/file_products/%d", created.ID))
		if showRes.Status != http.StatusOK {
			t.Fatalf("show status = %d", showRes.Status)
		}
		var shown FileProduct
		showRes.JSON(&shown)
		if shown.Cover == nil || shown.Cover.URL != wantCoverURL {
			t.Fatalf("shown.Cover = %+v", shown.Cover)
		}

		// 3. GET the image URL: verify bytes, ETag = "<sha256>", If-None-Match -> 304,
		// X-Content-Type-Options: nosniff, Content-Security-Policy: sandbox, inline disposition.
		getRes := owner.Get(wantCoverURL)
		if getRes.Status != http.StatusOK {
			t.Fatalf("GET %s = %d (%s)", wantCoverURL, getRes.Status, getRes.Body)
		}
		if !bytes.Equal(getRes.Body, validPNG) {
			t.Fatalf("GET body length = %d, want %d", len(getRes.Body), len(validPNG))
		}
		sum := sha256.Sum256(validPNG)
		wantETag := `"` + hex.EncodeToString(sum[:]) + `"`
		if got := getRes.Header.Get("ETag"); got != wantETag {
			t.Fatalf("ETag = %q, want %q", got, wantETag)
		}
		if got := getRes.Header.Get("Cache-Control"); got != "private, no-cache" {
			t.Fatalf("Cache-Control = %q, want private, no-cache", got)
		}
		if got := getRes.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
		}
		if got := getRes.Header.Get("Content-Security-Policy"); got != "sandbox" {
			t.Fatalf("Content-Security-Policy = %q, want sandbox", got)
		}
		if disp := getRes.Header.Get("Content-Disposition"); !strings.HasPrefix(disp, "inline") {
			t.Fatalf("image Content-Disposition = %q, want inline", disp)
		}

		// If-None-Match gives 304.
		req304 := httptest.NewRequest(http.MethodGet, "http://warptest.local"+wantCoverURL, nil)
		req304.Header.Set("If-None-Match", wantETag)
		res304 := owner.Do(req304)
		if res304.Status != http.StatusNotModified {
			t.Fatalf("GET with If-None-Match = %d, want 304", res304.Status)
		}

		// PDF is inline; text/plain is attachment.
		pdfGet := owner.Get(created.Manual.URL)
		if pdfGet.Status != http.StatusOK || !strings.HasPrefix(pdfGet.Header.Get("Content-Disposition"), "inline") {
			t.Fatalf("PDF GET = %d, Content-Disposition = %q", pdfGet.Status, pdfGet.Header.Get("Content-Disposition"))
		}
		noteGet := owner.Get(created.Note.URL)
		if noteGet.Status != http.StatusOK || !strings.HasPrefix(noteGet.Header.Get("Content-Disposition"), "attachment") {
			t.Fatalf("Note GET = %d, Content-Disposition = %q", noteGet.Status, noteGet.Header.Get("Content-Disposition"))
		}

		// Describe includes format, accept, max and upload on FileProduct fields.
		desc, err := fa.app.Describe()
		if err != nil {
			t.Fatalf("Describe() = %v", err)
		}
		var foundInput bool
		for _, ti := range desc.Types {
			if ti.Name == "FileProductInput" {
				foundInput = true
				for _, fi := range ti.Fields {
					if fi.Name == "cover" {
						if fi.Format != "image" || fi.Upload != "/api/files/file_products/cover" || fi.Accept == "" || fi.Max != 5<<20 {
							t.Fatalf("Describe cover field = %+v", fi)
						}
					}
					if fi.Name == "manual" {
						if fi.Format != "file" || fi.Upload != "/api/files/file_products/manual" || fi.Accept != "application/pdf" || fi.Max != 2<<20 {
							t.Fatalf("Describe manual field = %+v", fi)
						}
					}
				}
			}
		}
		if !foundInput {
			t.Fatal("FileProductInput not found in Describe().Types")
		}
	})
}

func TestFileReadFollowsTheRecord(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		fa := startFilesApp(t, vars)
		anon := fa.c.Fork()
		authtest.Owner(t, fa.c)
		owner := fa.c
		viewer, _ := authtest.As(t, fa.c, auth.RoleViewer)

		upCover := uploadMultipart(t, owner, "/api/files/file_products/cover", "cover.png", "image/png", validPNG)
		var coverFile data.File
		upCover.JSON(&coverFile)

		upBadge := uploadMultipart(t, owner, "/api/files/file_products/badge", "badge.png", "image/png", validPNG)
		var badgeFile data.File
		upBadge.JSON(&badgeFile)

		createRes := owner.Post("/api/file_products", map[string]any{
			"name":  "Lamp",
			"cover": map[string]any{"id": coverFile.ID},
			"badge": map[string]any{"id": badgeFile.ID},
		})
		if createRes.Status != http.StatusCreated {
			t.Fatalf("create = %d (%s)", createRes.Status, createRes.Body)
		}
		var prod FileProduct
		createRes.JSON(&prod)

		// Owner and viewer get 200 on cover.
		if res := owner.Get(prod.Cover.URL); res.Status != http.StatusOK {
			t.Fatalf("owner GET cover = %d, want 200", res.Status)
		}
		if res := viewer.Get(prod.Cover.URL); res.Status != http.StatusOK {
			t.Fatalf("viewer GET cover = %d, want 200", res.Status)
		}
		// Signed out gets 401 on cover.
		if res := anon.Get(prod.Cover.URL); res.Status != http.StatusUnauthorized {
			t.Fatalf("signed-out GET cover = %d, want 401", res.Status)
		}
		// Public field (badge) gives 200 to anyone, even signed out.
		res := anon.Get(prod.Badge.URL)
		if res.Status != http.StatusOK {
			t.Fatalf("signed-out GET public badge = %d, want 200", res.Status)
		}
		// A public file may be kept by a shared cache, and is checked by its
		// ETag at every use: its URL names the record, not the file.
		if got := res.Header.Get("Cache-Control"); got != "public, no-cache" {
			t.Fatalf("a public file's Cache-Control = %q, want public, no-cache", got)
		}
		// Viewer cannot upload (requires products:create -> 403).
		if res := uploadMultipart(t, viewer, "/api/files/file_products/cover", "v.png", "image/png", validPNG); res.Status != http.StatusForbidden {
			t.Fatalf("viewer POST upload = %d, want 403", res.Status)
		}

		// A resource whose show requires users:read refuses viewer with 403 on GET file.
		upDoc := uploadMultipart(t, owner, "/api/files/restricted_file_docs/cover", "doc.png", "image/png", validPNG)
		var docFile data.File
		upDoc.JSON(&docFile)
		var createdDoc OtherFileDoc
		owner.Post("/api/restricted_file_docs", map[string]any{"title": "Secret", "cover": map[string]any{"id": docFile.ID}}).JSON(&createdDoc)
		if res := viewer.Get(createdDoc.Cover.URL); res.Status != http.StatusForbidden {
			t.Fatalf("viewer without permission GET file = %d, want 403", res.Status)
		}
	})
}

func countFileRows(t *testing.T, db *data.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(ctx, "SELECT COUNT(*) FROM _warp_files").Scan(&n); err != nil {
		t.Fatalf("counting _warp_files rows: %v", err)
	}
	return n
}

func TestUploadRefusals(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		fa := startFilesApp(t, vars)
		authtest.Owner(t, fa.c)
		owner := fa.c

		// 1. HTML named photo.png and sent as image/png is refused (422 on type).
		htmlBytes := []byte("<!DOCTYPE html><html><body><script>alert(1)</script></body></html>")
		resHTML := uploadMultipart(t, owner, "/api/files/file_products/cover", "photo.png", "image/png", htmlBytes)
		if resHTML.Status != http.StatusUnprocessableEntity || resHTML.Error().Fields["type"] == "" {
			t.Fatalf("HTML as PNG status = %d, want 422 on type (%s)", resHTML.Status, resHTML.Body)
		}

		// 2. SVG on an image field is refused (422).
		svgBytes := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
		resSVG := uploadMultipart(t, owner, "/api/files/file_products/cover", "icon.svg", "image/svg+xml", svgBytes)
		if resSVG.Status != http.StatusUnprocessableEntity || resSVG.Error().Fields["type"] == "" {
			t.Fatalf("SVG on image field status = %d, want 422 on type (%s)", resSVG.Status, resSVG.Body)
		}

		// 3. A file 1 byte over max (badge has max=1KB = 1024 bytes) is refused with 413 in one sentence, and leaves no bytes on disk or rows in _warp_files.
		tooBig := make([]byte, 1025)
		copy(tooBig, validPNG)
		resBig := uploadMultipart(t, owner, "/api/files/file_products/badge", "big.png", "image/png", tooBig)
		if resBig.Status != http.StatusRequestEntityTooLarge || resBig.Error().Message != "The file is larger than 1 KB; choose a smaller file." {
			t.Fatalf("1 byte over max status = %d, msg = %q, want 413 one sentence (%s)", resBig.Status, resBig.Error().Message, resBig.Body)
		}

		// 3b. The whole request is bounded, not only the file in it: a form
		// field of 2 MB before a small file is refused with 413 before it is
		// read through (badge takes 1 KB, and the form 1 MB more).
		{
			var body bytes.Buffer
			mw := multipart.NewWriter(&body)
			junk, err := mw.CreateFormField("note")
			if err != nil {
				t.Fatal(err)
			}
			junk.Write(bytes.Repeat([]byte("x"), 2<<20))
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", `form-data; name="file"; filename="small.png"`)
			h.Set("Content-Type", "image/png")
			part, err := mw.CreatePart(h)
			if err != nil {
				t.Fatal(err)
			}
			part.Write(validPNG)
			mw.Close()
			req := httptest.NewRequest(http.MethodPost, "http://warptest.local/api/files/file_products/badge", &body)
			req.Header.Set("Origin", "http://warptest.local")
			req.Header.Set("Content-Type", mw.FormDataContentType())
			resPadded := owner.Do(req)
			if resPadded.Status != http.StatusRequestEntityTooLarge || resPadded.Error().Message != "The upload is larger than this field takes; send the file alone in the form, and a smaller one if it is over the limit." {
				t.Fatalf("a padded upload: status %d, msg %q, want 413 in one sentence (%s)", resPadded.Status, resPadded.Error().Message, resPadded.Body)
			}
		}

		// 4. A file 1 byte over STORAGE_MAX_MB (10 MB on the raw field with no max=) is refused with 413 in one sentence.
		tooBigDefault := make([]byte, (10<<20)+1)
		copy(tooBigDefault, validPNG)
		resBigDefault := uploadMultipart(t, owner, "/api/files/file_products/raw", "huge.bin", "application/octet-stream", tooBigDefault)
		if resBigDefault.Status != http.StatusRequestEntityTooLarge || resBigDefault.Error().Message != "The file is larger than 10 MB; choose a smaller file." {
			t.Fatalf("1 byte over STORAGE_MAX_MB status = %d, msg = %q", resBigDefault.Status, resBigDefault.Error().Message)
		}

		// 5. A truncated multipart body (dropped upload) is answered 400 ("The upload ended before the file did; send it again."), not 500.
		truncReq := httptest.NewRequest(http.MethodPost, "http://warptest.local/api/files/file_products/cover",
			strings.NewReader("--bnd\r\nContent-Disposition: form-data; name=\"file\"; filename=\"cut.png\"\r\nContent-Type: image/png\r\n\r\n"+string(validPNG[:20])))
		truncReq.Header.Set("Origin", "http://warptest.local")
		truncReq.Header.Set("Content-Type", "multipart/form-data; boundary=bnd")
		resTrunc := owner.Do(truncReq)
		if resTrunc.Status != http.StatusBadRequest || resTrunc.Error().Message != "The upload ended before the file did; send it again." {
			t.Fatalf("truncated upload = %d (%s), want 400 'The upload ended before the file did; send it again.'", resTrunc.Status, resTrunc.Body)
		}

		if n := countDiskFiles(t, fa.storageDir); n != 0 {
			t.Fatalf("disk files after refused uploads = %d, want 0", n)
		}
		if rows := countFileRows(t, fa.db); rows != 0 {
			t.Fatalf("_warp_files rows after refused uploads = %d, want 0", rows)
		}

		// 6. Hostile filenames: NUL bytes (PostgreSQL rejects NUL in TEXT), bidi override U+202E,
		// invisible bidi marks (U+061C, U+200E, U+200F, U+2066..U+2069), and a 70 KB filename with .png extension.
		var rawNul bytes.Buffer
		mwNul := multipart.NewWriter(&rawNul)
		partHNul := make(textproto.MIMEHeader)
		partHNul.Set("Content-Disposition", `form-data; name="file"; filename*=UTF-8''a%00b%E2%80%AE%E2%80%8E%E2%80%8F%D8%9C%E2%81%A6%E2%81%A9.png`)
		partHNul.Set("Content-Type", "image/png")
		pwNul, _ := mwNul.CreatePart(partHNul)
		_, _ = pwNul.Write(validPNG)
		_ = mwNul.Close()
		fnReqNul := httptest.NewRequest(http.MethodPost, "http://warptest.local/api/files/file_products/cover", &rawNul)
		fnReqNul.Header.Set("Origin", "http://warptest.local")
		fnReqNul.Header.Set("Content-Type", mwNul.FormDataContentType())
		fnResNul := owner.Do(fnReqNul)
		if fnResNul.Status != http.StatusCreated {
			t.Fatalf("upload with NUL+bidi filename = %d (%s), want 201", fnResNul.Status, fnResNul.Body)
		}
		var cleanedNul data.File
		fnResNul.JSON(&cleanedNul)
		if cleanedNul.Name != "ab.png" || strings.ContainsRune(cleanedNul.Name, 0) || strings.ContainsRune(cleanedNul.Name, '\u202e') ||
			strings.ContainsRune(cleanedNul.Name, '\u200e') || strings.ContainsRune(cleanedNul.Name, '\u200f') || strings.ContainsRune(cleanedNul.Name, '\u061c') {
			t.Fatalf("sanitized NUL+bidi filename = %q, want ab.png", cleanedNul.Name)
		}

		fnResLong := uploadMultipart(t, owner, "/api/files/file_products/cover", "long_"+strings.Repeat("x", 70000)+".png", "image/png", validPNG)
		if fnResLong.Status != http.StatusCreated {
			t.Fatalf("upload with 70KB filename = %d (%s), want 201", fnResLong.Status, fnResLong.Body)
		}
		var cleanedLong data.File
		fnResLong.JSON(&cleanedLong)
		if len(cleanedLong.Name) != 255 || !strings.HasSuffix(cleanedLong.Name, ".png") {
			t.Fatalf("sanitized 70KB filename = %.30q (len=%d), want len=255 ending in .png", cleanedLong.Name, len(cleanedLong.Name))
		}
	})
}

func TestAttachRefusals(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		fa := startFilesApp(t, vars)
		authtest.Owner(t, fa.c)
		owner := fa.c
		member, _ := authtest.As(t, fa.c, auth.RoleMember)

		// Member uploads a pending file for file_products.cover.
		upMember := uploadMultipart(t, member, "/api/files/file_products/cover", "member.png", "image/png", validPNG)
		if upMember.Status != http.StatusCreated {
			t.Fatalf("member upload = %d (%s)", upMember.Status, upMember.Body)
		}
		var memberFile data.File
		upMember.JSON(&memberFile)

		// 1. Owner tries to attach member's pending file -> 422 on cover, file stays pending.
		resOtherUser := owner.Post("/api/file_products", map[string]any{
			"name":  "Stolen",
			"cover": map[string]any{"id": memberFile.ID},
		})
		if resOtherUser.Status != http.StatusUnprocessableEntity || resOtherUser.Error().Fields["cover"] == "" {
			t.Fatalf("attach another user's file = %d (%s), want 422 on cover", resOtherUser.Status, resOtherUser.Body)
		}

		// 2. Member tries to attach memberFile (uploaded for file_products.cover) to other_file_docs.cover -> 422 on cover.
		resOtherTable := member.Post("/api/other_file_docs", map[string]any{
			"title": "Wrong Table",
			"cover": map[string]any{"id": memberFile.ID},
		})
		if resOtherTable.Status != http.StatusUnprocessableEntity || resOtherTable.Error().Fields["cover"] == "" {
			t.Fatalf("attach to another table = %d (%s), want 422 on cover", resOtherTable.Status, resOtherTable.Body)
		}

		// 3. Member tries to attach memberFile (uploaded for cover) to badge (another field) -> 422 on badge.
		resOtherField := member.Post("/api/file_products", map[string]any{
			"name":  "Wrong Field",
			"badge": map[string]any{"id": memberFile.ID},
		})
		if resOtherField.Status != http.StatusUnprocessableEntity || resOtherField.Error().Fields["badge"] == "" {
			t.Fatalf("attach to another field = %d (%s), want 422 on badge", resOtherField.Status, resOtherField.Body)
		}

		// 4. Unknown id -> 422 on cover.
		resUnknown := member.Post("/api/file_products", map[string]any{
			"name":  "Unknown ID",
			"cover": map[string]any{"id": 999999},
		})
		if resUnknown.Status != http.StatusUnprocessableEntity || resUnknown.Error().Fields["cover"] == "" {
			t.Fatalf("attach unknown id = %d (%s), want 422 on cover", resUnknown.Status, resUnknown.Body)
		}

		// 5. Sending {"id": 0} or {"name": "x"} without a positive id -> 422 on cover: "upload the file again" (or sentence).
		resZero := member.Post("/api/file_products", map[string]any{
			"name":  "Zero ID",
			"cover": map[string]any{"name": "no-id.png"},
		})
		if resZero.Status != http.StatusUnprocessableEntity || !strings.Contains(strings.ToLower(resZero.Error().Fields["cover"]), "upload the file again") {
			t.Fatalf("attach without id = %d (%s), want 422 on cover saying upload the file again", resZero.Status, resZero.Body)
		}

		// 6. Member can still attach memberFile to file_products.cover (proving it stayed pending after all refusals!).
		resOK := member.Post("/api/file_products", map[string]any{
			"name":  "Legit",
			"cover": map[string]any{"id": memberFile.ID},
		})
		if resOK.Status != http.StatusCreated {
			t.Fatalf("legit attach after refusals = %d (%s), want 201", resOK.Status, resOK.Body)
		}

		// 7. Trying to attach an already-attached file again -> 422 on cover.
		resAttached := member.Post("/api/file_products", map[string]any{
			"name":  "Reattach",
			"cover": map[string]any{"id": memberFile.ID},
		})
		if resAttached.Status != http.StatusUnprocessableEntity || resAttached.Error().Fields["cover"] == "" {
			t.Fatalf("reattach already-attached file = %d (%s), want 422 on cover", resAttached.Status, resAttached.Body)
		}

		// 8. Deviation 2: Malformed file values (5, "5", {"id":"5"}, {"id":5,"x":1})
		// return 422 field error "Upload the file again.", not 400.
		for _, badVal := range []any{5, "5", map[string]any{"id": "5"}, map[string]any{"id": 5, "x": 1}} {
			resBad := member.Post("/api/file_products", map[string]any{
				"name":  "Malformed File",
				"cover": badVal,
			})
			if resBad.Status != http.StatusUnprocessableEntity || resBad.Error().Fields["cover"] != "Upload the file again." {
				t.Fatalf("malformed file value %#v = %d (%s), want 422 'Upload the file again.'", badVal, resBad.Status, resBad.Body)
			}
		}

		// 9. I1: On an unguarded resource (/open_file_subs), a signed-in user's upload
		// records their user ID from the raw request: an anonymous attacker or another
		// user cannot attach it (422), and the signed-in user can attach it (201).
		// And a file uploaded by nobody (signed out) can be attached only by a request
		// with no user, and is refused for a signed-in user.
		anon := fa.c.Fork()
		upOpenMember := uploadMultipart(t, member, "/api/files/open_file_subs/photo", "m_open.png", "image/png", validPNG)
		if upOpenMember.Status != http.StatusCreated {
			t.Fatalf("member upload to open resource = %d (%s)", upOpenMember.Status, upOpenMember.Body)
		}
		var openMemberFile data.File
		upOpenMember.JSON(&openMemberFile)

		// Anonymous attacker tries to attach member's pending file on open resource -> 422.
		resAnonSteal := anon.Post("/api/open_file_subs", map[string]any{
			"title": "Anon Steal",
			"photo": map[string]any{"id": openMemberFile.ID},
		})
		if resAnonSteal.Status != http.StatusUnprocessableEntity || resAnonSteal.Error().Fields["photo"] == "" {
			t.Fatalf("anon attaching signed-in user's upload on open resource = %d (%s), want 422", resAnonSteal.Status, resAnonSteal.Body)
		}
		// Another signed-in user (owner) tries to attach member's pending file -> 422.
		resOwnerSteal := owner.Post("/api/open_file_subs", map[string]any{
			"title": "Owner Steal",
			"photo": map[string]any{"id": openMemberFile.ID},
		})
		if resOwnerSteal.Status != http.StatusUnprocessableEntity || resOwnerSteal.Error().Fields["photo"] == "" {
			t.Fatalf("owner attaching member's upload on open resource = %d (%s), want 422", resOwnerSteal.Status, resOwnerSteal.Body)
		}
		// Member attaches their own pending file on open resource -> 201.
		resMemberOpenOK := member.Post("/api/open_file_subs", map[string]any{
			"title": "Member Legit",
			"photo": map[string]any{"id": openMemberFile.ID},
		})
		if resMemberOpenOK.Status != http.StatusCreated {
			t.Fatalf("member attaching own upload on open resource = %d (%s), want 201", resMemberOpenOK.Status, resMemberOpenOK.Body)
		}

		// File uploaded by nobody (anon) on open resource: signed-in user cannot attach it (422), anon can (201).
		upOpenAnon := uploadMultipart(t, anon, "/api/files/open_file_subs/photo", "anon.png", "image/png", validPNG)
		if upOpenAnon.Status != http.StatusCreated {
			t.Fatalf("anon upload to open resource = %d (%s)", upOpenAnon.Status, upOpenAnon.Body)
		}
		var openAnonFile data.File
		upOpenAnon.JSON(&openAnonFile)
		if res := member.Post("/api/open_file_subs", map[string]any{"title": "Member Takes Anon", "photo": map[string]any{"id": openAnonFile.ID}}); res.Status != http.StatusUnprocessableEntity {
			t.Fatalf("member attaching anon upload = %d (%s), want 422", res.Status, res.Body)
		}
		if res := anon.Post("/api/open_file_subs", map[string]any{"title": "Anon Legit", "photo": map[string]any{"id": openAnonFile.ID}}); res.Status != http.StatusCreated {
			t.Fatalf("anon attaching own anon upload = %d (%s), want 201", res.Status, res.Body)
		}

		// 10. Concurrent attach race: two concurrent creates trying to attach the same
		// pending file -> exactly one wins (201) and the other gets 422.
		upRace := uploadMultipart(t, member, "/api/files/file_products/cover", "race.png", "image/png", validPNG)
		var raceFile data.File
		upRace.JSON(&raceFile)
		var wg sync.WaitGroup
		statuses := make([]int, 2)
		for idx := range 2 {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				r := member.Post("/api/file_products", map[string]any{
					"name":  fmt.Sprintf("Racer %d", i),
					"cover": map[string]any{"id": raceFile.ID},
				})
				statuses[i] = r.Status
			}(idx)
		}
		wg.Wait()
		if !((statuses[0] == http.StatusCreated && statuses[1] == http.StatusUnprocessableEntity) ||
			(statuses[1] == http.StatusCreated && statuses[0] == http.StatusUnprocessableEntity)) {
			t.Fatalf("concurrent attach race statuses = %v, want one 201 and one 422", statuses)
		}
	})
}

func TestReplaceClearDelete(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		fa := startFilesApp(t, vars)
		authtest.Owner(t, fa.c)
		owner := fa.c

		uploadCover := func(name string) data.File {
			t.Helper()
			res := uploadMultipart(t, owner, "/api/files/file_products/cover", name, "image/png", validPNG)
			if res.Status != http.StatusCreated {
				t.Fatalf("upload %s = %d (%s)", name, res.Status, res.Body)
			}
			var f data.File
			res.JSON(&f)
			return f
		}

		// 1. Create with file 1.
		f1 := uploadCover("one.png")
		var prod FileProduct
		owner.Post("/api/file_products", map[string]any{"name": "Item", "cover": map[string]any{"id": f1.ID}}).JSON(&prod)
		if countDiskFiles(t, fa.storageDir) != 1 || countFileRows(t, fa.db) != 1 {
			t.Fatalf("disk files/rows after create = %d/%d, want 1/1", countDiskFiles(t, fa.storageDir), countFileRows(t, fa.db))
		}

		// M7: Sending back the record's own attached file unchanged (either as {"id": f1.ID}
		// or as the full File object returned by GET, or via Store.Update in Go) succeeds (200).
		unchangedRes := owner.Patch(fmt.Sprintf("/api/file_products/%d", prod.ID), map[string]any{
			"name":  "Item Renamed",
			"cover": prod.Cover,
		})
		if unchangedRes.Status != http.StatusOK {
			t.Fatalf("PATCH with unchanged full File object = %d (%s), want 200", unchangedRes.Status, unchangedRes.Body)
		}
		loadedProd, err := fa.products.Get(ctx, prod.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fa.products.Update(ctx, prod.ID, &loadedProd, []string{"name", "cover"}); err != nil {
			t.Fatalf("Store.Update with loaded record's unchanged Cover = %v, want nil", err)
		}

		// 2. Replace with file 2: f1's row and bytes are deleted after commit; f2 is served.
		f2 := uploadCover("two.png")
		if countDiskFiles(t, fa.storageDir) != 2 || countFileRows(t, fa.db) != 2 {
			t.Fatalf("disk files/rows before replace = %d/%d, want 2/2", countDiskFiles(t, fa.storageDir), countFileRows(t, fa.db))
		}
		patchRes := owner.Patch(fmt.Sprintf("/api/file_products/%d", prod.ID), map[string]any{
			"cover": map[string]any{"id": f2.ID},
		})
		if patchRes.Status != http.StatusOK {
			t.Fatalf("replace patch = %d (%s)", patchRes.Status, patchRes.Body)
		}
		patchRes.JSON(&prod)
		if prod.Cover == nil || prod.Cover.ID != f2.ID || prod.Cover.Name != "two.png" {
			t.Fatalf("after replace prod.Cover = %+v", prod.Cover)
		}
		if countDiskFiles(t, fa.storageDir) != 1 || countFileRows(t, fa.db) != 1 {
			t.Fatalf("disk files/rows after replace = %d/%d, want 1/1 (f1 removed)", countDiskFiles(t, fa.storageDir), countFileRows(t, fa.db))
		}

		// 3. Rolled-back update keeps the old file (f2) and its bytes on disk.
		f3 := uploadCover("three.png")
		boom := errors.New("rollback replace")
		err = fa.db.Tx(ctx, func(txCtx context.Context) error {
			_, err := fa.products.Update(txCtx, prod.ID, &FileProduct{Cover: &data.File{ID: f3.ID}}, []string{"cover"})
			if err != nil {
				return err
			}
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("rollback Tx = %v, want %v", err, boom)
		}
		if res := owner.Get(prod.Cover.URL); res.Status != http.StatusOK {
			t.Fatalf("GET cover after rollback = %d, want 200", res.Status)
		}
		// Clear prod's cover (sending null): f2's row and bytes are removed.
		clearRes := owner.Patch(fmt.Sprintf("/api/file_products/%d", prod.ID), map[string]any{
			"cover": nil,
		})
		if clearRes.Status != http.StatusOK {
			t.Fatalf("clear patch = %d (%s)", clearRes.Status, clearRes.Body)
		}
		var cleared FileProduct
		clearRes.JSON(&cleared)
		if cleared.Cover != nil {
			t.Fatalf("after clear, Cover = %+v, want nil", cleared.Cover)
		}
		if res := owner.Get(fmt.Sprintf("/api/files/file_products/%d/cover", prod.ID)); res.Status != http.StatusNotFound {
			t.Fatalf("GET cleared file = %d, want 404", res.Status)
		}

		// 4. Hard delete removes the record's attached file and bytes.
		owner.Patch(fmt.Sprintf("/api/file_products/%d", prod.ID), map[string]any{
			"cover": map[string]any{"id": f3.ID},
		}).Want(http.StatusOK)
		if countDiskFiles(t, fa.storageDir) != 1 {
			t.Fatalf("disk files before hard delete = %d, want 1", countDiskFiles(t, fa.storageDir))
		}
		delRes := owner.Delete(fmt.Sprintf("/api/file_products/%d", prod.ID))
		if delRes.Status != http.StatusNoContent {
			t.Fatalf("delete = %d", delRes.Status)
		}
		if countDiskFiles(t, fa.storageDir) != 0 {
			t.Fatalf("disk files after hard delete = %d, want 0", countDiskFiles(t, fa.storageDir))
		}

		// 5. Soft delete keeps the file on disk and in _warp_files, while GET answers 404.
		upSoft := uploadMultipart(t, owner, "/api/files/soft_file_products/cover", "soft.png", "image/png", validPNG)
		var fSoft data.File
		upSoft.JSON(&fSoft)
		var softProd SoftFileProduct
		owner.Post("/api/soft_file_products", map[string]any{"name": "Soft", "cover": map[string]any{"id": fSoft.ID}}).JSON(&softProd)
		if countDiskFiles(t, fa.storageDir) != 1 {
			t.Fatalf("disk files after soft create = %d, want 1", countDiskFiles(t, fa.storageDir))
		}
		if res := owner.Delete(fmt.Sprintf("/api/soft_file_products/%d", softProd.ID)); res.Status != http.StatusNoContent {
			t.Fatalf("soft delete = %d", res.Status)
		}
		// Bytes stay on disk for a soft-deleted record.
		if countDiskFiles(t, fa.storageDir) != 1 {
			t.Fatalf("disk files after soft delete = %d, want 1 (kept)", countDiskFiles(t, fa.storageDir))
		}
		// GET on a soft-deleted record's file answers 404.
		if res := owner.Get(softProd.Cover.URL); res.Status != http.StatusNotFound {
			t.Fatalf("GET soft-deleted record's file = %d, want 404", res.Status)
		}
	})
}

func TestPendingSweep(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
		fa := startFilesApp(t, vars)
		fa.db.SetClock(func() time.Time { return now })
		authtest.Owner(t, fa.c)
		owner := fa.c

		// Upload two files at t=now; attach one, leave one pending.
		var attachedFile, pendingFile data.File
		uploadMultipart(t, owner, "/api/files/file_products/cover", "keep.png", "image/png", validPNG).JSON(&attachedFile)
		uploadMultipart(t, owner, "/api/files/file_products/cover", "expire.png", "image/png", validPNG).JSON(&pendingFile)

		var prod FileProduct
		owner.Post("/api/file_products", map[string]any{
			"name":  "Kept",
			"cover": map[string]any{"id": attachedFile.ID},
		}).JSON(&prod)

		if countDiskFiles(t, fa.storageDir) != 2 {
			t.Fatalf("disk files before sweep = %d, want 2", countDiskFiles(t, fa.storageDir))
		}

		// M5 & R2-I1: Write an orphan key file and a stale .tmp file in storageDir/<2 hex>/
		// whose mtimes are 25 hours before the sweep time, with no row in _warp_files,
		// PLUS files and folders that warp never made (notes.tmp, backups/db.tmp,
		// aa/not-a-key.tmp, bb/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa) which must survive.
		orphanSub := filepath.Join(fa.storageDir, "aa")
		if err := os.MkdirAll(orphanSub, 0o700); err != nil {
			t.Fatal(err)
		}
		orphanKeyPath := filepath.Join(orphanSub, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
		orphanTmpPath := filepath.Join(orphanSub, "aabbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.tmp")
		for _, p := range []string{orphanKeyPath, orphanTmpPath} {
			if err := os.WriteFile(p, []byte("orphan"), 0o600); err != nil {
				t.Fatal(err)
			}
			_ = os.Chtimes(p, now, now)
		}
		// Codex symlink shard check: a two-hex shard directory ("cc") that is a
		// symbolic link pointing outside STORAGE_DIR must never be traversed or
		// have files inside its target removed by Sweep.
		outsideDir := t.TempDir()
		outsideFile := filepath.Join(outsideDir, "cccccccccccccccccccccccccccccccc.tmp")
		if err := os.WriteFile(outsideFile, []byte("outside-storage-dir"), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(outsideFile, now, now)
		symlinkShard := filepath.Join(fa.storageDir, "cc")
		_ = os.Symlink(outsideDir, symlinkShard)

		// Non-warp files that must survive the sweep even when 25h old:
		foreignTopTmp := filepath.Join(fa.storageDir, "notes.tmp")
		foreignDir := filepath.Join(fa.storageDir, "backups")
		foreignSubTmp := filepath.Join(foreignDir, "db.tmp")
		foreignInHexTmp := filepath.Join(orphanSub, "custom.tmp")
		mismatchHexDir := filepath.Join(fa.storageDir, "bb")
		mismatchHexFile := filepath.Join(mismatchHexDir, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
		if err := os.MkdirAll(foreignDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(mismatchHexDir, 0o700); err != nil {
			t.Fatal(err)
		}
		foreignFiles := []string{foreignTopTmp, foreignSubTmp, foreignInHexTmp, mismatchHexFile}
		for _, p := range foreignFiles {
			if err := os.WriteFile(p, []byte("keep-owner-file"), 0o600); err != nil {
				t.Fatal(err)
			}
			_ = os.Chtimes(p, now, now)
		}
		if countDiskFiles(t, fa.storageDir) != 8 {
			t.Fatalf("disk files with orphans and foreign files before sweep = %d, want 8", countDiskFiles(t, fa.storageDir))
		}

		// Advance clock 25 hours and run Sweep.
		now = now.Add(25 * time.Hour)
		if err := storage.Sweep(ctx, fa.app); err != nil {
			t.Fatalf("storage.Sweep = %v", err)
		}

		// Pending file AND both warp-shaped orphan disk files are gone from disk;
		// attached file and all 4 foreign files remain untouched.
		for _, p := range []string{orphanKeyPath, orphanTmpPath} {
			if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("sweep left warp orphan %s behind (err=%v)", p, err)
			}
		}
		for _, p := range foreignFiles {
			if _, err := os.Stat(p); err != nil {
				t.Fatalf("sweep deleted a file it did not make: %s (%v)", p, err)
			}
			_ = os.Remove(p)
		}
		if _, err := os.Stat(outsideFile); err != nil {
			t.Fatalf("sweep deleted a file outside STORAGE_DIR through a symlink shard: %s (%v)", outsideFile, err)
		}
		_ = os.Remove(symlinkShard)
		if countDiskFiles(t, fa.storageDir) != 1 {
			t.Fatalf("disk files after 25h sweep = %d, want 1", countDiskFiles(t, fa.storageDir))
		}
		if res := owner.Get(prod.Cover.URL); res.Status != http.StatusOK {
			t.Fatalf("attached file after sweep GET = %d, want 200", res.Status)
		}
		resAttachExpired := owner.Post("/api/file_products", map[string]any{
			"name":  "Late",
			"cover": map[string]any{"id": pendingFile.ID},
		})
		if resAttachExpired.Status != http.StatusUnprocessableEntity {
			t.Fatalf("attach swept pending file = %d, want 422", resAttachExpired.Status)
		}
	})
}

func TestStorageNeeded(t *testing.T) {
	app := warp.New(warp.ConfigFrom(map[string]string{
		"DB_DRIVER": "sqlite",
		"DB_URL":    ":memory:",
	}))
	app.Use(data.Module(), moduleFunc{"products", func(a *warp.App) {
		db := data.For(a)
		s := data.NewStore[FileProduct](db, "file_products")
		data.Resource(a, "/file_products", s)
	}})
	err := app.Err()
	if err == nil || !strings.Contains(err.Error(), "list storage.Module() in app/modules.go") {
		t.Fatalf("app.Err() without storage.Module() = %v, want sentence with 'list storage.Module() in app/modules.go'", err)
	}

	// Codex finding: an accept= with an empty member or no member at all
	// (accept=, accept=,, accept= , , accept=|, accept=application/pdf|) is a
	// registration mistake in one sentence naming the model and the field.
	type BadAcceptEmpty struct {
		data.Record
		Doc *data.File `json:"doc" data:"file,accept="`
	}
	type BadAcceptComma struct {
		data.Record
		Doc *data.File `json:"doc" data:"file,accept=,"`
	}
	type BadAcceptSpacedComma struct {
		data.Record
		Doc *data.File `json:"doc" data:"file,accept= , "`
	}
	type BadAcceptPipe struct {
		data.Record
		Doc *data.File `json:"doc" data:"file,accept= | "`
	}
	type BadAcceptTrailingPipe struct {
		data.Record
		Doc *data.File `json:"doc" data:"file,accept=application/pdf|"`
	}
	for _, tc := range []struct {
		name      string
		modelName string
		reg       func(db *data.DB)
	}{
		{"accept=", "BadAcceptEmpty.Doc", func(db *data.DB) { data.NewStore[BadAcceptEmpty](db, "bad_a") }},
		{"accept=,", "BadAcceptComma.Doc", func(db *data.DB) { data.NewStore[BadAcceptComma](db, "bad_b") }},
		{"accept= , ", "BadAcceptSpacedComma.Doc", func(db *data.DB) { data.NewStore[BadAcceptSpacedComma](db, "bad_c") }},
		{"accept= | ", "BadAcceptPipe.Doc", func(db *data.DB) { data.NewStore[BadAcceptPipe](db, "bad_d") }},
		{"accept=application/pdf|", "BadAcceptTrailingPipe.Doc", func(db *data.DB) { data.NewStore[BadAcceptTrailingPipe](db, "bad_e") }},
	} {
		a := warp.New(warp.ConfigFrom(map[string]string{"DB_DRIVER": "sqlite", "DB_URL": ":memory:"}))
		a.Use(data.Module(), storage.Module(), moduleFunc{"bad", func(app *warp.App) {
			tc.reg(data.For(app))
		}})
		if err := a.Err(); err == nil || !strings.Contains(err.Error(), tc.modelName) {
			t.Fatalf("%s: app.Err() = %v, want registration mistake naming %s", tc.name, err, tc.modelName)
		}
	}
}

func TestUploadStreamingAndDeadline(t *testing.T) {
	// M9: Verify that the upload route is marked Streaming() (so it outlives a 1 s
	// REQUEST_TIMEOUT on a real listener) and enforces its own per-upload deadline
	// (answering 408 and cleaning up any .tmp file when a trickle exceeds it).
	storageDir := filepath.Join(t.TempDir(), "storage")
	vars := map[string]string{
		"DB_DRIVER":       "sqlite",
		"DB_URL":          "file:" + filepath.Join(t.TempDir(), "upload_timeout.db"),
		"STORAGE":         "local",
		"STORAGE_DIR":     storageDir,
		"STORAGE_MAX_MB":  "10",
		"REQUEST_TIMEOUT": "1s",
		"TRUSTED_ORIGINS": "http://127.0.0.1",
	}
	app := warp.New(warp.ConfigFrom(vars))
	app.Use(
		middleware.Module(middleware.LogTo(io.Discard)),
		data.Module(),
		storage.Module(),
		moduleFunc{"open", func(a *warp.App) {
			db := data.For(a)
			s := data.NewStore[OpenFileSubmission](db, "open_file_subs")
			data.Resource(a, "/open_file_subs", s)
		}},
	)
	ln := listenTCP(t)
	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- app.Run(runCtx, ln, nil) }()
	defer func() {
		cancel()
		<-done
	}()
	waitForServer(t, ln.Addr().String())
	baseURL := "http://" + ln.Addr().String()

	// Build a valid multipart payload for a PNG.
	var fullBody bytes.Buffer
	mw := multipart.NewWriter(&fullBody)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="file"; filename="slow.png"`)
	h.Set("Content-Type", "image/png")
	part, err := mw.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(validPNG)
	_ = mw.Close()
	payload := fullBody.Bytes()
	contentType := mw.FormDataContentType()

	// 1. Upload slower than REQUEST_TIMEOUT (1.3s > 1s): succeeds with 201 because
	// the upload route is marked with warp.Streaming().
	pr1, pw1 := io.Pipe()
	go func() {
		half := len(payload) / 2
		_, _ = pw1.Write(payload[:half])
		time.Sleep(1300 * time.Millisecond)
		_, _ = pw1.Write(payload[half:])
		_ = pw1.Close()
	}()
	req1, err := http.NewRequest(http.MethodPost, baseURL+"/api/files/open_file_subs/photo", pr1)
	if err != nil {
		t.Fatal(err)
	}
	req1.Header.Set("Origin", baseURL)
	req1.Header.Set("Content-Type", contentType)
	resp1, err := http.DefaultClient.Do(req1)
	if err != nil {
		t.Fatalf("slow upload past REQUEST_TIMEOUT failed: %v", err)
	}
	resp1.Body.Close()
	if resp1.StatusCode != http.StatusCreated {
		t.Fatalf("slow upload past REQUEST_TIMEOUT status = %d, want 201", resp1.StatusCode)
	}
	if countDiskFiles(t, storageDir) != 1 {
		t.Fatalf("disk files after slow upload = %d, want 1", countDiskFiles(t, storageDir))
	}

	// 2. Upload slower than the per-upload deadline (200ms override): cut at ~200ms
	// with 408 over a real TCP connection (receiving the 408 status and its sentence)
	// and leaves no .tmp or new file on disk.
	datahook.SetUploadTimeout(app, 200*time.Millisecond)
	defer datahook.SetUploadTimeout(app, 0)
	rawConn, err := net.DialTimeout("tcp", ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial upload server: %v", err)
	}
	defer rawConn.Close()
	_ = rawConn.SetDeadline(time.Now().Add(3 * time.Second))
	// Send HTTP request headers with a large Content-Length and only half the body,
	// then wait for the 200ms read deadline to expire and read the 408 HTTP response.
	half := len(payload) - 10
	reqHeader := fmt.Sprintf("POST /api/files/open_file_subs/photo HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n",
		ln.Addr().String(), baseURL, contentType, len(payload)+4096)
	began := time.Now()
	if _, err := io.WriteString(rawConn, reqHeader); err != nil {
		t.Fatalf("write upload request header: %v", err)
	}
	if _, err := rawConn.Write(payload[:half]); err != nil {
		t.Fatalf("write partial upload body: %v", err)
	}
	resp2, err := http.ReadResponse(bufio.NewReader(rawConn), nil)
	took := time.Since(began)
	if err != nil {
		t.Fatalf("reading 408 response from timed-out upload over real connection: %v", err)
	}
	bodyBytes, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusRequestTimeout || !strings.Contains(string(bodyBytes), "The upload took too long; send it again.") {
		t.Fatalf("timed-out upload response = %d (%s), want 408 with sentence", resp2.StatusCode, string(bodyBytes))
	}
	if took > 1*time.Second {
		t.Fatalf("timed-out upload took %v, want cut at ~200ms deadline", took)
	}
	if countDiskFiles(t, storageDir) != 1 {
		t.Fatalf("disk files after timed-out upload = %d, want 1 (no .tmp or second file left)", countDiskFiles(t, storageDir))
	}
}

func TestDescribeTwoResourcesSameModel(t *testing.T) {
	// R2-M3: When two resources in one app share the same model type (e.g.
	// FileProduct kept in both file_products and archive_products), Describe
	// records each resource's own upload paths on its routes so each resource's
	// dialog uploads through itself.
	app := warp.New(warp.ConfigFrom(map[string]string{
		"DB_DRIVER": "sqlite",
		"DB_URL":    ":memory:",
	}))
	app.Use(
		data.Module(),
		storage.Module(),
		moduleFunc{"products", func(a *warp.App) {
			db := data.For(a)
			s1 := data.NewStore[FileProduct](db, "file_products")
			s2 := data.NewStore[FileProduct](db, "archive_products")
			data.Resource(a, "/file_products", s1)
			data.Resource(a, "/archive_products", s2)
		}},
	)
	if err := app.Err(); err != nil {
		t.Fatalf("app.Err() = %v", err)
	}
	desc, err := app.Describe()
	if err != nil {
		t.Fatalf("app.Describe() = %v", err)
	}
	byRoute := map[string]map[string]string{}
	for _, r := range desc.Routes {
		if len(r.Uploads) > 0 {
			byRoute[r.Method+" "+r.Path] = r.Uploads
		}
	}
	if got := byRoute["POST /api/file_products"]["cover"]; got != "/api/files/file_products/cover" {
		t.Fatalf("POST /api/file_products cover upload = %q, want /api/files/file_products/cover", got)
	}
	if got := byRoute["PATCH /api/file_products/{id}"]["cover"]; got != "/api/files/file_products/cover" {
		t.Fatalf("PATCH /api/file_products/{id} cover upload = %q, want /api/files/file_products/cover", got)
	}
	if got := byRoute["POST /api/archive_products"]["cover"]; got != "/api/files/archive_products/cover" {
		t.Fatalf("POST /api/archive_products cover upload = %q, want /api/files/archive_products/cover", got)
	}
	if got := byRoute["PATCH /api/archive_products/{id}"]["cover"]; got != "/api/files/archive_products/cover" {
		t.Fatalf("PATCH /api/archive_products/{id} cover upload = %q, want /api/files/archive_products/cover", got)
	}
}
