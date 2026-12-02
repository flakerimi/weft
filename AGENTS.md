# AGENTS.md

This file is for agents working on Weft itself. To build with Weft, start from https://weft.base.al/index.md, then https://weft.base.al/llms.txt, or read the skills in `skills/`.

Weft is one UI system for Go and Vue apps. It has Vapor components, a page build, and a Go package that serves the build from one binary. It is at 1.0: within 1.x nothing an app uses changes incompatibly (`docs/roadmap.md`, "What 1.0.0 promises"), so a name, prop, flag, error code or sentence a test may match is changed only by deprecating it first. Nothing is published to npm.

## Layout

| Path | What it is |
| --- | --- |
| `version.go` | The root Go package (`github.com/flakerimi/weft`): only `Version`, which a release sets with `-X`. |
| `warp/` | Warp, the Go side of an app (`github.com/flakerimi/weft/warp`): `App` and its modules, `Provide`, `Need` and `Lookup`, typed routes with names, permissions and `Streaming`, commit hooks (`WithCommitHooks`, `AfterCommit`), validation, the error shape, cross-site protection, `.env` configuration, `Describe` (what `weft gen` reads), and `Serve` and `WithFiles` for the page build. Standard library only. |
| `warp/data/` | The data layer (`github.com/flakerimi/weft/warp/data`): `data.Module()` opens the database named by `DB_DRIVER` (`sqlite`, `postgres` or `mysql`) and `DB_URL` through `database/sql` at start, runs `db.Migrate` and brings the tables up to date; `Store[T]` keeps a model that embeds `data.Record` or `data.SoftRecord`, with `belongs_to`, `many_to_many` and `has_many` relations and `*data.File` attachments (`_warp_files`, served under `/api/files/`); `db.Diff` compares the database with the models; `Tx` runs a transaction. It imports no driver: the app does. |
| `warp/storage/` | File storage (`github.com/flakerimi/weft/warp/storage`): `storage.Module()` keeps uploaded files on disk under `STORAGE_DIR` (`STORAGE=local`, `STORAGE_MAX_MB`), confined with `os.OpenRoot`, and sweeps pending files older than 24 h. |
| `warp/events/` | The in-process event bus (`github.com/flakerimi/weft/warp/events`): `events.Module()` delivers store and custom events (`Emit`, `On`, `Topic`) after transaction commit and keeps a 1000-event / 5-minute replay ring. |
| `warp/live/` | Server-sent events (`github.com/flakerimi/weft/warp/live`): `live.Module()` streams subscribed topics from `events` at `GET /api/live` (`LIVE`, `LIVE_MAX_STREAMS`), checking permissions at open and on every 25 s heartbeat. |
| `warp/auth/` | The login (`github.com/flakerimi/weft/warp/auth`): users kept through `warp/data`, PBKDF2 passwords, sessions kept in a table and named by a signed cookie, four roles with permissions (`auth.Grant`), the routes under `/api/auth`, `auth.Can`, `auth.Per` and `auth.Check` to guard routes and streams, invitations, sign-up and password reset by mailed links, API keys, and the owner's one-time setup link; `authtest` signs a test in as the owner, or as a role. |
| `warp/mail/` | Mail (`github.com/flakerimi/weft/warp/mail`): `mail.Module()`, which prints each message to standard error (`MAIL=log`, the default) or sends it over SMTP from a queue in memory; templates for text and HTML; `mailtest` reads what a test's app sent. |
| `warp/middleware/` | `middleware.Module()` (`github.com/flakerimi/weft/warp/middleware`): security headers on every answer, one log line per request (`LOG`), a per-request timeout on non-streaming routes (`REQUEST_TIMEOUT`), and a rate limit per client on `/api` (`RATE_LIMIT`). |
| `warp/warptest/` | The test kit for apps and modules built on Warp: an app started from a map of settings, and a client that keeps cookies and decodes answers and the error shape. |
| `internal/datahook/`, `internal/eventhook/`, `internal/livehook/` | The hooks `warp/data`, `warp/events` and `warp/live` call for their tests and cross-package wiring, which `dbtest` sets; internal, so no app can. |
| `dbtest/` | A Go module of its own (`github.com/flakerimi/weft/dbtest`) holding every test that needs a real database, so the SQLite, PostgreSQL and MySQL drivers are its dependencies and never `warp`'s. |
| `cmd/weft/` | The `weft` command: `create`, `dev`, `build`, `db`, `scaffold` (a resource: model, routes, story test, `app/modules.go`, pages), `gen` (the typed client from the app's description), `check` (the lint rules, the type check and `go vet`), `mcp` (the catalogue and `check` for an agent, over MCP), `routes`, `unpack`, `upgrade`, `catalog`, `version`, `update`. A release stages the bundle (the packages, the catalogue and the template) into `cmd/weft/bundle/` for `go:embed`; in git that folder holds only `README.md`, and a development build reads a bundle from the folder `$WEFT_BUNDLE` names, which also holds the Go package. An app a release makes requires `github.com/flakerimi/weft` at the release's tag, from GitHub; one a development build (`0.0.0-dev`) makes replaces it with `./.weft/go`. |
| `packages/themes/` | Tokens and the `neutral`, `lisa`, `weft`, `synthwave`, `editor` and `sandstorm` themes. `dist/` is generated. |
| `packages/ui/` | `@weft/ui`. Components are in `src/<group>/<Name>.vue` with `<Name>.docs.md` (a part only they draw, never exported, in `src/<group>/parts/`), the accessibility composables in `src/headless/`, who is signed in (`useSession`, `requireSession`, `sessionEnded`, `nextPath`, and `Guard`) in `src/session/`, live data (`useLive`, `useLiveSeries`) in `src/live/`, examples in `examples/<Name>/`, tests in `test/`. |
| `packages/eslint-plugin/` | `@weft/eslint-plugin`: the lint rules of a Weft app (`src/rules/`), each with a message that names what to use instead, `configs.recommended`, and `bin/weft-lint.js`, which `weft check` runs. Plain JavaScript, checked with `tsc --checkJs`. |
| `packages/vite/` | `@weft/vite`: the page build (`bin/weft-build-pages.mjs`, `src/build.ts`), the page dev server (`bin/weft-dev.mjs`, `src/dev.ts`), auto-imported components (`src/auto-import.ts`), server rendering, Markdown content, islands. |
| `examples/shop/` | The example app, a Go module of its own shaped as `weft create` shapes an app, with the SQLite driver: `middleware`, `data`, `mail`, `events`, `storage`, `auth`, `live` and a `products` resource, the account and users pages, a live table with an image field shown by permission, a dialog and a run-time page. `scripts/shop.sh` runs it; `cmd/weft/shop_test.go` builds and drives a copy. |
| `templates/app/` | The app `weft create` writes, the shop's frame: `main.go` makes a `warp.App` with the SQLite driver, `app/modules.go` lists `middleware`, `data`, `mail`, `events`, `storage`, `auth`, `live` and `hello`, `web/` has the pages to sign in, set up the owner, sign up, reset a password, and manage one's account and the users, and `.env` gets a fresh `AUTH_SECRET` (`.env.sample` a placeholder, and the other settings commented). A file ending `.tmpl` is rendered with the delimiters `[[` and `]]` and loses the suffix. |
| `templates/blank/`, `landing/`, `docs/`, `dashboard/`, `saas/` | The other templates of `weft create --template` (or `--blank`, `--landing`, …), each a layer over `templates/app/`: a `REMOVE` file listing the default's paths it takes out, then its files written over the app, `.tmpl` rendered as in the default, where `.Template` is the template's name. `landing` and `docs` go over `blank`. `appTemplates` in `cmd/weft/create.go` lists them and their layers; `cmd/weft/templates_test.go` creates, checks, builds and serves an app of each. |
| `catalog/components.json` | The component catalogue, generated by `scripts/catalog.ts` (`pnpm catalog`). Never edit it by hand. |
| `site-src/` | weft.base.al. It has its pages (the home page; `/weft`, the frontend's landing, with the components' gallery under it at `/weft/components`; `/warp`, the backend's; `/docs`, a front over the docs), the docs in `content/docs/` (a guide's `side: weft` or `warp` says whose it is), the gallery in `gallery/`, the files for agents in `agents/` (`/index.md`, `/llms.txt`, `/llms-full.txt`), the server in `main.go`, and Go tests over the build. |
| `skills/` | Claude Code skills for people building with Weft, served at `/skills/<name>`. |
| `playground/` | A Go binary embedding a Vite app that uses the components. |
| `bench/` | The benchmark against Astro, Nuxt, Next.js and SvelteKit. |
| `scripts/` | Builds and releases: `site.sh`, `playground.sh`, `bundle.sh` (stages the bundle `weft` carries), `release.sh` (stages it into `cmd/weft/bundle/` and builds the binaries, for the systems `WEFT_TARGETS` names), `publish-site.sh`, `github-release.sh` (the GitHub Release of a published version, which `publish-site.sh` runs), `mirrored-release.sh` (whether GitHub has a release whole, before the site drops it), `rollback-site.sh`, `shop.sh` (runs `examples/shop` with this repository's Weft: `dev`, `build` or `test`), `linux-test.sh` (the Go tests on Linux in podman), `catalog.ts`, `sizes.ts`. |
| `docs/superpowers/specs/` | The designs, `2026-11-20-weft-design.md` and, for the Go side, `2026-11-23-warp-design.md`, with their phases, and `2026-11-25-warp-slice-design.md`, the first pass through W2 to W4. |
| `docs/superpowers/plans/` | The plans, one per stage, each with Global Constraints and a Review Focus. |
| `docs/parity.md`, `docs/sizes.md`, `docs/design/` | The comparison with Nuxt UI, each component's size, and the approved designs. |
| `CHANGELOG.md` | What each release brought, newest first, with what `main` has that no release has yet under "Unreleased". |

## Build and test

You need Go 1.26, Node 22.18 or later and pnpm 10. Run everything from the repository root.

```sh
pnpm install
pnpm --filter @weft/ui test           # while working on components
pnpm test                             # every package; builds @weft/themes and @weft/ui first
pnpm typecheck
scripts/playground.sh build           # go test needs all three builds
scripts/site.sh build
pnpm --filter weft-bench build
go vet ./...
go test ./...
(cd dbtest && go test ./...)
```

- `scripts/site.sh` and `scripts/playground.sh` without `build` also run the server, on `:8080`.
- After you change a component's props, its `.docs.md` or an example, run `pnpm catalog`. A stale catalogue fails `pnpm test` (`packages/ui/test/catalog.test.ts` rebuilds it and compares). The site build checks only the examples: it fails when an example file is unlisted, changed or gone, not when props or docs changed.
- `node scripts/sizes.ts` rewrites `docs/sizes.md`.
- When a Vue update changes the hydration markers a server render writes, the island tests in `packages/vite` fail on their pinned markup (`test/fixtures/*/markup.ts`). `node test/island-markup.ts`, run in `packages/vite`, repins it from `renderPage`, and refuses a fixture whose elements or text changed, which is a change in what a component draws, for a person to look at.
- `go test ./cmd/weft` stages a bundle, makes apps and installs them from the npm registry, runs `weft dev`, and builds a release with `scripts/release.sh`, which takes minutes. `go test -short ./cmd/weft` skips all of that; `scripts/release.sh` runs the `-short` tests, since the full ones run it.
- `(cd dbtest && go test ./...)` starts disposable `postgres:18-alpine` and `mysql:8.4` containers in podman when `WEFT_TEST_PG_DSN` / `WEFT_TEST_MYSQL_DSN` are not set; one `dbtest` run needs about 1 GB of podman memory.
- **GitHub CI is off for now** (the owner's decision of 2026-11-30): `ci.yml` and `release.yml` run only when started by hand, and a push or a tag starts nothing. Before each publish, run the full suite above on the Mac and `scripts/linux-test.sh` for Linux: in podman, from images already pulled (`golang:1.26-alpine`, `postgres:18-alpine`, `mysql:8.4`), it runs `go vet` and `go test` of every package (`cmd/weft` with `-short`), then the whole of `dbtest` against PostgreSQL and MySQL in a pod, in two phases so that compiling and the databases never share the podman machine's 2 GB at once, and removes its pod, containers and volume when it ends. It needs the three page builds first. What follows describes the workflows as they run when turned back on.
- `.github/workflows/release.yml` runs on a pushed tag `v*`, and by hand (`workflow_dispatch`, with a `version` that must pass `scripts/version.sh` and `draft_release`, off by default, so a hand run only builds and tests). It runs `go vet` and the full Go tests of the root package, `warp` and `cmd/weft` on Linux, macOS and Windows, as `ci.yml` also runs them on macOS and Windows for every push to `main` (and on Linux for every push and pull request). Then it builds all six targets, darwin, linux and windows on amd64 and arm64, with `WEFT_TARGETS="…" scripts/release.sh` (a windows target is a `.zip` holding `weft.exe`), keeps them as the run's artifact `weft-<version>` and, only by hand with `draft_release`, as a **draft** GitHub Release `v<version>`, made by the job `draft`, the only one that may write, which runs no code of the repository's or its dependencies'; it fails if a release of that name exists, and never replaces, deletes or publishes one. On a tag it makes no release. It never publishes the site: weft.base.al stays the release channel, which the installers (`/install` and `/install.ps1`) and `weft update` download from, published by the owner with `scripts/publish-site.sh`, which builds all six darwin, linux and windows targets.
- weft.base.al serves one release, the latest (the owner's decision of 2026-12-02, when a push carrying all 28 passed the server's 500 MB): `scripts/stage-releases.sh` stages it alone, and the site's server sends a request for a file of an older version to that version's GitHub Release (from 0.0.12 on; earlier ones can no longer be installed). `site/releases.txt` still lists every published version, so none is built twice, and `site/releases/` keeps the local copies. Before a publish or a rollback takes the live release off the site, `scripts/mirrored-release.sh` checks GitHub has it whole, and stops the push if not; a rollback to a tree kept before 0.0.30, which has no redirect, is refused once a later version is published. A publish compiles its push tree (`go build ./site-src` in it) and checks it is under 500 MB before it tags, in a dry run too, since a tag never moves: 0.0.28 and 0.0.29 were tagged for pushes the server refused, and were never published.
- A publish tags and releases. `scripts/publish-site.sh <version>` needs the tracked files as HEAD has them (`site/releases.txt` aside); it makes the annotated tag `v<version>` on HEAD and pushes it to `origin` before the site push, so apps can fetch the module at it, and after the push `scripts/github-release.sh` makes the public GitHub Release `v<version>` with exactly the archives and `SHA256SUMS` the site serves. A tag of that name on HEAD already (a publish that stopped after pushing it) is used; on another commit, or a GitHub Release of that name, stops the publish before anything is built. Untracked files (not ignored ones) in what a release or the site is built from stop it too (the script lists those paths). A tag origin has and the checkout does not is fetched, not made again. Without `gh`, or with `gh` not signed in to github.com, the site is still published and tagged, and the publish says what to do (install gh, or `gh auth login`), then `scripts/github-release.sh <version>`, and exits 1. `--dry-run`, given before the version, checks the tag and the release and prints the `git` and `gh` commands; `publish-site.sh` and `rollback-site.sh` refuse it, or any other argument, after the version (`github-release.sh` takes a folder there, and nothing more). Before a publish, commit `CHANGELOG.md` with its "Unreleased" section renamed to the version, so the tag holds it. A tag the module proxy has served never moves: a version is never tagged twice.

## How work is done

1. **Plan.** Work follows a plan in `docs/superpowers/plans/`, and the plan follows the spec. Its Global Constraints bind every task.
2. **Test first.** Write the failing test, run it, and see it fail for the reason you expect. Then implement, and see it pass. Check that the key tests catch a deliberate mistake.
3. **Run the full suite** (above) before each commit.
4. **Commit** with a message like `Area: what changed`, then a short list of the changes. Put no `Co-Authored-By` line in it.
5. **Review.** A reviewer who did not write the commit reviews it against the plan's constraints and Review Focus. Findings are fixed in a follow-up, with the tests that cover them run again.

Briefs and reports for a plan's tasks live in `.superpowers/sdd/<plan>/`, which git ignores.

## Rules

- **Vapor only.** Every component is `<script setup vapor lang="ts">`. Never use the Options API, `getCurrentInstance`, `app.config.globalProperties`, `v-memo` or VNode render functions, and never install `vaporInteropPlugin`.
- **Pinned versions.** `vue` is the latest Vue 3.6 build, pinned exactly in every `package.json` that uses it; `scripts/vue-update.sh` moves every pin to the newest 3.6 build on npm (the stable 3.6.x once Vue publishes it), and runs before each release. Before adding any dependency, run `npm view <pkg> version` and use the latest.
- **Go uses the standard library only.** Nothing is compressed, rendered or hashed per request: it all comes from the build's manifest. The one exception is the nested modules `dbtest/` and `examples/shop/`, which may require a database driver; `warp/` never imports one, not even in a test.
- **Styles use only `--weft-*` tokens**, each with a fallback. New tokens go in `@weft/themes`.
- **Components adapt from inside**, through `useWeft()` and `useWidth()`. Never write a `Mobile*` variant, and never check device names.
- **Error messages** are one sentence that names the file and says what to do.
- **No npm publishing.** Every package is `private`.
- **Never delete with `rm`.** Use `trash`, which can be undone. Never delete the owner's files, and ask before deleting anything. Tests may remove only their own temporary folders.
- **Git.** Never use a bare `git stash`. Commit or push only when asked.
- **Publishing is the owner's step.** Never run `scripts/publish-site.sh`, `scripts/rollback-site.sh` or `lisa` without `--dry-run`. Releases in `site/releases/` are git-ignored; copy them, never move them.
- **Never edit generated files**: `catalog/components.json`, `packages/themes/dist/`, any `dist/`.
- **Docs describe the code as it is.** Something not built yet goes in `site-src/content/docs/coming-next.md`, with its phase.
