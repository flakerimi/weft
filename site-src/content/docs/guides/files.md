---
title: Files
description: The storage module and *data.File fields - uploading images and files to /api/files/, attaching them to records, serving them with nosniff and sandbox, and FileUpload in EntityDialog and DataTable.
side: warp
order: 30
---

On this page you learn how an app keeps attachments on its records: the `storage` module (`github.com/flakerimi/weft/warp/storage`) writes uploaded files to disk, `*data.File` fields on a model link them in `_warp_files`, `data.Resource` registers the upload and download routes under `/api/files/`, and `EntityDialog` and `DataTable` draw `FileUpload` controls and thumbnails once `useFileFields()` is called.

## Setting it up

An app `weft create` makes lists `storage.Module()` after `data.Module()` in `app/modules.go`. It reads three settings from `.env` at start:

| Key | What it is | Default |
| --- | --- | --- |
| `STORAGE` | The storage backend (`local` is the only backend today) | `local` |
| `STORAGE_DIR` | The folder on disk where uploaded files are kept (`0700`) | `data/files` |
| `STORAGE_MAX_MB` | The default size limit in MiB for a field with no `max=` | `10` |

Files are kept on disk under `STORAGE_DIR/<key[0:2]>/<key>`, where `<key>` is 32 random hex characters (`0600`), confined through `os.OpenRoot`: a file is never named after the uploader's filename, which is kept as data in `_warp_files`. The SHA-256 hash is computed once while the upload streams to a `.tmp` file, before it is renamed into place, and serves as the download's strong `ETag`.

## A file field on a model

A file or image column is a `*data.File` pointer tagged `data:"image"` or `data:"file"`:

```go
type Product struct {
	data.Record
	Name   string     `json:"name" warp:"required,max=120,unique" data:"sort,search"`
	Cover  *data.File `json:"cover" data:"image,max=5MB"`
	Manual *data.File `json:"manual" data:"file,accept=application/pdf,max=20MB,public"`
}
```

With `weft scaffold`:

```sh
weft scaffold product name:string:required cover:image:max=5MB manual:file:accept=application/pdf:public
```

The `data` tag starts with `image` or `file` and takes up to three options:

- **`max=<size>`**: the field's size limit in `B`, `KB` or `MB` (`max=500KB`, `max=5MB`), overriding `STORAGE_MAX_MB`.
- **`accept=<mime>`** (on `file` only): allowed MIME types or `type/*` patterns separated by `|`, such as `accept=application/pdf|text/plain`. An `image` field always accepts `image/png`, `image/jpeg`, `image/gif` and `image/webp` — never SVG — and refuses `accept=`.
- **`public`**: anyone may `GET` the attached file without signing in. Nothing is public by default.

Add `warp:"required"` when a record cannot be saved without the file. A `data.File` by value, or a `*data.File` in an app without `storage.Module()`, is a registration mistake.

## Uploading, attaching and serving

For each `*data.File` field on a resource (`data.Resource(app, "/products", store, ...)`), Warp registers two routes under `/api/files/`:

| Route | Guarded by | What it does |
| --- | --- | --- |
| `POST /api/files/products/cover` | the resource's `create` options | Reads `multipart/form-data` (part `"file"`), sniffs the first 512 bytes with `http.DetectContentType`, checks the type and size, writes the file to `STORAGE_DIR`, and answers 201 with a pending `data.File` (`{ id, name, type, size }`) |
| `GET /api/files/products/{id}/cover` | the resource's `show` options, or open with `public` | Serves the file currently attached to product `{id}`'s `cover` field (or 404 when the record or field has none, or is soft-deleted) |

- **Sniffed types:** the client's `Content-Type` header is never trusted. A file whose bytes are HTML, SVG or script, even when named `photo.png` and sent as `image/png`, is refused by an `image` field with 422 (`fields.type`: `Send a PNG, JPEG, GIF or WebP image.`) and nothing is kept on disk; a `file` field checks its own `accept` list (`This field accepts application/pdf.`).
- **Upload deadline:** upload routes are marked `warp.Streaming()`, exempting them from `middleware`'s 30 s request timeout; each upload has its own deadline of `max(2 minutes, sizeLimit / 64 KB/s)`.
- **Attaching:** `POST /api/products` and `PATCH /api/products/{id}` take `{"cover": {"id": 12}}` (or `null` to clear it). Inside the transaction, the store checks that file `12` is `pending`, was uploaded for `products.cover`, and — when someone is signed in — was uploaded by the same user (`created_by`). A wrong or already-attached id answers 422 on the field, and the file stays as it was. Once attached, answers for the record populate `cover` with `{ id, name, type, size, url: "/api/files/products/1/cover" }`.
- **Replacing and deleting:** replacing a file, setting it to `null`, or hard-deleting its record deletes the old `_warp_files` row in the transaction and removes its bytes from `STORAGE_DIR` after the transaction commits. A soft-deleted record (`data.SoftRecord`) keeps its files while hidden from `GET`.
- **Pending sweep:** pending uploads older than 24 hours are swept at start and every hour (`storage.Sweep(ctx, app)` runs one pass immediately).
- **Safe delivery:** every download carries `X-Content-Type-Options: nosniff`, `Content-Security-Policy: sandbox`, `ETag: "<sha256>"` (answering 304 on `If-None-Match`), and `Cache-Control: private, no-cache` (`public, no-cache` for a `public` field): a cache asks again at each use and the ETag answers 304, since the URL names the record, not the file. Images (`image/png`, `image/jpeg`, `image/gif`, `image/webp`) and `application/pdf` are served `inline`; every other type is `Content-Disposition: attachment` with a sanitized filename.

## In Vue

`weft gen` writes `File` (`{ id, name, type, size, url? }`) on the record type, `{ id: number } | null` on its `…Input` twin, `format: 'image'` or `'file'` with `accept`, `max` and `upload` in `schema.<Name>Input`, and `api.<module>.uploads.<field>`.

Call `useFileFields()` once in the setup of the island that renders `DataTable` or `EntityDialog`:

```vue
<script setup vapor lang="ts">
import { useFileFields, type TableColumn } from '@weft/ui'
import { api, schema, type Product } from '../.weft-types/api.ts'

useFileFields()

const columns: TableColumn<Product>[] = [
  { key: 'name', label: 'Name', sortable: true, rowHeader: true },
  { key: 'cover', label: 'Cover' },
]
</script>

<template>
  <DataTable :resource="api.products" :schema="schema.ProductInput" :columns="columns" name="product" />
</template>
```

- `EntityDialog` renders a single-file `FileUpload` for each `image` or `file` field, wired to `uploadFile` on the field's upload route. While a file is uploading, submit is `aria-disabled`; once uploaded, the draft holds `{ id }`, and removing it on edit sends `null`.
- `DataTable` draws an unslotted `image` column as a 40×40 lazy thumbnail (`img.weft-table__thumb`) and a `file` column as a download link.
- To upload from a custom form with `FileUpload`, pass `:upload="(file, ctx) => uploadFile(api.products.uploads.cover, file, ctx)"` from `@weft/ui`.

## Everything it exports

```go
package storage // github.com/flakerimi/weft/warp/storage

type Option func(*module)
type FileStore = datahook.FileStore

func Module(opts ...Option) warp.Module
func SweepEvery(d time.Duration) Option
func Sweep(ctx context.Context, app *warp.App) error
```
