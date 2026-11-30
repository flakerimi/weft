package dbtest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
			data.Resource(app, "/file_products", products, data.PerAction(auth.Per("products")))
			data.Resource(app, "/soft_file_products", soft, data.PerAction(auth.Per("products")))
			data.Resource(app, "/other_file_docs", docs, data.PerAction(auth.Per("products")))
			data.Resource(app, "/restricted_file_docs", restricted, data.Each(auth.Can("users:read")))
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
		if err == nil && !d.IsDir() {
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
		if res := anon.Get(prod.Badge.URL); res.Status != http.StatusOK {
			t.Fatalf("signed-out GET public badge = %d, want 200", res.Status)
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

		// 3. A file 1 byte over max (badge has max=1KB = 1024 bytes) is refused with 413 in one sentence, and leaves no bytes on disk.
		tooBig := make([]byte, 1025)
		copy(tooBig, validPNG)
		resBig := uploadMultipart(t, owner, "/api/files/file_products/badge", "big.png", "image/png", tooBig)
		if resBig.Status != http.StatusRequestEntityTooLarge {
			t.Fatalf("1 byte over max status = %d, want 413 (%s)", resBig.Status, resBig.Body)
		}
		if n := countDiskFiles(t, fa.storageDir); n != 0 {
			t.Fatalf("disk files after refused uploads = %d, want 0", n)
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
		if countDiskFiles(t, fa.storageDir) != 1 {
			t.Fatalf("disk files after create = %d, want 1", countDiskFiles(t, fa.storageDir))
		}

		// 2. Replace with file 2: f1's row and bytes are deleted after commit; f2 is served.
		f2 := uploadCover("two.png")
		if countDiskFiles(t, fa.storageDir) != 2 {
			t.Fatalf("disk files before replace = %d, want 2", countDiskFiles(t, fa.storageDir))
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
		if countDiskFiles(t, fa.storageDir) != 1 {
			t.Fatalf("disk files after replace = %d, want 1 (f1 removed)", countDiskFiles(t, fa.storageDir))
		}

		// 3. Rolled-back update keeps the old file (f2) and its bytes on disk.
		f3 := uploadCover("three.png")
		boom := errors.New("rollback replace")
		err := fa.db.Tx(ctx, func(txCtx context.Context) error {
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

		// Advance clock 25 hours and run Sweep.
		now = now.Add(25 * time.Hour)
		if err := storage.Sweep(ctx, fa.app); err != nil {
			t.Fatalf("storage.Sweep = %v", err)
		}

		// Pending file is gone from disk and cannot be attached; attached file remains and serves 200.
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
}
