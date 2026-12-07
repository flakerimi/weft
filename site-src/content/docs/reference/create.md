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

Pick a starting point with `--template <name>` or the flag of its name (`--app`, `--blank`, `--landing`, `--docs`, `--dashboard`, `--saas`); one at most.

| Template | What it starts with |
| --- | --- |
| `app` | The default: a Go API, SQLite (`data`), the login (`auth`) with its pages (`/login`, `/setup`, `/register`, `/forgot`, `/password`, `/account`, `/users`), mail, storage, events, live data, middleware and a `hello` route. Sign-in opens the account and security dashboard at `/workspace`. |
| `blank` | Pages and a Go API (`middleware` and `hello`), with no database and no login: `go.mod` requires only Weft. The app's `AGENTS.md` says how to add them |
| `landing` | `blank`, with a marketing page between a header and a footer, written and drawn for a made-up product so it reads as a finished page: a dark hero with a picture of its own (an SVG, `web/components/ParcelArt.vue`) and the product coming up from its foot, three steps, what customers say, `Pricing` and `Faq`. How it looks is one stylesheet, `web/styles/site.css`. Its questions, and its header where the screen is narrow, are islands; the rest ships no script. Pricing buttons open the plan enquiry form. Use `CONTACT_EMAIL` and SMTP for mail delivery. |
| `docs` | `blank`, with a documentation site: the Markdown files of `web/content/docs/` are its pages, drawn with a sidebar, "On this page" and links to the pages before and after ([Markdown content](../guides/markdown.md)), and listed on the front page. Under 860 px the sidebar is a drawer the header's Menu button opens. It ships no script |
| `dashboard` | The default, with two resources as [`weft scaffold`](scaffold.md) writes them, `customers` and `orders`, an order belonging to a customer (`belongs_to`: the order form picks one, `/customers/<id>` lists that customer's orders, and a customer who has orders cannot be deleted), `GET /api/orders/stats`, and a front page of the last seven days against the seven before (`StatCard`), revenue by day (`AreaChart`) and the orders by state, over a live `DataTable`, inside an `AppShell` whose header has a search (Cmd+K, a `CommandPalette` that goes to a page, finds a customer by name or opens an order by its number) and the account's menu. Each page draws its screen, the frame and what is in it, as one island (`web/components/DashboardScreen.vue`), so the sidebar's toggle and the narrow screen's menu run. A button adds sample customers and their orders |
| `saas` | Public landing page and open signup. Sign-in opens `/app`, where each account keeps its customers and orders, tracks amounts and advances fulfilment from waiting to shipped. The viewer role has `workspace:use`. Paid plans open an enquiry with the selected plan. Configure SMTP and `CONTACT_EMAIL` for delivery. Payment collection requires a separate integration. |

Every template's app passes `weft check`, its Go tests and `weft build` as created, and its `AGENTS.md` says which template made it.

## Flags

| Flag | What it does |
| --- | --- |
| `--template <name>` | Starting template: `app` (the default), `blank`, `landing`, `docs`, `dashboard` or `saas`. Each template also has a shorthand flag (`--app`, `--blank`, `--landing`, `--docs`, `--dashboard`, `--saas`). |
| `--theme <name>` | `neutral` (the default), `lisa`, `weft`, `synthwave`, `editor` or `sandstorm`. See [Themes](../guides/themes.md). |
| `--module <path>` | The Go module path in `go.mod`. Default: the name. |
| `--owner <email>\|link` | How the first owner account is set up, in templates that include the login. See [Owner setup](#owner-setup) below. |
| `--no-install` | Skip `pnpm install`, `go mod download` and `weft gen`, which `weft dev` or `weft build` runs later. |

## Owner setup

A template with the login (`app`, `dashboard`, `saas`) has an owner, its first account. On a terminal `weft create` asks whose it is:

```text
The owner of myapp is its first account, and signs in with a password made for this app. Whose is it?
  1. you@example.com (Enter)
  2. another address
  3. decide later: weft dev logs a link that sets the owner up
Choose 1, 2 or 3:
```

The first address is the one git has for you (`owner@example.com`, a placeholder, when it has none). For 1 and 2 it makes a password for this app alone, 80 random bits as four groups of four characters, writes it to `.env` as `AUTH_OWNER_PASSWORD`, and says it once in its last lines. No password is shared between apps, and none is typed where it would be shown.

- `--owner <email>` answers ahead with that address. Where the output is not a terminal (a script, a file), the last lines say where the password is, `AUTH_OWNER_PASSWORD` in `<name>/.env`, and not what it is.
- `--owner link` is the one-time setup link the app logs at its first start ([Login](../guides/login.md#the-owner)).
- With no `--owner` and no terminal to ask on, it is the link.

A template without the login (`blank`, `landing`, `docs`) has no owner and asks nothing.

## What it writes

`weft create` writes the template's files into `<name>/`, unpacks Weft's packages into `.weft/`, records the Weft version, the theme and, for a template other than `app`, the template's name in `package.json`'s `"weft"` object, and, unless `--no-install` is given, runs `pnpm install`, `go mod download` (Warp's module from GitHub at the release's tag, plus the SQLite driver where the template uses a database) and `weft gen`. In templates with the login, `.env` also gets a fresh `AUTH_SECRET` (48 random bytes, base64url), readable only by you. It ends with `Created <name>.`, how the owner signs in (in a template with the login) and `Next: cd <name> && weft dev`. On a terminal each of those steps is named as it starts and timed when it ends ([CLI](cli.md#on-a-terminal)).

## Names and refusals

The name is a lowercase letter, then lowercase letters, digits and hyphens, at most 64 characters. It is also the binary's name, so `web`, `api`, `app`, `node_modules` and `dist` are refused: the binary would land in a folder of the app. Wrong usage, such as a bad name, template, theme or flag, is one sentence (exit 2).

Before writing anything it checks that `go`, `node` 22.18 or later and `pnpm` 10 or later are on `PATH`, and that the folder is missing or empty; otherwise it says `weft create: <name> already exists and is not empty; choose another name or move it away.`, or names the missing tool (exit 1). If `pnpm install` fails, the app stays, and it says `weft create: pnpm install did not finish; run pnpm install in <name> to finish.` If Go cannot download the modules, it says so, naming the network and `GOPROXY`.
