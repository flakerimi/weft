# Changelog

What each release of Weft brought. From 1.0.0 on, what is removed is
deprecated first (see `docs/PRD.md`); every 0.0.x release before it could
change any name.
A release is published at weft.base.al and as a GitHub Release of the same
name, with the same archives and `SHA256SUMS`, from 0.0.12 on. Releases before
0.0.12 have no GitHub Release: they were published at weft.base.al, which
serves only the latest release since 0.0.30, so they can no longer be
installed; `site/releases.txt` lists them (only 0.0.1 and 0.0.2 have a tag).

## 1.1.4

The starters open on their own work after sign-in, the dashboard keeps customers and an order belongs to one, the landing and SaaS starters take plan enquiries, the site's three landing heroes keep their pictures in one place, and Weft moves to Vue 3.6.0-rc.18.

The owner, trying the dashboard 1.1.3 makes, looked at its New order dialog (2026-12-03): "but we dont have customers table". An order's customer was a name typed into a field, in an app with no customers; and the owner asked that each starter open on its own work after sign-in. The changes to the templates below are in what `weft create` makes now: an app made with an earlier release keeps its pages, since a template is where an app starts and `weft upgrade` does not rewrite an app's own pages.

- **The SaaS starter opens a private order dashboard after sign-in and sign-up.** `app/workspace/` keeps customers and orders that belong to the signed-in account: one account never reads or changes another's. Orders move through their states (paid, packed, shipped) and the counts follow. A viewer, the role an open sign-up gives, now has the permission `workspace:use` (`auth.Only(auth.RoleViewer, "workspace:use")` in `app/modules.go`), where before it had none of its own.
- **The default app opens an account dashboard at `/workspace` after sign-in**, with the account, the password and, for a user with `users:read`, the users in one navigation.
- **The landing and SaaS starters take plan enquiries at `/contact`.** The plan buttons open it with the chosen plan; `POST /api/contact` (the `contact` module, with `mail`) mails the enquiry to `CONTACT_EMAIL`, and prints it to the log while `MAIL=log`, the default. The form needs no sign-in, so it takes five enquiries an hour from one client and fifty an hour in all, and answers 429 past either: however many clients send, at most fifty enquiries go into the mail queue the login's links share in each hour's window. With `MAIL=smtp` and no `CONTACT_EMAIL` the app refuses to start, saying so.
- **The dashboard template keeps customers, and an order belongs to one.** `app/customers/` is a resource as `weft scaffold` writes one, and an order's customer is a relation (`customer_id`, `belongs_to=customers`). The order form picks a customer from the table; the orders show the customer's name, which leads to the customer's page; `/customers/<id>` shows the customer and their orders, in the orders' own table held to that customer, where a new order is theirs; and a customer who still has orders cannot be deleted, which the table says in the server's words. The sidebar has Customers, the header's search finds a customer by name and takes a number as an order's, and the sample data makes eight customers before their orders.
- **The dashboard's order form reads the customers each time it opens**, so customers just added by **Add sample orders** are there, and searches a larger directory than its first page. The header's search clears earlier matches as soon as you type, and drops a late answer to an earlier query.
- **A relation's picker no longer starts on "0".** In the dialog that makes a record, a required number chosen from a list, as a relation's id is, started as 0: the select showed "0", and Create sent the record for a customer there is not. It now starts unchosen, shows its placeholder, and the form says it is required before anything is sent. This was so in every app with a scaffolded `belongs_to`; the fix is in `EntityDialog`, so `DataTable` has it, and an app gets it with `weft upgrade`. A default (`defaults`) still gives the value, and a list that has 0 among its choices still starts on it.
- **The site's three landing heroes, on `/`, `/weft` and `/warp`, keep the loom and the product preview in the same place**, at every width from a phone's to a wide screen's and in each of the site's six themes, so moving between them no longer shifts the picture. A headline that fits its row leaves the picture where it is; a longer one wraps, grows the row and moves the picture down. `/warp`'s code column starts level with the home page's frames. A browser test holds the three to the home page at every width from 320 to 1440 px, and at 1920, in all six themes.
- **`docs/PRD.md` is the one place that says what Weft is for, what 1.x promises, the releases planned and what is not yet true.** It replaces the roadmap and the feedback list, which are removed (kept in git's history); the owner's open requests are Shipyard's issues, and `AGENTS.md` says how work is planned, reviewed and landed through Shipyard (`yard`). Nothing an app uses changes.
- **Vue moves to 3.6.0-rc.18**, pinned exactly in every package and in the template, so an app 1.1.4 makes builds on it. `weft upgrade` leaves an app's own pin as it is, as it leaves every line of `package.json` but the version, and says the line to set, on every run until it is set, when the pin is not the one this release is built on: `This app pins Vue 3.6.0-rc.17 and Weft 1.1.4 is built on 3.6.0-rc.18; set "vue": "3.6.0-rc.18" in package.json and run pnpm install.` Its server render writes an icon's `viewBox` in that case, where rc.17 wrote `viewbox`; browsers read both alike.

## 1.1.3

A second round on how a new app looks, after the owner saw 1.1.2's templates and pointed to a designer's before and after of a dashboard and a hero (2026-12-03: "We can do better"). 1.1.2's templates no longer looked generated in the loud way, and still looked like a kit laid out: cards of the same shape, pills, a stock chart, a hero made of more cards.

- **The landing and SaaS pages have a hero of their own.** A dark panel in either scheme: a short claim ("Every order knows where it is."), one sentence, two small buttons; beside them a picture drawn for the product, one parcel on its way in halftone, with what happened to its order tagged where it happened, in the three colours the product gives an order's states; and the product itself coming up from the foot of the panel. The picture is an SVG drawn with the theme's tokens (`web/components/ParcelArt.vue`), so it takes any theme and ships no image.
- **Under the hero the page is set, not boxed:** three numbered steps on hairlines, one customer at length beside two more, the prices, the questions, a last line with its button. The bar's and the foot's links are quiet. One stylesheet holds the look, `web/styles/site.css`.
- **The dashboard says how things are going.** Its title is the days it covers; its figures are the last seven days against the seven before (revenue, orders, the average order), each with its change; revenue by day is an area, and the orders by state are one bar cut in three over a line for each. A state is a dot and a word, in the table too, and the same three colours mean the same three things everywhere, on the landing page's picture included.
- **The dashboard's header has a search and one account menu.** Cmd+K (Ctrl+K), or a press, opens a palette that goes to a page and, as you type, finds an order by its customer, asking the server (`web/components/Launcher.vue`). Who is signed in is one button that opens the account, the users and signing out.
- **`StatCard` draws its change as small print**, the amount in its tone and what it is measured against in the mono face, where it drew a tinted pill. Its markup and props are as they were.
- The sample orders are twenty-eight over a fortnight, more of them lately, so the figures have something to compare.

## 1.1.2

The whole of Weft reviewed by three, every finding fixed, and the app `weft create` makes redesigned (the owner, 2026-12-03: "we want full release", "make beautiful templates for kick start new app"). Codex read the security of the whole and drove the site and the CLI in a browser; Neon read the docs against the code and drove the six templates in a browser at 390, 768 and 1440 px; Fable redesigned the templates and wrote the fixes with Neon. 1.1.1 went out without those reviews. A release of fixes that carries one addition, `auth.Only`, which the fix of S-1 needed.

### A new app, as it first looks

- **The default and blank apps open on the page asking the app's Go API**, and showing the answer and how long it took, live: the two ends named by their files, a thread drawn across when it asks, **Ask again**. Under it, what to change first, each with its file. Change the message in `app/hello/routes.go`, save, press Ask again.
- **The landing and SaaS pages read as finished pages**: real words for one made-up product, an order desk for small shops, a picture of it in the hero drawn by Weft's own components, how it works in three steps, what shops say, prices, questions. Replace the words, list by list.
- **The docs template's front page lists the docs themselves**, each with what it is for, read from `web/content/docs/` at build.
- **The dashboard's totals are money and a status has its colour.**
- **A new app has an icon**, `web/public/favicon.svg`, so its console no longer starts with a 404.

### What did nothing when pressed (Neon's browser pass, U-5 to U-9)

A control that needs the browser was drawn with no island round it, in four of the six templates as 1.1.1 made them. An app made with 1.1.0 or 1.1.1 has these too: the fix is in the template, so compare with a new one.

- **dashboard:** the sidebar's toggle and, on a narrow screen, the menu did nothing. Each page now draws its screen, the frame and what is in it, as one island (`web/components/DashboardScreen.vue` and its four siblings).
- **docs:** under 860 px there was no way to the other pages. The sidebar is now a drawer the header's Menu button opens, by HTML's own `popover`, so the docs still ship no script.
- **landing and SaaS:** the header's menu on a narrow screen, the questions, which never opened, and the SaaS prices' switch between a month and a year. Each is an island now; the landing's header only where the screen is narrow.
- **Every page has one main landmark.** The dashboard's had two, and five front pages none.
- The dashboard opened a live stream, and was refused, for a visitor on the way to sign in. In the SaaS app, setting up the owner or choosing a password ended on the landing page; it ends in `/app`.
- So that it stays so, the tests read every page `weft build` writes for each template and fail for a control that needs the browser outside an island, and for a page without exactly one main.

### Security (Codex, S-1 to S-5)

- **The SaaS template gives a sign-up nothing** (S-1, high). Anyone may sign up to it, a sign-up is a viewer, and a viewer's default reads every record guarded by role, so the first resource scaffolded into the app would have shown every customer every other's records. `warp/auth` has a new option, `auth.Only(role, permissions...)`, which gives a role exactly what it names in place of its default; the template's `app/modules.go` gives the viewer nothing and the member `*:read`, and its `app/access_test.go` fails if a viewer can read. An app 1.1.0 or 1.1.1 made with `--saas` should take the same line: `auth.Module(auth.Only(auth.RoleViewer), auth.Grant(auth.RoleMember, "*:read"))`. Records scoped to their user, with an example, come next (`coming-next.md`).
- **`weft upgrade` writes nothing outside the app** (S-2). A folder of the app that is a link to somewhere else took the files written into it there: the account pages an older app lacks, the module list, `.weft/AGENTS.md`, the `web/dist` marker. They are now read and written through the app's folder opened as a root; such a link stops the upgrade before anything is written, with a sentence naming the file.
- **`weft update` reads no more than a release holds** (S-3): the version, the checksums, the archive (128 MB) and the `weft` unpacked from it (256 MB) each have a bound, and past one the update stops and the installed `weft` stays.
- **A download that begins on HTTPS stays on it** (S-5): `weft update` and the installer for macOS and Linux follow no redirect to plain HTTP. **Open:** the Windows installer, `install.ps1`, is unchanged; PowerShell 7.4 and later refuse that redirect themselves, Windows PowerShell 5.1 may not, and there was no Windows to run a change on.
- A template layer's list of what it takes out of the app is checked with `filepath.Localize` and applied inside the app's folder (S-4).

### The CLI (Neon, with Codex's findings)

- `weft dev` on a colour terminal showed none of its steps, and gave its child processes no terminal (G-24); and a new app's `weft dev` logged `OPTIONS / status=404` before its address (U-CLI-2).
- `weft catalog <a near name>`, and the MCP's `catalog_get`, offer the names that start with or hold what was typed first, each once: `weft catalog tab` now says Tabs, Table, DataTable (G-25).
- `weft version --help` and `weft update --help` print their usage on standard output and exit 0, as every command does, and refuse what is not a flag with exit 2 (U-CLI-1, G-16).
- A scaffolded detail page asks the session again on a 401, as the list does, and carries no helper it does not use (G-11).
- `weft create` says of a folder it cannot read that it cannot be read.

### The docs, against the code (Neon, G-6 to G-23)

- The components skill no longer lists `weft mcp`, `weft check` and the lint rules as planned; the first Go handler's test compiles as written; "Create an app" shows the owner made with a password, and the page counts a new app builds; the README's status is 1.1's.
- An app's own notes say what is true of its template: who `GET /api/hello` answers, how others get an account, what `weft scaffold` needs (only `data.Module()`).
- The guides on Warp, types from Go and serving, and the Go reference, have the modules, routes, fields and `warp.Differ` the code has.
- New in the guide to pages and islands, and in the site skill: what belongs in an island, an island of a `@weft/ui` component, and a frame and its page as one island.

### Components

- A `Page` inside an `AppShell` draws a `<div>` and keeps its `h1`: the shell's `<main>` is the page's one.
- A `Sparkline` in a narrow container drew its plot 180 px tall in its 40 px, over what stood under it.

## 1.1.1

From the reviews of the whole the owner asked for after 1.1.0: general, security and UI/UX.

- The home page's heading is three lines again: in Rubik it took four from 1422 px up. It is 60 px at most.
- `weft upgrade` moves an app made from a template as that template's: it no longer adds `AccountLinks.vue` to a dashboard or SaaS app, writes the template's own `AGENTS.md` into `.weft/`, and says nothing about files and live data to an app with no database. The account files come only to an app with no `/password`, one made before 0.2.0. `package.json`'s `"weft"` object keeps `"template"` for a template other than `app`; an app 1.1.0 made is known by the sentence in its `AGENTS.md`.
- The SaaS template: its `.env.sample` sets `AUTH_REGISTRATION=open`, as its `.env` does, so a clone started from the sample has its sign-up open; and its `AGENTS.md`, its `/app` island and the docs say that everyone who signs up is a viewer who may read every record guarded by role alone, so a customer's records need routes scoped to their user.
- The default app: someone signed in is no longer offered Sign in on the front page; `/account` is a column and not the window's width, and it and `/users` lead back to the front page. The SaaS and dashboard apps and the shop have the same columns.
- The app's `README.md` and `AGENTS.md` say both ways the owner signs in: with `AUTH_OWNER_PASSWORD`, or by the link.
- `weft`, alone, starts with the two lines that make an app and run it, and ends by saying a command takes `--help`.
- `weft create --owner` refuses an address `.env` would not read back as written (a quote, a space, a leading apostrophe).

## 1.1.0

From the owner's first hour with 1.0, item by item (the feedback list of the time, folded into `docs/PRD.md` and Shipyard's issues on 2026-12-07). Everything here is an addition; what changed in a sentence a script may read is said where it changed.

**A new app can be signed in to.** It could not, without finding a link in the log.

- `weft create` asks, on a terminal, whose the owner account is (the address git has for you, another, or later by the setup link) and gives it a password made for this app alone: 80 random bits, written to `.env` as `AUTH_OWNER_PASSWORD` and said once in its last lines. `--owner <email>|link` answers it ahead; then, and wherever its output is not a terminal, the lines say where the password is and not what it is. Those lines replace `Set AUTH_OWNER_EMAIL in …`; a script that read that line must read the new ones. No password is shared between apps: the owner asked for a fixed `weft@base.al` / `weft123`, and Codex's review showed a new app listens on every interface, so a known password would be open to the network.
- `warp/auth`: `AUTH_OWNER_PASSWORD` (8 to 200 characters) makes the owner at the first start, in place of the setup link.
- `GET /api/auth/settings` answers two more fields: `setup`, true while no user exists, and `mail_logged`, true while mail is printed and not sent (`MAIL=log`; `mail.For(app).Logged()`). The template's `/login` and front page say that no owner is set up yet and where the link is, the front page offers Sign up where sign-ups are open, and `/register` and `/forgot` say that the link is in the app's log while mail is printed.
- The template's and the shop's five sign-in pages are a card in a narrow column, not a form across the page; the front page's Sign in link has its focus ring round the words.

**`weft create` has templates.** `--template app|blank|landing|docs|dashboard|saas`, or the flag of its name:

- `--blank`: pages and a Go API, with no database and no login (`go.mod` requires only Weft).
- `--landing`: a marketing site, one page of `Hero`, `FeatureGrid`, `Testimonials`, `Pricing`, `Faq` and `Cta` between a header and a footer.
- `--docs`: a documentation site whose pages are the Markdown files of `web/content/docs/`, with the sidebar, "On this page" and the links before and after.
- `--dashboard`: the default with an `orders` resource as `weft scaffold` writes one, `GET /api/orders/stats`, and a front page of `StatCard`, `BarChart` and `DonutChart` over a live `DataTable`, inside an `AppShell`; a button adds sample orders.
- `--saas`: a landing page with pricing by month and year, open sign-up, and `/app`, the page behind the sign-in.
- Each but `app` is a layer over the default, in `templates/<name>/`: a `REMOVE` list, then files written over it. `AGENTS.md` and `README.md` of the app say which template made it.

**The CLI says what it is doing.**

- `weft create` with no name, or `--help`, explains itself: what it makes, every template, every flag, examples. `weft create` alone used to answer one line, `give exactly one name; usage is …`; it now begins `weft create: give the app a name, as in weft create myapp.` (exit 2, as before), and `--help` prints the same text on standard output where it printed `Usage is …`.
- On a terminal each slow step of `create`, `build`, `gen`, `dev` and `upgrade` is named as it starts and timed when it ends (`✓ Building the Go to write the typed client (4.2s)`), and a step whose tool is quiet turns with the seconds passing, so the wait after pnpm's `Done in 2.5s` no longer looks stuck.
- Colour, on a terminal: `weft <command>:` in red before what went wrong, `Created` and `Built` in green, the next command and addresses in cyan. `NO_COLOR` (set to anything) or `TERM=dumb` turns colour and the turning mark off, and leaves each step as two plain lines. Steps are written to standard error and only when it is a terminal, so `weft build | cat` at a terminal shows them and hands the pipe what 1.0.1 did; standard output never has a step line added, and a stream that is not a terminal (a pipe, a file, CI) never an escape code. The colour that goes is Weft's own: a tool it runs decides for itself.

**The site names the two halves.** weft.base.al, not the `weft` command:

- `/weft` is a landing for the frontend and `/warp` one for the backend, each with the home page's hero and its own picture in the weave's place; `/docs` opens on a front that groups every page under Start, Weft, Warp and Reference. The header is Weft, Warp, Docs, For agents, and the home page says which half is which.
- The `weft` theme's text face is Rubik, in place of Bricolage Grotesque (`font.sans` is `'Rubik Variable', system-ui, sans-serif`). A site that uses the theme and serves Bricolage itself falls back to the system font until it serves Rubik: `@fontsource-variable/rubik`, as the theme skill shows. The site's own file is 35 KB where Bricolage's was 75 KB.
- The components' gallery is at `/weft/components`. `/components` and `/components/<slug>` are sent on to it (308); `/components/<slug>.json`, `parity.md`, `sizes.md` and `/catalog.json` are where they were.

## 1.0.1

- `ContextMenu`: after a long press on touch opens it, focus stays in the menu when the finger lifts. The `mousedown` a browser sends after a touch moved it to the page.
- 1.0.0's code passed GitHub's workflows in full on macOS, Linux (Go, with PostgreSQL and MySQL) and Windows, started by hand, once `cmd/weft` had 75 minutes there (it had 30, and timed out). So Windows was proven for 1.0.0 after all, by one run; the web suite's Linux job still has its two failing tests of the dev server's watcher.

## 1.0.0

The first release that promises to keep an app working: within 1.x no name, prop, event, slot, command, flag, setting, error code or sentence a test may match changes incompatibly, and what goes is deprecated for a minor release first. It is 0.0.31 and what follows; the roadmap of the time (removed 2026-12-07, in git's history) said which of 1.0.0's promises hold in full (and that two do not yet: the suite on Windows on every push, and an audit of every component with a screen reader), and what comes in 1.1 (app routes) and 1.2.

What was checked for it: the whole suite on macOS, which is the bar the owner set for this release, and the Go suite on Linux in podman against PostgreSQL 18 and MySQL 8.4; a review of the request, session, data, upload, stream and page-server code, and of `weft mcp`, by a reviewer who wrote none of it; and all 90 pages of the component gallery in Chrome at 390 px, by keyboard and by touch, in two themes. What those found is fixed below. Not checked: a screen reader's speech, other browsers, real devices. On GitHub, where the workflows are started by hand, the web suite's Linux job does not pass yet: two tests of the dev server's file watcher fail there, and are open.

- `ContextMenu` opens by Shift+F10 and by the menu key itself: Chrome on macOS sends no `contextmenu` for them.
- `DropdownMenu`'s touch sheet no longer says `aria-modal` on `role="menu"`, where it does not belong; the page behind it is still inert, and focus still stays in it.
- An upload's whole request is bounded, at the file's limit and 1 MB for the form round it; before, only the file was. Past it the answer is 413.
- `/api/live` takes at most 32 topics, each at most 128 characters, and answers 400 past that before any topic is looked up.
- The agent kit, so an agent is told when it goes against one of Weft's rules:
  - `@weft/eslint-plugin`: six lint rules over an app's `web/`, each with a message that names what to use instead: `weft/no-raw-control` (`<button>`, `<select>`, `<textarea>`, `<dialog>`, `<input>`), `no-ui-library`, `no-device-check`, `vapor-only`, `no-api-fetch` and `class-list`, a warning. An app from `weft create` has it, an `eslint.config.js` and a `lint` script; `weft upgrade` tells an older app the line to add.
  - `weft check [--json] [path...]`: the lint rules, the type check and `go vet`, a finding a line; exit 0, 1 with an error, 2 when it could not check.
  - `weft mcp`: the component catalogue and `weft check` as three tools (`catalog_list`, `catalog_get`, `check`) over the Model Context Protocol, revision 2026-07-28 and the handshake of the ones before; an app from `weft create` has the `.mcp.json` a client starts it from.

## 0.0.31

- `DonutChart`: a press on a part's name beside the ring marks the part and says it, and a pointer over the name marks it, as on its slice; the names are 44 px tall on touch. A slice too thin to press can now be chosen by touch.
- Charts: the hidden table of a chart's data sits in a clipped box. A table is as wide as its text, so a long label widened the page past a phone's width, and a swipe moved it sideways.
- `@weft/vite`: a code block is highlighted whole however slow the machine that builds the site. The highlighter gave a line up after half a second and left the rest of it uncoloured, so a build on a busy machine could ship code without its colours, and said nothing.

## 0.0.30

0.0.28 and 0.0.29 were tagged and never published. The server refused 0.0.28's push, which carried every release since 0.0.1 and had grown past 500 MB; it could not build 0.0.29's, whose tree lacked `internal/`, which `warp` imports since this release. 0.0.30 is that release, with the site changed to carry one release, and a publish that compiles and measures its tree before it tags.

- `scripts/publish-site.sh` carries `internal/` in the tree it pushes, and compiles that tree and checks it is under 500 MB before the tag is made, in a dry run too: a tree the server would refuse no longer costs a version.

- weft.base.al serves the latest release only. `WEFT_VERSION` and `weft update --version` for an older one, from 0.0.12 on, are sent to that version's GitHub Release, which holds the same archives and `SHA256SUMS`; a release before 0.0.12 has none, and can no longer be installed. `scripts/stage-releases.sh` stages one release, `scripts/rollback-site.sh` asks only that a kept tree serve its own release unchanged, and `scripts/published-releases.sh check` is gone. Before a publish or a rollback takes the live release off the site, the new `scripts/mirrored-release.sh` checks that GitHub has it whole, with the site's checksums, and stops the push if not. A rollback to a tree kept before 0.0.29, whose server has no redirect, is refused once a later version is published.
- Files and live data (0.4.0, W6).
- `warp`: commit hooks (`warp.WithCommitHooks`, `warp.AfterCommit`, `warp.AfterCommitFor`, `warp.AfterTx`, `warp.AfterTxFor`), `warp.PermissionOf`, `warp.Streaming` and `warp.IsStreamingRequest` (exempting streaming and upload routes from `middleware`'s `REQUEST_TIMEOUT`, default `30s`, and ending open streams at once on stop while regular requests drain), `warp.Lookup`, and `auth.Check` for permission checks outside a route.
- `warp/storage` and `*data.File` in `warp/data`: `storage.Module()` (`STORAGE=local`, `STORAGE_DIR`, `STORAGE_MAX_MB`) keeps uploaded files on disk under random keys confined with `os.OpenRoot` and sweeps pending uploads older than 24 hours (`storage.Sweep`); `data:"image,..."` and `data:"file,..."` fields (`max=`, `accept=`, `public`) are tracked in `_warp_files` across SQLite, PostgreSQL and MySQL, uploaded to `POST /api/files/<table>/<field>` (with `http.DetectContentType` byte sniffing and a streaming upload deadline) and served at `GET /api/files/<table>/{id}/<field>` with `X-Content-Type-Options: nosniff`, `Content-Security-Policy: sandbox` and strong SHA-256 `ETag`s.
- `warp/events` and `warp/live`: `events.Module()` is an in-process bus (`events.For(app)`, `Topic`, `On`, `Emit`, `EmitFor`, `Subscribe`, `Since`) that delivers events only after transaction commit and keeps a 1000-event / 5-minute replay ring; stores emit `<table>.created`, `.updated`, `.deleted` and `.changed` on commit and declare their resource topic; `live.Module()` (`LIVE`, `LIVE_MAX_STREAMS`) streams subscribed topics over server-sent events at `GET /api/live` (`event: ready`, missed-event replay or `event: reset`, and `: ping` heartbeats every 25 s that re-check permissions).
- In `@weft/ui` and `weft gen`: `File` and `{ id: number } | null` input types, `format: 'image' | 'file'`, `accept`, `max`, `upload` and `api.<module>.uploads` in the generated client; `useFileFields()` and `uploadFile()` wiring `FileUpload` into `EntityDialog` and thumbnails/links into `DataTable`; `useLive()`, `useLiveSeries()` and `DataTable`'s `live` prop sharing one `EventSource` per page.
- `weft scaffold`, the app template and `weft upgrade`: `image` and `file` fields (`:public`, `:required`, `:nullable`, `:max=`, `:accept=`), `live="<plural>"` on generated tables, `events.Module()`, `storage.Module()` and `live.Module()` in `templates/app` and `examples/shop`, and an upgrade note for 0.0.26 apps.
- `warp/auth`: inviting an address retries on a transient database busy or deadlock error (`data.Busy`) across concurrent invitations on MySQL.
- `weft scaffold`: a resource may be named as a module the app lists (`event`, whose module is then `eventsapp`, with `data.ByAction()`: `api.eventsapp.list()`), and not `live` or `files`, whose routes are Warp's; an `image` or `file` field's story uploads a smallest file of the field's first type, and a field scaffold has no sample for is refused before anything is written. A `public` file is served `Cache-Control: public, no-cache`, any other `private, no-cache`.
- Charts in `@weft/ui`: `LineChart`, `AreaChart` (stacked or overlapping), `BarChart` (grouped or stacked, upright or `horizontal`), `DonutChart` and `Sparkline`. Each is an svg image named by its `label`, with a hidden table of its data, a tooltip under a pointer, a press or the arrow keys, and "No data"; each redraws in place as its data changes, so `useLiveSeries` feeds one. Their six colours, `--weft-chart-1` to `-6`, are in every theme and come with a chart (`@weft/themes/chart.css`), so a page without one does not carry them. The shop draws the changes to its products live.
- `WEFT_DEV_POLL=1`: `weft dev`'s page server watches by looking at the files every 100 ms, for a folder whose changes the system reports late or never (a network drive, a container's mount, a watcher behind a busy machine).


## 0.0.27

- `weft dev` reloads the browser once for a change, not for a write made just before it started, or one the watcher reports twice or late (macOS's FSEvents does all three on a busy machine); a link pointed at another file is a change, and a file it cannot read reloads rather than stopping the server. On a file system that keeps whole seconds (HFS+, FAT) it still reloads for every report, as before.

## 0.0.26

- `warp/data` supports PostgreSQL 18 (`DB_DRIVER=postgres` with `github.com/jackc/pgx/v5/stdlib`) and MySQL 8.4 (`DB_DRIVER=mysql` with `github.com/go-sql-driver/mysql`) alongside SQLite behind the same `Store[T]`, `Resource`, and `Tx` API, answering 503 (`warp.Unavailable`) on database lock contention or deadlocks and masking any password in `DB_URL` as `xxxxx` in errors and log lines.
- Soft delete via `data.SoftRecord` (`deleted_at`), hiding deleted records from `Get`, `First`, `List`, `All`, `Count`, `Update`, and `Delete` while releasing unique values for new records (partial unique indexes on SQLite and PostgreSQL; virtual `deleted_flag` column on MySQL).
- Relations in `warp/data` and `weft scaffold`: `belongs_to=<table>` (`ON DELETE RESTRICT` foreign keys, 409 Conflict when deleting a referenced parent, and batch-populated `*data.Ref`), `many_to_many=<table>` (alphabetical `<tableA>_<tableB>` join table with `ON DELETE CASCADE` and batch-populated `[]data.Ref`), `has_many=<child_table>` (`[]int64` or `[]data.Ref`), `GET /api/<plural>/all` (`Store.All`, `data.AllQuery`) for relation pickers, and `weft scaffold` support for `<name>:belongs_to` (a `Select` field, and a column showing the target's name), `<name>:many_to_many` (a `Select multiple` field), and `<name>:has_many`.
- Explicit migrations with `db.Migrate` (`data.Migration`, `data.RenameTable`, `data.DropTable`, `data.RenameColumn`, `data.DropColumn`, `data.AddForeignKey`), recorded in `_warp_migrations` with fresh-database baselining, projected-schema preflight checks, per-step digests, and MySQL per-step crash recovery.
- Apps from 0.0.25 kept a relation as a plain `<name>_id` (`category_id:int`). To make it a `belongs_to`, tag the field and add `data.AddForeignKey("products", "category_id")` to `db.Migrate`; on SQLite, start refuses until you do, and prints the line. It keeps the rows, and refuses while one points at no record.
- `weft upgrade` keeps an app's `AGENTS.md` (an app from 0.0.25 has one that says five routes and no `weft db`), writes the new template's to `.weft/AGENTS.md`, and says to compare them.
- `db.Diff`, `data.FormatDiff`, `WARP_DB_DIFF=1`, and `weft db` to compare the live database read-only against the app's registered stores and `db.Migrate` list.
- The login works on PostgreSQL and MySQL as on SQLite: its users, sessions, mailed tokens, invitations, API keys and failed-login count, tested on all three. A sign-in holds its user's row, so a password changed or reset at the same moment ends that session on every engine; register's and forgot's mail, sent after the answer, is tried again while the database is busy (two transactions making tokens at once can deadlock on MySQL); `authtest.As` runs no SQL of its own.
- `Store.GetForUpdate` holds a record until the transaction ends; `data.Busy(err)` reports a busy database's 503.
- A change from 0.0.25: `DeleteBy` and `DeleteBefore` now soft-delete on a store of `data.SoftRecord`, marking the records deleted as `Delete` does, where they removed the rows; and on any store they answer 409, deleting nothing, for a parent that still has records belonging to it. They delete only the records they checked, so one another transaction moves into their condition meanwhile stays.
- `DataTable` passes each `#<key>-field` slot to its `EntityDialog`. `weft scaffold` gives a `many_to_many` only its `#<singular>_ids-field` slot, so `EntityDialog` draws every other field, its dates through `useDateFields()`: an edit undone keeps the stored instant, and a cancelled one is forgotten.

## 0.0.25

- Accounts (0.2.0). The login has four roles, owner, administrator, member
  and viewer, with permissions by grant (`auth.Grant`); sessions kept in a
  table, so one or all can be ended; invitations, sign-up
  (`AUTH_REGISTRATION`, `invite` by default) and password reset by mailed
  links; a count of failed logins per account across addresses; and API keys
  (`API_KEYS=on`). A reset ends every session and deletes the user's API
  keys; a password change ends the other sessions and keeps the keys.
- The `mail` module prints each message to standard error, framed and as it
  is, so a link copies from a terminal (the log gets one line, `mail
  printed`, with no body), or sends it over SMTP from a queue in memory;
  `mailtest` reads it in tests. `auth` needs it: an app made
  before lists `mail.Module()` before `auth.Module()` in `app/modules.go`.
- The `middleware` module adds security headers to every answer, one log line
  per request (`LOG`) and a rate limit on `/api` (`RATE_LIMIT`); `WrapAll`
  wraps every request an app answers; the server times out a slow request
  (30 s) and an idle connection (120 s).
- `@weft/ui` has `useSession()`, `requireSession()`, `sessionEnded()`,
  `nextPath()`, `perm` on `Button` and `DataTable`, and `Guard`. An app's own
  `web/session.ts` is no longer written; `weft create` writes pages to sign
  up, reset a password, and manage one's account and the users, and
  `weft scaffold` guards its pages by permission.
- Date and time fields: the `date` rule, `format` in the generated schema,
  date and time controls in `EntityDialog` (`useDateFields()`), and date
  fields in the pages `weft scaffold` writes.
- Upgrading from 0.0.24: `weft upgrade` lists `mail.Module()` before
  `auth.Module()` in `app/modules.go` (or, when it cannot edit the list,
  says the line to add and exits 1 before it writes anything), writes the
  pages and forms the login's links open (`/password`, `/forgot`,
  `/register`, `/account`, `/users`) and `web/session-check.ts` where the app
  lacks them, never writing over a file (an app already on the version gets
  them when it lacks `/password`), and says to list `middleware.Module()`
  first; an old `web/session.ts` is kept and can go once no page imports it.
  Everyone signs in once after the upgrade.

## 0.0.24

- Chrome's Issues panel is empty on weft.base.al. `Input`, `InputNumber`,
  `Textarea` and `InputTime` always have an id: their field's or the `id`
  prop's when there is one, else one generated by `useId`, so a cleared or
  changed id never leaves a control with none. `CommandPalette`'s search
  input, `DateRangePicker`'s inputs (with unique ids outside a FormField) and
  every `PinInput` box have ids, and the landing's lazy image keeps its aspect
  ratio, so it raises no lazy-load warning.

## 0.0.23

- Vue 3.6.0-rc.17, from rc.16, and `scripts/vue-update.sh`, which moves every
  pin to the newest 3.6 build. rc.17 writes other hydration markers in a server
  render (`<!--[!-->` and `<!--[$-->`, every range closed by `<!--]-->`, and no
  range around a single root that is a component), which only rc.17's runtime
  hydrates; a build renders and bundles the same Vue, and Weft's own code reads
  none of them. The Vapor runtime is about 0.6 KB brotli larger, and pages a
  little smaller.

## 0.0.22

- A FormField's label is a `<label for>` only over a labelable control. Over a
  RadioGroup, CheckboxGroup, Slider, Listbox without a filter, ToggleGroup or
  InputTime's parts it is a `<span>` the control is `aria-labelledby`, drawn so
  by the server too, so a static page has no `<label for>` naming a fieldset, a
  thumb or a list (Chrome's "Incorrect use of <label for=FORM_ELEMENT>"). An
  InputTime on touch is a native time input the label is for; a ToggleGroup
  takes its field's id and label; with no label, no control points
  `aria-labelledby` at one; and what the `label` slot holds is no control of
  the field's, with ids of its own in an island. Mounted in the browser with no server
  HTML, the label is drawn one update after `mount()`, before anything is
  painted.
- Three new themes in `@weft/themes`: `synthwave` (neon on deep violet,
  Space Grotesk), `editor` (a warm charcoal code editor with candy accents,
  JetBrains Mono for everything) and `sandstorm` (sand, dune ochre and dusty
  terracotta, rounder corners, Quicksand), each passing the contrast checks
  in light and dark. `weft create --theme`, `weft-build-pages --theme` and
  `weft-dev --theme` take them.
- The page build builds a stylesheet a page imports by its URL
  (`import href from './x.css?url'`) as a file of its own under `/assets/`,
  minified, named by its bytes and cached for good, with the fonts it names;
  it is never inlined and its fonts are not preloaded. An island that imports
  one is refused; `weft dev` serves it.
- weft.base.al's header has a Theme menu that switches the whole site to any
  of the six themes, kept across pages and visits and applied before the
  first paint; each theme but `weft` and its fonts (Inter for Neutral, Rubik
  for Lisa, Space Grotesk for Synthwave, Quicksand for Sandstorm) load only
  when picked.
  The gallery's stage shows the picked theme too, unless its toolbar forces
  Neutral or Lisa. The docs have pages of their own for `weft scaffold` and
  for validation and errors.

## 0.0.21

- Windows is supported on amd64 and arm64: `irm https://weft.base.al/install.ps1 | iex`
  installs `weft.exe` into `$HOME\.local\bin` and adds it to the user `PATH`;
  `scripts/release.sh` builds all six targets (`darwin`, `linux` and `windows`
  on `amd64` and `arm64`) by default, so published releases and GitHub Releases
  carry the Windows `.zip` archives alongside the tarballs; `weft update` names
  the PowerShell installer on Windows; and the docs cover Windows.

## 0.0.20

- On a phone (under 640 px) the landing's phone picture follows the install
  command closely, 64 px below the copy, over a shorter band of the weave
  (700 px), in place of a 180 px gap over an 816 px band.

## 0.0.19

- On Windows, `weft dev` and the commands that run child processes put each
  child in a Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) while suspended,
  so stopping a child or ending `weft dev` (even with `TerminateProcess`) ends
  its whole process tree.
- On Windows, `weft dev` gives the Go server and the page server a stdin pipe
  each, so the page server no longer waits behind the Go server's read and
  starts; a Job Object that cannot be made is said in its own sentence.
- The license is held by Flakerim Ismani and Basecode LLC, and the site's
  footer links basecode.llc over https.

## 0.0.18

- `weft scaffold <name> <field[:type[:modifier...]]>...` writes a resource:
  its Go package (model, routes and a story test, added to `app/modules.go`)
  and a `DataTable` page with a record page, or the API alone with `--api`,
  then runs `weft gen`. A field's type is written, never guessed (`string`
  when none is given), `enum=a,b` among them; the modifiers are `nullable`,
  `required`, `unique`, `min=` and `max=`; the plural can be given with
  `--plural`. What it cannot write is refused in one sentence, writing
  nothing. `date` and `datetime` fields need `--api` until 0.2.0.
- The app `weft create` makes is in the example shop's shape: `data`, `auth`
  and `hello`, the login and setup pages, a fresh `AUTH_SECRET` per app, and
  the SQLite driver.
- A fresh app's `go test ./...` builds before the first `weft build`, from
  the page build's empty marker in `web/dist`; a binary built before
  `weft build` refuses to start instead of serving nothing.
- A `Footer` in an island keeps its width through hydration; `useWidth`
  reads a stored width back only inside an island.
- The CSP docs collect the speculation rules' hash with the pre-paint ones;
  `'inline-speculation-rules'` is not offered, since Chrome ignores it beside
  a hash.
- An integer `enum=` choice must be written as its type prints it (`+5`, `-0`,
  `05` and `-05` are refused), and an unsigned one out of range is told its
  range.
- A page counts as run-time only from `export const runtime = true` or a
  `const` exported as `runtime`.

## 0.0.17

- `DataTable`: a resource's list with server paging, sorting, a debounced
  search and filters, creating and editing through `EntityDialog` and
  deleting through `ConfirmDialog`, with focus kept on a row action after a
  delete.
- `EntityDialog`: controls made from a schema, `fields` as an ordered
  `EntityFieldConfig[]`, only changed fields sent on update, and server errors
  shown on their fields or in one `Alert` read out to screen readers.
- `Table` keeps its search debounce with an inline `fetch`, and `refresh()`
  settles when a newer request supersedes it. `Form` focuses the first
  invalid field once it is no longer busy.
- `scripts/publish-site.sh` and `rollback-site.sh` refuse `--dry-run` anywhere
  but first, an option they do not know, and a second argument;
  `github-release.sh` the same past its optional folder; each before anything
  is built, tagged or pushed.

## 0.0.16

- The older width-adaptive components (`Stepper`, `Timeline`, `Tabs` and
  others) are measured before paint and keep their width through hydration;
  every width measure reads one box, and `useViewportWidth()` sees the
  viewport as its media query does.
- Text on a tint of the text colour is drawn in the full text colour; the
  selected pill tab is marked by its tone, or a ring in the neutral tone.
- The page dev server's reload waits at most a second.

## 0.0.15

- An `enum` field is typed as the union of its values in the generated
  client, and `useParams('/pattern')` is typed from the routes in `pages/`.

## 0.0.14

- `useWidth`'s hydration lookup is keyed by `useId`, and the docs say how to
  collect the CSP hashes of several pre-paint scripts.

## 0.0.13

- Landing blocks: `Hero`, `FeatureGrid`, `Pricing`, `Testimonials`, `Faq` and
  `Cta`.
- `useWidth` measures before the first paint, with one page-wide pre-paint
  script, so width-adaptive components adapt on static pages.

## 0.0.12

- A publish tags its commit `v<version>` and makes the GitHub Release with
  the archives and `SHA256SUMS` the site serves; an app's `go.mod` requires
  `github.com/flakerimi/weft` at the release's tag, from GitHub.
