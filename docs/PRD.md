# Weft

One UI system for Go and Vue apps: Vapor components, a page build, and a Go package (Warp) that serves the build from one binary. It is at 1.1.3. This file is the one place that says what Weft is for, what it promises, how its work is done and what is not yet true. It replaces `docs/roadmap.md` and `docs/feedback.md` (the owner's decision, 2026-12-07, q50).

## Why

An app should be one Go binary with its pages in it: typed from the Go to the Vue, fast pages that ship no script but their islands, a login, data, files and live updates that work on the first `weft create`, and a 1.x that does not break what an app built on it.

The work behind 1.0 was planned and coordinated across four files (`docs/roadmap.md`, `docs/feedback.md`, `site-src/content/docs/coming-next.md` and `coord.md`), and done in 73 worktrees. From 2026-12-07 Shipyard is the record of who builds what, what is reviewed and what landed; this file and the issues are what it reads.

## Not doing

- Building anything new in this consolidation. The 1.2 and 1.3 work (app routes, CI back on, the W7 modules, the site features) stays planned, below and in `coming-next.md`; it becomes NYT issues when the row "Coming next as rows" lands, and is built when the owner sets it as a goal.
- Moving, editing or committing `coord.md`. It stays at the repository's root, untracked and frozen, as the record of the work before 2026-12-07 (q57).
- Deleting a branch. Only worktrees whose branch is merged into main and that hold no uncommitted file go to the Trash (q78).
- Landing the Quicksand font change. It is committed on its own branch and parked for the owner (q65).
- Changing a name, prop, flag, error code or sentence an app uses: everything here is docs, the record, and work already built and tested.

## How it is built

### What 1.x promises

1.0.0 (tagged 2026-12-02) is the release after which an app made with Weft keeps working. Its promise, as the roadmap wrote it:

1. **Semantic versioning.** Within 1.x no exported Go name, component prop, event, slot, CLI command, flag, environment variable, error code or sentence a test may match changes incompatibly; what goes is deprecated for at least one minor release first, with the deprecation said at build time.
2. **`weft upgrade` from any 1.x to any later 1.x** works on the example apps and the template, tested in CI.
3. **Three platforms**, each on amd64 and arm64: macOS, Linux and Windows, with the whole suite passing on every push.
4. **On pinned, tested dependencies:** Go's current stable release, Node's active LTS, and the latest Vue 3.6 build, pinned exactly and tested. By the owner's decision of 2026-11-28, 1.0.0 does not wait for Vue 3.6 to be stable: it ships on the pinned release candidate, and moving to Vue 3.6 stable is an ordinary 1.x update when Vue publishes it.
5. **Reviewed:** a security review of `warp`, `warp/auth`, `warp/data` and the page server by someone who did not build them; an accessibility audit of every component (keyboard and screen reader, both input modes).
6. **Documented:** every exported Go name, every component, every command and every error a user can meet, with a guide per module; the docs describe the code as it is, checked by tests.

How each stands on 2026-12-07:

| Promise | Stands |
| --- | --- |
| 1. Semantic versioning | Held since 1.0.0. |
| 2. `weft upgrade` across 1.x | Tested from 0.0.31 and from the release candidate to 1.0.0, and the dashboard, SaaS, blank and docs templates from 1.1.0 to 1.1.1 (`TestUpgradeKeepsATemplatesShape`), on the Mac; not in CI, whose workflows are off. |
| 3. Three platforms on every push | **Not yet.** GitHub's workflows are off since 2026-11-30 and run only by hand; there the web suite's Linux job has two failing tests of the dev server's watcher (issue #9). Each release is proven by the whole suite on the Mac and the Go suite on Linux in podman (`scripts/linux-test.sh`), and all six archives are built for it. Turning the workflows back on is in 1.2. |
| 4. Pinned, tested dependencies | Go 1.26, Node 22.18 or later, Vue 3.6.0-rc.17, pinned exactly. |
| 5. Reviewed | The security reviews are done, for 1.0.0 and again over the whole for 1.1.2. **The screen-reader half of the accessibility audit is not done**; it is in 1.3. |
| 6. Documented | Every component (the catalogue), every command (the CLI reference) and a guide for each module, checked by the site's tests. |

### Where things are

| What | Where |
| --- | --- |
| What Weft is, promises and lacks | this file |
| Open work, each with a number | Shipyard's issues (`yard issues`): the owner's open requests are REQUEST issues #1 to #12; the list of what is not built becomes NYT issues when the row "Coming next as rows" lands |
| The owner's feedback, word for word | the feedback list as it last stood, `git show 79142e9:docs/feedback.md`; an issue's title keeps its first 80 characters |
| What is not built, for people using Weft | `site-src/content/docs/coming-next.md`, kept in step with the NYT issues by hand (the lead's call while the room works alone, 2026-12-07, q118: the public page keeps its list) |
| What each release brought | `CHANGELOG.md` |
| The designs and plans | `docs/superpowers/specs/`, `docs/superpowers/plans/` |
| How agents work on Weft | `AGENTS.md` |
| The work before 2026-12-07 | `coord.md` (frozen), the git history, and the history in `CHANGELOG.md` |

### Releases

- **1.1.4:** the work already built and tested, landed: the dashboard's customers and the six starters that work end to end, and the three landing heroes aligned. (The agent kit's review fixes, on the branch `agent-kit`, turned out to be on main already, in 3670bd4 of 1.0.0.)
- **1.2:** app routes (Weft phase 4c), a client-side router and `layouts/`, design first; GitHub's workflows on again, so the suite runs on macOS, Linux and Windows on every push.
- **1.3:** the W7 modules (`jobs`, `i18n`, the OpenAPI document, CORS, a script-src CSP) and the site features of phase 6b (`<Image>`, actions, environment values, the development overlay, `weft deploy`, page budgets in `weft check`), and the screen-reader audit.

### How work is done

1. The owner gives a goal; the lead (OPUS) asks one question at a time and puts a design to the owner. Nothing is built before the owner approves it.
2. Each row below is built by one head in its own worktree under `.worktrees/`, docs first, then a failing test, then the code, with the full suite of `AGENTS.md` run before the ask.
3. Two reviewers who did not write the head approve it (`yard ask`); ASTRA (Codex) and NEON (Gemini, agy) are started by the owner and join as themselves.
4. The lead lands an approved head: it moves `main` to the head, pushes `main` to `origin` once the owner has said yes to that push (a push to the public repository is the owner's call), and records the landing with `yard land`. Publishing a release is the owner's step: the owner runs `scripts/publish-site.sh`; an agent runs it only with `--dry-run`.
5. Nothing is deleted without the owner's yes, and then only with `trash`.

### The record, set up once

Room actions, not heads, done by the lead once this design was approved (2026-12-07):

- The docs are registered: a page is `site-src/content/docs/{page}.md` in the main checkout.
- The owner's open requests (the open items of the old feedback list) are REQUEST issues #1 to #12, each keeping its old number as an alias (`fb-6`, and `fb-12` to `fb-23`); their full words are in `git show 79142e9:docs/feedback.md`.
- The Quicksand change is committed on its branch, `quicksand`, and not landed.
- Once `coming-next.md` is in rows, they open as NYT issues (`yard issue import --page`), and the page keeps its list, kept in step with the issues by hand (q118).
- The 71 worktrees under `.worktrees/` whose work is on main, none holding an uncommitted file, are moved: 69 whose head is an ancestor of main (`agent-kit-fixes` among them, a lane made at main to try the agent kit's fix), `w6` (its one commit not on main, bb915bd, merges two commits that are), and `agent-kit` (its fd838e3 is on main as 3670bd4). They are moved with `git worktree move` to `.worktrees-old/`, for the owner to empty (the volume's Trash refuses them; q114); their branches stay.

## Not yet true

- **Coming next as rows** `site-src/content/docs/coming-next.md` lists what is not built in topic sections of prose and bullets, which Shipyard cannot read as rows: it needs one `## Not yet true` section, a row per item with its phase, and the site's docs tests still passing.
- **Customers landed** the dashboard's customers and the six starters that work end to end (two commits and 49 tested, uncommitted files on `customers`) are not on main.
- **Heroes aligned** the three landing heroes' alignment (52 lines in `site-src/styles/` with a browser test, and its plan `docs/superpowers/plans/2026-12-03-hero-position.md`) is uncommitted in the main checkout.
- **1.1.4 published** `CHANGELOG.md` has no 1.1.4, and weft.base.al serves 1.1.3.
