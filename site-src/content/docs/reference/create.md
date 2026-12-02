---
title: weft create
description: Every template, flag, owner choice and refusal of weft create.
order: 38
---

Makes a new Weft app in a folder named after it, unpacks Weft's packages into `.weft/`, and installs its packages. The other commands are in [CLI](cli.md); [Create an app](../getting-started/create-an-app.md) walks through the first app.

```text
weft create <name> [--template app|blank|landing|docs|dashboard|saas] [--theme neutral|lisa|weft|synthwave|editor|sandstorm] [--module <path>] [--owner <email>|link] [--no-install]
```

`weft create` with no name, or with `-h` or `--help`, prints what the command makes, the templates, each flag and examples.

## Templates

Pick a starting point with `--template <name>` or the flag of its name (`--blank`, `--landing`, `--docs`, `--dashboard`, `--saas`):

| Template | What it starts with |
| --- | --- |
| `app` | The default: a Go API, SQLite (`data`), the login (`auth`) with its pages (`/login`, `/setup`, `/register`, `/forgot`, `/password`, `/account`, `/users`), mail, storage, events, live data, middleware and a `hello` route |
| `blank` | Pages and a Go API, with no database and no login |
| `landing` | A marketing site built from Weft's landing blocks, with no database and no login |
| `docs` | A documentation site written in Markdown, with no database and no login |
| `dashboard` | The default app with an `orders` resource, a live table and charts |
| `saas` | A landing page with pricing, open sign-up, and an area for signed-in accounts |

## Flags

| Flag | What it does |
| --- | --- |
| `--template <name>` | Starting template: `app` (the default), `blank`, `landing`, `docs`, `dashboard` or `saas`. Each template besides `app` also has a shorthand flag (`--blank`, `--landing`, `--docs`, `--dashboard`, `--saas`). |
| `--theme <name>` | `neutral` (the default), `lisa`, `weft`, `synthwave`, `editor` or `sandstorm`. See [Themes](../guides/themes.md). |
| `--module <path>` | The Go module path in `go.mod`. Default: the name. |
| `--owner <email>\|link` | How the first owner account is set up, in templates that include the login. See [Owner setup](#owner-setup) below. |
| `--no-install` | Skip `pnpm install`, `go mod download` and `weft gen`, which `weft dev` or `weft build` runs later. |

## Owner setup

In a template with the login (`app`, `dashboard`, `saas`), `--owner` chooses how the owner signs in the first time:

- `--owner <email>` sets the owner to that address with a password generated for this app, writes it to `.env` as `AUTH_OWNER_PASSWORD`, and prints it at the end of `weft create`.
- `--owner link` uses the one-time setup link that `weft dev` logs at first start.
- Without `--owner`, `weft create` asks on a terminal; when standard input is not a terminal, it uses the setup link.

Templates without the login (`blank`, `landing`, `docs`) take no `--owner`.

## What it writes

`weft create` writes the template's files into `<name>/`, unpacks Weft's packages into `.weft/`, records the Weft version and theme in `package.json`'s `"weft"` object, and—unless `--no-install` is given—runs `pnpm install`, `go mod download` (Warp's module from GitHub at the release's tag, plus the SQLite driver where the template uses a database) and `weft gen`. In templates with the login, `.env` also gets a fresh `AUTH_SECRET` (48 random bytes, base64url), readable only by you. At the end it prints how to sign in (where applicable) and `Created <name>. Next: cd <name> && weft dev`.

## Names and refusals

The name is a lowercase letter, then lowercase letters, digits and hyphens, at most 64 characters. It is also the binary's name, so `web`, `api`, `app` and `dist` are refused: the binary would land in a folder of the app. Wrong usage—such as a bad name, template, theme or flag—is one sentence (exit 2).

Before writing anything it checks that `go`, `node` 22.18 or later and `pnpm` 10 or later are on `PATH`, and that the folder is missing or empty; otherwise it says `weft create: <name> already exists and is not empty; choose another name or move it away.`, or names the missing tool (exit 1). If `pnpm install` fails, the app stays, and it says `weft create: pnpm install did not finish; run pnpm install in <name> to finish.` If Go cannot download the modules, it says so, naming the network and `GOPROXY`.
