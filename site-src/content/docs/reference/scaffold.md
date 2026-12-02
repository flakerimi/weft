---
title: weft scaffold
description: Every field type and modifier of weft scaffold, the files it writes, and what it refuses.
order: 39
---

Writes one resource into an app `weft create` made, then runs `weft gen`. The other commands are in [CLI](cli.md).

```text
weft scaffold <name> <field[:type[:modifier...]]>... [--plural <word>] [--api]
weft scaffold product name:string:required:max=120:unique price:float:min=0 sale:float:nullable status:enum=draft,live:required
```

`<name>` is singular snake_case (`line_item`). Its plural, made by a fixed rule (`person` → `people`, `category` → `categories`, `box` → `boxes`, else `s`) or given with `--plural`, names the package `app/<plural>`, the table, `/api/<plural>` and the permissions. Refused: `data`, `auth`, `warp`, `app`, `web`, `test`, `main`, Go's words and standard packages, names the story test uses, names whose type Weft or the client has (`user`, `module`, `record`, `list`, `login`…), and a plural of `live` or `files`, whose routes are Warp's. A plural that `app/modules.go` already imports as a package (`events`) is its own module, `eventsapp`, whose routes `data.ByAction()` names: `api.eventsapp.list()`. Every resource needs at least one text field (`string`, `text`, `email`, `url` or `enum=a,b`) to name its records in `/all` and in relations.

A field's type is written, never guessed from its name; with none it is `string`.

| Type | Go | Rule | `data` tag |
| --- | --- | --- | --- |
| `string` | `string` | | `sort,search` |
| `text` | `string` | | `search` |
| `email`, `url` | `string` | `email`, `url` | `sort,search` |
| `int`, `float` | `int64`, `float64` | | `sort` |
| `bool` | `bool` | | `sort,filter` |
| `date`, `datetime` | `time.Time`, RFC 3339 | `date` on a `date` | `sort` |
| `image` | `*data.File` | `required` when given | `image` (with `max=<size>`, `public`), uploaded to `/api/files/<plural>/<field>` (PNG, JPEG, GIF, WebP) |
| `file` | `*data.File` | `required` when given | `file` (with `accept=a\|b`, `max=<size>`, `public`), uploaded to `/api/files/<plural>/<field>`. The story uploads a smallest file of the first type: refused when scaffold has no sample of it (PNG, JPEG, GIF, WebP, PDF, text), or `max` is below it |
| `enum=a,b` | `string` | `enum=a\|b` | `sort,filter` |
| `belongs_to` | `<Name>ID int64` (or `*int64` with `:nullable`) and `<Name> *data.Ref` (`readonly`) | `required` unless `:nullable` | `sort,filter,belongs_to=<plural>` |
| `many_to_many` | `<Singular>IDs []int64` and `<Plural> []data.Ref` (`readonly`) | | `many_to_many=<plural>` |
| `has_many` | `<Singular>IDs []int64` | `readonly` | `has_many=<plural>` |

The modifiers, in any order after the type, are `nullable`, a pointer that may be `null` (`sale:float:nullable` is `*float64`, `brand:belongs_to:nullable` is `*int64`; not on `has_many` or `many_to_many`); `required` (default on `belongs_to`; not on `bool`, `has_many`, `many_to_many` or with `nullable`); `unique` (not on `bool`, `text`, `date`, `datetime`, `image`, `file` or relations); `min=N` and `max=N`, in characters for text, the value for `int` and `float`, or `max=5MB` / `max=500KB` in `B`, `KB` or `MB` on `image` and `file` (not on `bool`, `date`, `datetime`, `enum` or relations); `public` on `image` and `file` (served without signing in); and `accept=a|b` on `file` (allowed MIME types separated by `|`); a field has only the rules written. Enum choices are separated by commas: `|` or `(` is refused (`weft scaffold: write enum choices separated by commas after enum=, as in status:enum=draft,live.`), and `?` with `:nullable`.

A relation targets the plural of the field's name (`category:belongs_to` → `categories`, `tags:many_to_many` → `tags`, `products:has_many` → `products`), or the target resource's `--plural` table when one was given, which must already be listed in `app/modules.go` (`user:belongs_to` targets `warp/auth`'s `users` table when `app/modules.go` lists `auth.Module()`: the pages name a user by name, or email when it is empty, and the dialog picks from the users for a session with `users:read`, else shows the user read-only, a new record being the visitor's; for self-references or custom column names, write the struct field by hand in `model.go`). To scaffold a parent and child that point to each other, scaffold the parent first, then the child, then add the `has_many` line to the parent's `model.go`:

1. `weft scaffold category title:string`
2. `weft scaffold product title:string category:belongs_to`
3. Add `ProductIDs []int64 \`json:"product_ids" warp:"readonly" data:"has_many=products"\`` to `app/categories/model.go` and run `weft gen`.

| It writes | What it is |
| --- | --- |
| `app/<plural>/model.go` | The model, embedding `data.Record` |
| `app/<plural>/routes.go` | `data.Resource`, with `data.PerAction(auth.Per("<plural>"))` when `app/modules.go` lists `auth.Module()`, else open, which it says |
| `app/<plural>/<plural>_test.go` | The story over HTTP on SQLite: make two, list sorted, searched and filtered, change, delete, and, with `auth`, 401 without a session |
| `app/modules.go` | The import and `<plural>.Module()` last in the list; the rest, comments too, kept |
| `web/components/<Plural>Table.vue`, `<Singular>View.vue` | Islands: a `DataTable` over `api.<plural>` and `schema.<Singular>Input` with `live="<plural>"`, a `many_to_many` in its `#<singular>_ids-field` slot, and one record; with `auth`, each in a `Guard` for `<plural>:read`, the table with `perm="<plural>"` |
| `web/pages/<plural>/index.vue`, `[id].vue` | The table's page and the record's run-time page |

`--api` writes only the Go. A `date` or `datetime` not `required` is a pointer, so an emptied control clears it, and a table with one calls `useDateFields()`; a table with an `image` or `file` field calls `useFileFields()`. It lists what it wrote under `Scaffolded <name> as <plural>:`.

Nothing is written (one sentence, exit 1) when `app/<plural>` is there, or without `--api` the page folder, `web/pages/<plural>.vue` or an island, or a relation whose target resource is not in `app/modules.go` yet, or when `app/modules.go` has no `func Modules() []warp.Module` returning a `[]warp.Module{...}` with `data.Module()`. `id`, `created_at` and `updated_at` (from `data.Record`), `actions` (`DataTable`'s), a field given twice, two fields that share a Go field or JSON key, a resource with no text field, an unknown type or modifier, or a modifier its type does not take exit 2. A later release's type exits 1 naming it, as `weft scaffold: field "extra" has type "json", which lands in Weft 0.6.0 (W7); use a scalar type for now.`: `json`, `translated` (0.6.0).
