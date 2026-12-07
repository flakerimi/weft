# Weft

One UI system for Go and Vue apps: Vapor components, a page build, and a Go package (Warp) that serves the build from one binary. It is at 1.1.3. This file is the one place that says what Weft is for, what it promises, how its work is done and what is not yet true. It replaces `docs/roadmap.md` and `docs/feedback.md` (the owner's decision, 2026-12-07, q50).

## Why

An app should be one Go binary with its pages in it: typed from the Go to the Vue, fast pages that ship no script but their islands, a login, data, files and live updates that work on the first `weft create`, and a 1.x that does not break what an app built on it.

The work behind 1.0 was planned and coordinated across four files (`docs/roadmap.md`, `docs/feedback.md`, `site-src/content/docs/coming-next.md` and `coord.md`), and done in 73 worktrees. From 2026-12-07 Shipyard is the record of who builds what, what is reviewed and what landed; this file and the issues are what it reads.

## Not doing

- Building anything new in this consolidation. The 1.2 and 1.3 work (app routes, CI back on, the W7 modules, the site features) stays planned, as issues, until the owner sets it as a goal.
- Moving, editing or committing `coord.md`. It stays at the repository's root, untracked and frozen, as the record of the work before 2026-12-07 (q57).
- Deleting a branch. Only worktrees whose branch is merged into main and that hold no uncommitted file go to the Trash (q78).
- Landing the Quicksand font change. It is committed on its own branch and parked for the owner (q65).
- Changing a name, prop, flag, error code or sentence an app uses: everything here is docs, the record, and work already built and tested.

## How it is built

### What 1.x promises

From 1.0.0 (tagged 2026-12-02):

1. **Semantic versioning.** Within 1.x no exported Go name, component prop, event, slot, CLI command, flag, environment variable, error code or sentence a test may match changes incompatibly; what goes is deprecated for at least one minor release first, said at build time.
2. **`weft upgrade` from any 1.x to any later 1.x** works on the example apps and the templates, tested.
3. **Three platforms**, each on amd64 and arm64: macOS, Linux and Windows. Today the whole suite runs on the Mac, the Go suite on Linux in podman (`scripts/linux-test.sh`), and all six archives are built for every release; GitHub's workflows are off since 2026-11-30 and run only by hand.
4. **Pinned, tested dependencies:** Go 1.26, Node 22.18 or later, the latest Vue 3.6 build pinned exactly (`scripts/vue-update.sh`); Vue 3.6 stable is an ordinary 1.x update when Vue publishes it (the owner, 2026-11-28).
5. **Reviewed:** each phase by someone who did not write it; a security pass over the whole for 1.0.0 and again for 1.1.2. The screen-reader audit of every component is not done.
6. **Documented:** every component, command and module, checked by the site's tests; the docs describe the code as it is.

### Where things are

| What | Where |
| --- | --- |
| What Weft is, promises and lacks | this file |
| Open work, each with a number | Shipyard's issues (`yard issues`): the owner's requests as REQUEST, the public list of what is not built as NYT |
| What is not built, for people using Weft | `site-src/content/docs/coming-next.md`, its list generated from the NYT issues (`yard issue export --page`) |
| What each release brought | `CHANGELOG.md` |
| The designs and plans | `docs/superpowers/specs/`, `docs/superpowers/plans/` |
| How agents work on Weft | `AGENTS.md` |
| The work before 2026-12-07 | `coord.md` (frozen), the git history, and the history in `CHANGELOG.md` |

### Releases

- **1.1.4:** the work already built and tested, landed: the dashboard's customers and the six starters that work end to end, the three landing heroes aligned, and the agent kit's review fixes.
- **1.2:** app routes (Weft phase 4c), a client-side router and `layouts/`, design first; GitHub's workflows on again, so the suite runs on macOS, Linux and Windows on every push.
- **1.3:** the W7 modules (`jobs`, `i18n`, the OpenAPI document, CORS, a script-src CSP) and the site features of phase 6b (`<Image>`, actions, environment values, the development overlay, `weft deploy`, page budgets in `weft check`), and the screen-reader audit.

### How work is done

1. The owner gives a goal; the lead (OPUS) asks one question at a time and puts a design to the owner. Nothing is built before the owner approves it.
2. Each row below is built by one head in its own worktree under `.worktrees/`, docs first, then a failing test, then the code, with the full suite of `AGENTS.md` run before the ask.
3. Two reviewers who did not write the head approve it (`yard ask`); ASTRA (Codex) and NEON (Gemini, agy) are started by the owner and join as themselves.
4. The lead lands an approved head the same hour (`yard land`) and pushes; a published release is the owner's standing order, done with `scripts/publish-site.sh`.
5. Nothing is deleted without the owner's yes, and then only with `trash`.

### The record, set up once

Room actions, not heads, done by the lead once this design was approved (2026-12-07):

- The docs are registered: a page is `site-src/content/docs/{page}.md` in the main checkout.
- The owner's eleven open requests (the open items of the old feedback list) are REQUEST issues #1 to #11, each keeping its old number as an alias (`fb-12` to `fb-23`).
- The Quicksand change is committed on its branch, `quicksand`, and not landed.
- Once `coming-next.md` is in rows, they open as NYT issues (`yard issue import --page`), and the generated list takes their place.
- The worktrees under `.worktrees/` whose branch is merged into main and that hold no uncommitted file are cleared, as the owner answers how (the volume's Trash refuses them); their branches stay.

## Not yet true

- **Coming next as rows** `site-src/content/docs/coming-next.md` lists what is not built in topic sections of prose and bullets, which Shipyard cannot read as rows: it needs one `## Not yet true` section, a row per item with its phase, and the site's docs tests still passing.
- **Customers landed** the dashboard's customers and the six starters that work end to end (two commits and 49 tested, uncommitted files on `customers`) are not on main.
- **Heroes aligned** the three landing heroes' alignment (52 lines in `site-src/styles/` with a browser test, and its plan `docs/superpowers/plans/2026-12-03-hero-position.md`) is uncommitted in the main checkout.
- **Agent kit fixes landed** the review fixes for `weft check`, `weft mcp` and the lint rules (one commit on `agent-kit`, 2026-12-01) are not on main.
- **1.1.4 published** `CHANGELOG.md` has no 1.1.4, and weft.base.al serves 1.1.3.
