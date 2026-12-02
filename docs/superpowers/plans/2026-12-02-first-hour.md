# The first hour (1.1.0)

**Goal:** what the owner met in the first hour with 1.0, recorded in `feedback.md`, built as one release.

**Spec:** `feedback.md` at the repository's root (the owner's words, item by item) and `docs/roadmap.md`, "1.1.0: the first hour". The owner approved the whole on 2026-12-02 ("lets do what i asked, including templates … then i go full test again"). Design calls below are Fable's, taken under the standing order to decide them, except where a line says otherwise.

## Global Constraints

- Additions only (`docs/roadmap.md`, "What 1.0.0 promises"). A sentence a script may read that changed is named in `CHANGELOG.md`.
- `warp/` stays on the standard library; `cmd/weft` too.
- No credential is shared between apps, and none is typed where a terminal shows it. A password `weft create` makes is said only to a terminal; any other output is told where it is.
- Steps are written to standard error, and only when it is a terminal; standard output, and any stream that is not a terminal, gets what 1.0.1 wrote: no step line, no escape code. `NO_COLOR` and `TERM=dumb` turn Weft's colour and the turning mark off on a terminal, and leave the steps as plain lines.
- Every template makes an app that passes `weft check`, its Go tests and `weft build` as created.
- Templates are layers over `templates/app/`, not copies of it: a fix to the default reaches them.

## Tasks

1. **The owner can sign in** (items 3 and 5). `AUTH_OWNER_PASSWORD`; `weft create` asks whose the owner is and makes its password (`newPassword`, 80 bits); `--owner <email>|link`; `setup` and `mail_logged` in `GET /api/auth/settings`; the pages say where a link is; the sign-in pages are a narrow card.
   - The owner asked for a fixed `weft@base.al` / `weft123`. Built first as `weft1234` held to `APP_URL` on this computer; Codex's review (coord.md, 2026-12-02 18:40) showed `HOST` binds every interface whatever `APP_URL` says, so it was replaced by a password per app. **Fable's call, on Codex's finding; told to the owner.**
2. **The CLI speaks** (items 1 and 4). `cmd/weft/say.go`: `step`, `spin`, `paint`, `errorWriter`.
3. **`weft create` explains itself** (item 6). `createHelp`, for `--help` and for no name.
4. **Templates** (item 2). `appTemplates`, `writeLayer`, `templates/{blank,landing,docs,dashboard,saas}/`. The owner named `--saas` and `--landing` and agreed to `--dashboard`, `--docs` and `--blank`.

## Review Focus

1. A password in output that is kept: `weft create --owner a@b.c > log`, and the two partial-create paths (the module or the Go modules not fetched) must not print it.
2. A layer's `REMOVE` naming a path outside the app (`../x`, `/etc/hosts`): refused, nothing outside touched (`TestLayerRemovesOnlyInsideTheApp`).
3. A template gone stale against the default: a file renamed in `templates/app/` and still in a `REMOVE` (`TestTemplateLayers`); a component whose props changed (`TestCreateTemplates` type-checks each).
4. Step lines or colour reaching a pipe: `weft build | cat`, `weft check --json`, `weft mcp` (its standard output is the protocol).
5. `setup` true in one process after another process of the same app set the owner up (`TestSettingsSetupFollowsTheUsers`); and the settings answering "no owner yet" when the users cannot be counted (it answers the error).
