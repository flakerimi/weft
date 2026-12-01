# Files and Live Data (0.4.0, W6) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A Weft app keeps files on its records, and its pages update as data changes. That takes four parts:
- attachments on `image` and `file` fields, uploaded with `FileUpload` and served under `/api/files/`;
- events after commit, streamed to the browser as server-sent events at `/api/live`;
- `useLive`, `useLiveSeries` and a `live` table;
- five charts that take live data.

**Architecture:**
- **Warp's core** gains three things:
  - hooks that run after a transaction commits;
  - a request context that ends when shutdown starts;
  - a way for a module to check a request's permission outside a route.
- **`warp/events`** is an in-process bus that delivers after commit, and stores emit to it.
- **`warp/live`** streams a bus's topics to the browser, checked against the session's permissions.
- **`warp/data`** learns a `data.File` field kind, kept in a `_warp_files` table.
- **`warp/storage`** keeps the bytes on disk. `data.Resource` serves a record's files with that record's own `show` permission.
- **In Vue:**
  - `EntityDialog` and `DataTable` draw `image` and `file` fields with `FileUpload`;
  - `useLive` shares one `EventSource` per page;
  - the charts are SVG drawn by Vapor components.

**Tech Stack:**
- Go 1.26, standard library only in `warp/`;
- Vue (the latest 3.6 build), Vapor;
- `@weft/themes` tokens;
- SQLite, PostgreSQL 18 and MySQL 8.4 through `warp/data`;
- podman for `dbtest` and `scripts/linux-test.sh`.

**Spec:** `docs/superpowers/specs/2026-11-23-warp-design.md`: its module table (`storage`, `events`, `live`), "What changes" (lines 46 and 47), and the W6 row with its shutdown note (line 263). The calls of 2026-11-30 18:45 in `coord.md` are copied under "Calls" below.

## Global Constraints

- **The standard library only** in `warp/`, including `warp/storage`, `warp/events` and `warp/live`. No driver, and no package from outside `std`. Drivers stay in `dbtest/` and `examples/shop/`.
- **No new npm dependency.** The charts are drawn by hand in SVG, with no chart library.
- **Vapor only:** every component is `<script setup vapor lang="ts">`.
- **Styles use only `--weft-*` tokens**, each with a fallback. New tokens (the chart colours) go in `@weft/themes`, in every theme.
- **Error messages** are one sentence that names the file or setting and says what to do.
- **The names fixed by the spec:**
  - settings: `STORAGE` (only `local` in 0.4.0), `STORAGE_DIR` (default `data/files`), `STORAGE_MAX_MB` (default `10`) and `LIVE` (`on` or `off`, default `on`);
  - modules: `storage.Module()`, `events.Module()` and `live.Module()`;
  - in Vue: `events.On` and `Emit`, `useLive`, `useLiveSeries`, `FileUpload`, `LineChart`, `AreaChart`, `BarChart`, `DonutChart` and `Sparkline`;
  - the routes `/api/files/` and `/api/live`.
- **Nothing is rendered, compressed or hashed per request.** A file's hash is computed once, at upload. There's no image resizing.
- **Page budgets are never raised** without the owner's yes. Each new component page fits the gallery's 17 KB.
- **Docs describe the code as it is.** What 0.4.0 leaves out goes in `site-src/content/docs/coming-next.md`: S3 storage, signed URLs, image resizing, and a shared bus for several instances.
- **Every database test runs on all three engines** (`engines(t, …)` in `dbtest`). Podman containers are labelled per run, with `--tmpfs` and `--rm`. Never touch `common_*`.
- **GitHub CI is off** (2026-11-30). Before a task is called done:
  - the full suite in `AGENTS.md` passes on the Mac without `-short`;
  - `scripts/linux-test.sh` passes for Linux.

## Calls

These are the owner's standing order; the calls are Fable's, made 2026-11-30. A builder doesn't reopen them; a question about one goes to Fable in `coord.md`.

1. **Who may read a file:** whoever may read its record. The `GET` route of a record's file has the same route options as that resource's `show`. A field opts in to being public with the tag `public`. Nothing is public by default. No signed URLs.
2. **Where files are kept:** on disk under `STORAGE_DIR`, named by a random key, never by the uploader's name, which is kept as data. The SHA-256 taken at upload is the ETag.
3. **What may be uploaded:**
   - The type is sniffed with `http.DetectContentType` and checked against the field's `accept`; the client's header is never trusted.
   - The size is limited by the field's `max`, or else by `STORAGE_MAX_MB`.
   - An `image` field accepts `image/png`, `image/jpeg`, `image/gif` and `image/webp`, never SVG.
   - Files are served with `X-Content-Type-Options: nosniff` and `Content-Security-Policy: sandbox`. Images and PDFs are inline; anything else is `Content-Disposition: attachment`.
4. **Lifecycle:**
   - An upload makes a pending file, which a create or update then attaches.
   - A pending file is removed after 24 h.
   - Replacing a file, clearing it, or hard-deleting its record deletes the old file's row in the transaction, and its bytes after commit.
   - A soft-deleted record keeps its files.
   - An upload is guarded by the resource's `create` options.
5. **Events are hints, not a log.**
   - Ids rise within one process.
   - A ring keeps the last 1000 events or 5 minutes, whichever is fewer.
   - `Last-Event-ID` inside the ring replays what was missed. Outside it, the client gets one `reset`, and `useLive` re-reads its data.
   - Nothing is replayed from the database.
6. **After commit only:**
   - a store emits `<table>.created`, `.updated` and `.deleted` with `{"id": n}`, and a bulk delete one `<table>.changed` with `{"count": n}`, only once the transaction commits;
   - `events.Emit` inside a transaction waits for the commit too;
   - a rollback sends nothing.
7. **Who receives what:**
   - a topic declares its permission: a store's topic gets the permission of its resource's `list` route, and an app's topic is declared with `(*Bus).Topic`;
   - a stream is checked when it opens, and again at every heartbeat (25 s), and is closed when the session no longer allows it;
   - an undeclared topic is refused.
8. **Delivery:**
   - each stream has a 64-event buffer, and a stream that overflows is closed;
   - a heartbeat comment `: ping` goes out every 25 s;
   - streams are capped by `LIVE_MAX_STREAMS` (default 1000; more get 503);
   - shutdown ends every stream at once;
   - one process only.
9. **Timeouts:** `/api/live` and the upload routes are exempt from the server's per-request timeouts (`WrapAll`'s 30 s). An upload's own deadline is the size limit at 64 KB/s or 2 minutes, whichever is longer. Fable's call, made while writing this plan.
10. **The template** lists `middleware`, `data`, `mail`, `events`, `storage`, `auth`, `live` and `hello`, in that order. Fable's call, made while writing this plan.

## Review Focus

1. **A file whose bytes are HTML, SVG or script**, named `photo.png` and sent as `image/png`: it is refused as the wrong type. Even an allowed file can never run on the app's origin (`nosniff` and `sandbox`). The test is in Task 4.
2. **A stream that outlives the server's 30 s request timeout, or a stop:** it stays open past 30 s, and a stop with one open finishes in under 2 s. The tests are in Tasks 1 and 3.
3. **A user whose role is lowered, or who signs out in another tab, while a stream is open:** their stream closes within one heartbeat. The test is in Task 3.
4. **A pending file's id attached by someone else**, or to another table or field: refused with a field error, and the file stays pending. The test is in Task 4.
5. **A transaction that rolls back after a store write and an `Emit`:** no event reaches a handler or a stream. Likewise, a soft delete emits `deleted`. The tests are in Tasks 2 and 3.

---

## Order and owners

1. **Task 1 goes first**: the others all use it.
2. **Then the server work, in two independent tracks for Argon:** Tasks 2 and 3 (events, then live), and Task 4 (files).
3. **The Vue work, which builders take once its server task is in:**
   - Task 5 needs 4;
   - Task 6 needs 3;
   - Tasks 7 and 8 need 6 for their live examples, but can start on their static drawing.
4. **Last:** Task 9 needs everything before it.

Each task goes through a review (Fable's reviewer, plus Codex's second review) before the next one that depends on it starts.

---

### Task 1: Warp's core: after-commit hooks, shutdown that ends requests, permission checks outside a route

**Files:**
- Create: `warp/commit.go`, `warp/commit_test.go`
- Modify: `warp/run.go` (the server's `BaseContext`, `Stop`'s drain and its error), `warp/app.go` (`PermissionOf`, `Streaming`), `warp/data/module.go` (`Tx`), `warp/auth/guard.go` (`Check`), `warp/middleware` (no request timeout for a route marked `Streaming`)
- Test: `warp/run_test.go`, `dbtest/commit_test.go`, `warp/auth/guard_test.go`

**Interfaces:**
- Produces:
  - `warp.AfterCommit(ctx context.Context, fn func(ctx context.Context))`: inside a transaction begun with `WithCommitHooks`, `fn` runs after it commits and never if it rolls back. With no transaction, `fn` runs at once. It attaches to the innermost transaction in `ctx`, and a finished, rolled-back transaction drops it. `fn`'s `ctx` is the context the outermost transaction was begun with: the request's values, no transaction, and not ended with it, so a hook may write in a transaction of its own. (Call, Fable, 2026-11-30, review I4.)
  - `warp.WithCommitHooks(ctx context.Context, owner any) (context.Context, func(committed bool))`. `data.Tx` calls it with its `*DB`, and a store defers only to its own database's transaction (`warp.AfterCommitFor(ctx, owner, fn)`). The hooks run in the order they were added, after the transaction's connection is released. A panic in one is recovered and logged, and the rest still run. A nested `Tx` on the same owner shares the outer one's hooks. (Call, review I3.)
  - At a stop, only requests to `Streaming` routes end at once. Every other request keeps its context through the drain, and is cancelled only when the 10 s run out. (Call, review C1.)
  - `warp.PermissionOf(opts ...warp.RouteOption) string`: the permission `warp.Permission` recorded among `opts`, or `""`.
  - `warp.Streaming() warp.RouteOption` marks a route that streams or takes a large body. `middleware`'s per-request timeout (and `WrapAll`'s) leaves it alone (Call 9).
  - `auth.Check(r *http.Request, permission string) (auth.User, error)`: exactly `Can`'s decision. It returns `nil` when allowed, or the same 401 or 403 errors (`warp.WriteError` writes them). Without the auth module, it returns the error sentence `Can` uses.
  - The server's request contexts end when `Stop` starts draining, and `Stop`'s error is the real one, not always a timeout.

- [ ] **Step 1: Write the failing tests.**
  - `TestAfterCommitRunsOnlyOnCommit`: three hooks run in order after commit; none run after a rollback; one hook's panic doesn't stop the next.
  - In `dbtest`, `TestTxRunsHooksAfterCommitAllEngines`:
    - a store write plus `warp.AfterCommit` inside `db.Tx`;
    - the hook sees the committed row from a second connection;
    - after `fn` returns an error, the hook never runs;
    - a nested `Tx` hook runs once, after the outer commit.
  - `TestStopEndsOpenRequestsAtOnce`: a handler that blocks on `r.Context().Done()`; `Stop` returns in under 2 s with a nil error, where today it takes 10 s.
  - `TestPermissionOf`: `PermissionOf(auth.Can("x:read"))` is `"x:read"`, and with no permission it's `""`.
  - `TestStreamingRouteHasNoTimeout`: with `middleware.Module()` and a 1 s timeout set in the test, a `Streaming` route still writes at 3 s, while an ordinary one is cut at 1 s.
  - `TestCheckMatchesCan`: for each role and the signed-out case, `Check`'s answer equals the status `Can` gives on a route.
- [ ] **Step 2: Run them, and see each fail for the reason expected.**
  Run: `go test -count=1 -run 'TestAfterCommit|TestStopEnds|TestPermissionOf|TestCheckMatchesCan' ./warp/...`, and `(cd dbtest && go test -count=1 -run TestTxRunsHooks .)`.
- [ ] **Step 3: Implement.**
  - The hooks: a list behind a mutex in a context value.
  - `Run` and `Serve` set `http.Server.BaseContext` to a context that `Stop` cancels before `Shutdown`.
- [ ] **Step 4: Run them, and see them pass**, plus `go test ./warp/...` and the whole of `dbtest`.
- [ ] **Step 5: Commit:** `Warp: hooks after commit, requests ended when a stop begins, and auth.Check`.

### Task 2: `warp/events`, and the stores' events

**Files:**
- Create: `warp/events/events.go`, `warp/events/events_test.go`
- Modify: `warp/data/store.go` (emit after `Create`, `Update`, `Delete`, `DeleteBy` and `DeleteBefore`), `warp/data/resource.go` (declare the store's topic)
- Test: `dbtest/events_test.go`

**Interfaces:**
- Consumes: `warp.AfterCommit`, `warp.PermissionOf` (Task 1).
- Produces:
  - `events.Module() warp.Module`, named `"events"`. It has no settings.
  - `events.For(app *warp.App) *events.Bus` returns nil when the app doesn't list the module. Every method on a nil `*Bus` does nothing, so `warp/data` needs no check.
  - `type Event struct { ID uint64; Name, Topic string; Data json.RawMessage; At time.Time }`. `Topic` is `Name` up to its first dot.
  - `(*Bus).Emit(ctx context.Context, name string, data any) error`:
    - `name` must be `<topic>.<action>`, in lowercase letters, digits and `_`. Anything else is an error sentence.
    - `data` is marshalled at `Emit`.
    - Delivery goes through `warp.AfterCommit`.
  - `(*Bus).On(pattern string, fn func(ctx context.Context, e Event))`:
    - `pattern` is a name, `<topic>.*` or `*`;
    - handlers run in the emitter's goroutine after commit, in emit order, given the hook's `ctx` (no transaction; see Task 1);
    - a panic is recovered and logged.
  - `(*Bus).Topic(topic, permission string)` declares who may read a topic. Declaring it twice with different permissions is a registration mistake.
  - `(*Bus).Subscribe(topics []string) (<-chan Event, func())` is for `live`. Its channel holds 64 events, and is closed when the subscriber falls 64 behind. The func unsubscribes.
  - `(*Bus).Since(id uint64) ([]Event, bool)` gives the ring's events after `id`. The `bool` is false when `id` is older than the ring (1000 events or 5 minutes).
  - `(*Bus).Permission(topic string) (string, bool)`.
  - `data.Resource` calls `events.For(app).Topic(<table>, warp.PermissionOf(<list route's options>...))`.

- [ ] **Step 1: Write the failing tests.**
  - `TestEmitWaitsForCommit` (unit, with a fake hook context);
  - `TestNamesAreChecked` (`"Products.Created"`, `"products"` and `"a.b c"` are each refused in one sentence);
  - `TestOnPatterns`;
  - `TestSubscribeOverflowCloses`;
  - `TestSinceRing` (1001 events: `Since(0)` is false; a 5-minute gap, with a settable clock, is false);
  - in `dbtest`, `TestStoreEventsAllEngines`:
    - create, update and delete give `products.created`, `.updated` and `.deleted` with `{"id":n}`, in order, after commit;
    - a soft delete gives `deleted`;
    - `DeleteBy` gives one `products.changed` with `{"count":n}`;
    - a store write inside a `Tx` that returns an error gives nothing;
    - an app without `events.Module()` still works.
- [ ] **Step 2: Run them, and see them fail.**
- [ ] **Step 3: Implement.** The ring is a fixed slice of 1000 with an insertion clock.
- [ ] **Step 4: Run them, and see them pass**, plus `go test ./warp/...` and `dbtest`.
- [ ] **Step 5: Commit:** `Events: a bus that delivers after commit, and the stores' created, updated, deleted and changed`.

### Task 3: `warp/live`: server-sent events at `/api/live`

**Files:**
- Create: `warp/live/live.go`, `warp/live/live_test.go`
- Test: `dbtest/live_test.go`

**Interfaces:**
- Consumes: `events.For`, `Subscribe`, `Since` and `Permission` (Task 2); `auth.Check` and `warp.Streaming` (Task 1). `/api/live` is registered with `warp.Streaming()`.
- Produces:
  - `live.Module() warp.Module`, named `"live"`, which needs `events`. It has two settings:
    - `LIVE`: `on`, the default, or `off`, which registers no route;
    - `LIVE_MAX_STREAMS`: default 1000. Any other value is a start error naming the setting.
  - `GET /api/live?topic=a&topic=b` (with `last=<id>` as an alternative to the `Last-Event-ID` header). It answers:
    - 404 for an undeclared topic;
    - `Check`'s 401 or 403 for a topic not allowed;
    - 503 past the stream cap.

    Otherwise it streams `text/event-stream`:
    - `retry: 3000`, `id: <boot>-<n>` and `event: ready` with `data: {}` first, so script reads the accepted cursor before any business event;
    - each event as `id: <ID>`, `event: <Name>` and `data: <json>`;
    - `: ping` every 25 s;
    - one `event: reset` with `data: {}` when `last` is outside the ring.
  - The stream is closed in three cases:
    - at a heartbeat whose `Check` fails;
    - when the subscriber's buffer overflows;
    - at once, on `Stop`.

- [ ] **Step 1: Write the failing tests**, each in `dbtest` on all three engines, through a real HTTP stream:
  - `TestLiveStreamsCommittedEvents`;
  - `TestLiveRefusesUndeclaredAndForbidden`: a viewer is allowed `products` and refused a topic declared `secret:read`, and someone signed out gets 401;
  - `TestLiveReplaysOrResets`: with `last` inside the ring, the missed events come in order; outside it, exactly one `reset`;
  - `TestLiveClosesWhenRoleLowered`: change the role, and the stream ends within one heartbeat. The heartbeat interval is settable in tests;
  - `TestLiveOutlivesRequestTimeout`: with `middleware.Module()` listed and the timeout set to 1 s in the test, the stream is still open at 3 s;
  - `TestStopEndsStreams`: a stop with two streams open takes under 2 s;
  - `TestRollbackSendsNothing`;
  - `TestLiveOff`: `LIVE=off` gives 404.
- [ ] **Step 2: Run them, and see them fail.**
- [ ] **Step 3: Implement.**
  - Flush after every event.
  - Check every requested topic before writing the header.
  - Write the stream with a `ResponseController` and per-write deadlines.
- [ ] **Step 4: Run them, and see them pass**, plus `go test ./warp/...`, `dbtest` and `scripts/linux-test.sh`.
- [ ] **Step 5: Commit:** `Live: server-sent events at /api/live, checked at every heartbeat, ended at a stop`.

### Task 4: Files: the `data.File` field and `warp/storage`

**Files:**
- Create: `warp/data/file.go` (the field kind, `_warp_files`, attach and detach), `warp/storage/storage.go` (disk, the sweeper), `warp/storage/storage_test.go`
- Modify: `warp/data/table.go` (the column, the startup checks), `warp/data/store.go` (attach in `Create` and `Update`; remove after commit), `warp/data/resource.go` (the two file routes), `warp/describe.go` (the field's `format`, `accept`, `max` and `upload`)
- Test: `dbtest/files_test.go`

**Interfaces:**
- Consumes: `warp.AfterCommit` and `warp.Streaming` (Task 1).
- Produces:
  - **`type data.File`:** `struct { ID int64 \`json:"id"\`; Name string \`json:"name"\`; Type string \`json:"type"\`; Size int64 \`json:"size"\`; URL string \`json:"url,omitempty"\` }`.
  - **A model field:** `Cover *data.File \`json:"cover" data:"image,max=5MB"\``, or `data:"file,accept=application/pdf,max=20MB"`, with `public` allowed in either.
  - **Its column:** a nullable integer `<column>` holding the file's id, with a foreign key to `_warp_files(id)`.
  - **On read:** `URL` is `/api/files/<table>/<id>/<field>`.
  - **On write:** the client sends `{"id": n}` or `null`. Anything else is a 422 field error: `upload the file again`.
  - **The `_warp_files` table:** `id`, `key` (32 random hex characters, unique), `name`, `type`, `size`, `sha256`, `status` (`pending` or `attached`), `owner_table`, `owner_id`, `owner_field`, `created_by` (nullable), `created_at`.
  - **`storage.Module() warp.Module`**, named `"storage"`, which needs `data`. Settings:
    - `STORAGE=local`; anything else is a start error;
    - `STORAGE_DIR`, created at start with mode 0700;
    - `STORAGE_MAX_MB`.

    It `warp.Provide`s a `data.FileStore`: `interface { Save(ctx, r io.Reader) (key, sha256 string, size int64, err error); Open(key string) (io.ReadSeekCloser, error); Remove(key string) error }`. Its sweeper removes pending files over 24 h old, hourly, and once at start.
  - **A model with a `data.File` field and no `storage.Module()`** is a registration mistake: `list storage.Module() in app/modules.go`.
  - **`data.Resource` registers two routes per file field:**
    - `POST /api/files/<table>/<field>`, with the resource's `create` options and `warp.Streaming()`. It takes multipart `file`, and answers 201 with a pending `data.File` (no `URL`).
    - `GET /api/files/<table>/{id}/<field>`, with the resource's `show` options, or none when the field is `public`. It answers 404 for a record without a file or a soft-deleted record, and serves through `http.ServeContent` with these headers: ETag `"<sha256>"`, `nosniff`, `sandbox`, and inline or attachment by type.
  - **An attach is refused unless the file is pending**, for the same table and field, and was uploaded by the same user (when auth is listed). Otherwise it's a 422 field error.

- [ ] **Step 1: Write the failing tests** in `dbtest`, on all three engines, against a temp `STORAGE_DIR`:
  - `TestUploadAttachServe`: upload a PNG, create with `{"cover":{"id":n}}`, `GET` the URL, and check the bytes, the ETag, `If-None-Match` giving 304, and the headers;
  - `TestFileReadFollowsTheRecord`: the owner and a viewer get 200, someone signed out 401, and a role without `products:read` 403; a `public` field gives 200 to anyone;
  - `TestUploadRefusals`: HTML named `photo.png` is refused (422 `type`); a file 1 byte over `max` is refused (413, in one sentence); SVG on an `image` field is refused;
  - `TestAttachRefusals` (Review Focus 4): another user's pending file, another table's, an attached one, and an unknown id are each a 422 field error, and the file stays pending;
  - `TestReplaceClearDelete`: replacing or clearing a file deletes the old row and, after commit, its bytes; a rolled-back update keeps the old file; a hard delete removes it; a soft delete keeps it;
  - `TestPendingSweep`: with a settable clock, a pending file is gone 24 h later, and an attached one stays;
  - `TestStorageNeeded`: the registration mistake.
- [ ] **Step 2: Run them, and see them fail.**
- [ ] **Step 3: Implement.**
  - Write to `<dir>/<key[0:2]>/<key>.tmp`, then rename.
  - Sniff the first 512 bytes.
  - Bytes written for an upload whose transaction never commits are removed.
- [ ] **Step 4: Run them, and see them pass**, plus `go test ./warp/...`, `dbtest`, `go test ./cmd/weft -run TestGen` (the typed client knows `data.File`) and `scripts/linux-test.sh`.
- [ ] **Step 5: Commit:** `Files: data.File fields, kept by warp/storage, served with their record's permission`.

### Task 5: Files in Vue: upload, the dialog and the table

**Files:**
- Create: `packages/ui/src/data/upload.ts` (`uploadFile`)
- Modify: `packages/ui/src/data/entity.ts` (`'image' | 'file'` control kinds from a rule's `format`), `EntityDialog.vue`, `DataTable.vue`, their `.docs.md` files and examples, and `cmd/weft/gen.go` (`File` in the typed client)
- Test: `packages/ui/test/data/upload.test.ts`, `entity-dialog.test.ts`, `data-table.test.ts`

**Interfaces:**
- Consumes: the field's `format` (`image` or `file`), `accept`, `max` and `upload` (its POST path), as `Describe` gives them (Task 4).
- Produces:
  - **`uploadFile(url: string, file: File, opts?: { signal?: AbortSignal; onProgress?: (fraction: number) => void }): Promise<FileRef>`**, where `FileRef = { id: number; name: string; type: string; size: number; url?: string }`. It uses `XMLHttpRequest`, which can report upload progress, as same-origin multipart. A non-2xx answer rejects with the `ApiError` shape `DataTable` already reads.
  - **`useFileFields()`:** a page whose table or dialog has `image` or `file` fields calls it once, as `useDateFields()` is called for dates, so a page without them carries none of `FileUpload`'s CSS. Without the call, a file field draws a read-only line with the file's name, and warns once in dev. (Call, Fable, 2026-12-01: `/components/data-table` would otherwise pass its budget.) `weft scaffold` writes the call (Task 9).
  - **`EntityDialog`, once `useFileFields()` is called:**
    - draws an `image` or `file` field as a single `FileUpload`, with its `accept` and `max-size`, and `upload` set to `uploadFile` on the resource's upload path (`RouteInfo.Uploads`);
    - the field's state becomes `{ id }` once uploaded;
    - the record's current file is shown and can be removed, which sends `null`;
    - an unchanged file field isn't sent in a PATCH.
  - **`DataTable`:** an `image` column shows a 40 px thumbnail (`loading="lazy"`, `alt` set to the file's name), and a `file` column shows a link with the name.

- [ ] **Step 1: Write the failing tests:**
  - `uploadFile`'s progress, abort and error shape, with a stubbed `XMLHttpRequest`;
  - the dialog uploads, then saves `{ cover: { id } }`;
  - removing sends `null`;
  - an edit that leaves the file alone doesn't send `cover`;
  - the table's thumbnail and link.
- [ ] **Step 2: Run them, and see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run them, and see them pass**, plus `pnpm test`, `pnpm typecheck`, `pnpm catalog`, `scripts/site.sh build` (with no budget raised) and `go test ./cmd/weft -run TestGen`.
- [ ] **Step 5: Commit:** `UI: image and file fields upload with FileUpload, and show in DataTable`.

### Task 6: `useLive`, `useLiveSeries`, and a live `DataTable`

**Files:**
- Create: `packages/ui/src/live/live.ts`, `packages/ui/src/live/useLive.docs.md`
- Modify: `packages/ui/src/index.ts`, `DataTable.vue` (the `live` prop) and its docs and an example
- Test: `packages/ui/test/live/live.test.ts`, `packages/vite/test/live-island.test.ts`

**Interfaces:**
- Consumes: the `/api/live` wire format (Task 3).
- Produces:
  - **`useLive(topic: string | string[], on: (e: LiveEvent) => void, opts?: { onReset?: () => void }): { connected: Readonly<Ref<boolean>> }`**, where `LiveEvent = { id: number; name: string; topic: string; data: unknown }`. Its behaviour:
    - one `EventSource` per page for the union of the topics in use;
    - a topic added or removed reopens it with `last` set to the last id seen;
    - it's closed when the last user unmounts;
    - it does nothing on the server.
    - On a 401 or 403 it calls `sessionEnded()` and stops. On any other failure (`EventSource` never retries a non-200, such as a 503 past the stream cap) it reopens after a backoff of 1, 2, 4, then 8 s at most, with `last` set to the last id seen.
    - It reopens with `last=` only when it opens a new `EventSource`; the stream itself prefers the browser's `Last-Event-ID` (Task 3's review, I2).
  - **`useLiveSeries(topic: string, pick: (e: LiveEvent) => number | null, opts?: { max?: number }): { points: Readonly<Ref<{ t: number; v: number }[]>> }`.** `max` defaults to 100, and `pick` returning `null` skips the event.
  - **`DataTable`'s `live?: string | string[]`:** on an event or a `reset`, it re-reads the current page, at most once per 300 ms, keeping the page, sort and selection.

- [ ] **Step 1: Write the failing tests:**
  - one `EventSource` is shared by two `useLive` calls on the same page;
  - adding a topic reopens it with `last`;
  - `reset` calls `onReset`;
  - a 401 calls `sessionEnded`;
  - `useLiveSeries` keeps `max` points;
  - `DataTable` with `live` re-reads once for a burst of 5 events;
  - an island hydrates without a warning and opens no stream before it mounts.
- [ ] **Step 2: Run them, and see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run them, and see them pass**, plus `pnpm test`, `pnpm typecheck`, `pnpm catalog` and `scripts/site.sh build`.
- [ ] **Step 5: Commit:** `UI: useLive, useLiveSeries, and DataTable's live`.

### Task 7: Charts I: `Sparkline`, `LineChart`, `AreaChart`

**Files:**
- Create: `packages/ui/src/charts/chart.ts` (scales, ticks, the data table each chart carries), `Sparkline.vue`, `LineChart.vue` and `AreaChart.vue` with their `.docs.md` files and `examples/<Name>/` (each: `basic.vue`, plus one `live.vue` fed by a timer in `useLiveSeries`'s `{ t, v }` shape, its comment and docs showing the real call. Call, Fable, 2026-12-01: the gallery has no `/api/live`, and a stream per visitor on the public site is not worth it; `useLiveSeries` with a chart is proved against a real server by the shop's `SalesChart` in Task 9's browser test.), and `charts.css`. Add `--weft-chart-1` to `--weft-chart-6` to every theme in `@weft/themes`.
- Test: `packages/ui/test/charts/*.test.ts`

**Interfaces:**
- Produces:
  - `type ChartSeries = { name: string; points: { x: number | string | Date; y: number }[] }`.
  - `LineChart` and `AreaChart`, with these props:
    - `series: ChartSeries[]` and `label: string`;
    - `xFormat?: (x) => string` and `yFormat?: (y: number) => string`;
    - `stacked?: boolean`, on `AreaChart` only.
  - `Sparkline`, with the props `values: number[]`, `label: string` and `area?: boolean`.
  - **Every chart:**
    - is an `<svg role="img" aria-label="{label}">` sized to its container with `useWidth`;
    - carries a visually hidden `<table>` of its data;
    - shows a tooltip of the nearest point on pointer hover, and, on touch, on a press;
    - its points are reachable with the arrow keys when it has focus;
    - draws nothing animated under `prefers-reduced-motion`;
    - redraws in place when its data changes, with no remount.

- [ ] **Step 1: Write the failing tests:**
  - the scale and tick choices (round numbers, at most 6 ticks);
  - the hidden table matches the data;
  - an empty series draws its "No data" state;
  - arrow keys move the tooltip;
  - an array growing redraws without remounting.
- [ ] **Step 2: Run them, and see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run them, and see them pass**, plus `pnpm test`, `pnpm typecheck`, `pnpm catalog`, `node scripts/sizes.ts` and `scripts/site.sh build`. Each page must fit 17 KB, with no budget raised.
- [ ] **Step 5: Commit:** `Charts: Sparkline, LineChart and AreaChart`.

### Task 8: Charts II: `BarChart`, `DonutChart`

**Files:**
- Create: `BarChart.vue` and `DonutChart.vue` with their docs and examples (`basic.vue`, `live.vue`)
- Test: `packages/ui/test/charts/bar.test.ts`, `donut.test.ts`

**Interfaces:**
- Consumes: `chart.ts` and `ChartSeries` (Task 7).
- Produces:
  - `BarChart`, with the props `series: ChartSeries[]`, `label`, `horizontal?: boolean`, `stacked?: boolean`, `xFormat?` and `yFormat?`.
  - `DonutChart`, with these props:
    - `items: { label: string; value: number }[]`, `label`;
    - `total?: string`, the centre text;
    - `format?: (v: number) => string`.

    Slices under 1% are drawn and named in the table, not dropped.

- [ ] **Steps 1 to 5,** as in Task 7. The tests cover:
  - negative bars;
  - a stack's totals;
  - donut slices summing to the circle;
  - a zero total's "No data".

  **Commit:** `Charts: BarChart and DonutChart`.

### Task 9: Scaffold, template, shop, docs, and the app tests

**Files:**
- Modify:
  - `cmd/weft/scaffold.go` (remove `image` and `file` from `futureTypes`; `cover:image` and `cv:file`, with `:public`), `scaffold_gen.go` (the model field, the story test uploading a 1×1 PNG, and the pages' table and dialog), and the generated table's `live="<plural>"`;
  - `templates/app/app/modules.go.tmpl` (Call 10), its `.env.sample` (the settings, commented);
  - `examples/shop` (a product `image`, the products table live, a chart on a page with `useLiveSeries`: `ProductsActivity`, a `Sparkline` of the changes to the products as they come. Call, Fable, 2026-12-02: the shop has no sales to chart, so it is named for what it draws);
  - the docs: new guides `files.md` and `live.md`, the charts in the gallery, `reference/cli.md` and `scaffold.md`, `coming-next.md`, the `weft-go` and `weft-site` skills, the template's `AGENTS.md`, root `AGENTS.md` and the CHANGELOG's Unreleased section;
  - `cmd/weft/upgrade.go`: a 0.0.26 app is told to list `events.Module()`, `storage.Module()` and `live.Module()` if it wants them. It is told, never edited.
- Test: `cmd/weft/scaffold_test.go`, `cmd/weft/testdata/scaffold-browser.mjs`, `examples/shop/test/browser.mjs`, `site-src/docs_test.go`

- [ ] **Step 1: Write the failing tests:**
  - `TestScaffoldImageAndFileFields`: the model and the tags are right, and the story test passes;
  - in the browser, on a created app:
    - an owner uploads a cover, saves, sees its thumbnail, and opens its URL (200);
    - signed out, the same URL is 401;
    - in a second tab, the products table shows a product created in the first within 2 s;
    - after the server restarts, the table re-reads once, via `reset`;
  - `TestShopInBrowser` gains the image and the live table;
  - `site-src`'s docs test names the new guides, and a budget check covers each new page.
- [ ] **Step 2: Run them, and see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run the full suite** in `AGENTS.md` without `-short`, plus `scripts/linux-test.sh` and `scripts/shop.sh test`.
- [ ] **Step 5: Commit:** `Scaffold, template, shop and docs: files and live data`.

Then the final whole-branch review (Fable's reviewer plus Codex), the fixes, merge, and publish as the next 0.0.x.
