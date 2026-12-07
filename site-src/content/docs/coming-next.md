---
title: Coming next
description: What the design plans and the code does not have yet, by phase.
order: 42
---

Weft is at 1.0. What is listed here comes in 1.2 and 1.3, as additions: nothing an app uses today changes for them. Check here whether something you want is built yet: this is what Weft's design plans and the code does not have, so you know what not to look for. Each item names its phase: a number is a phase of the Weft design (`docs/superpowers/specs/2026-11-20-weft-design.md`), and W2 to W7 are phases of the Warp design (`docs/superpowers/specs/2026-11-23-warp-design.md`), which replaces the Weft design's phases 4b and 5. A first pass through W2 to W4, one slice end to end, is built (`docs/superpowers/specs/2026-11-25-warp-slice-design.md`); what it left out is listed with the rest. Nothing under Not yet true works today; what does is under What works today, at the end.

## Not yet true

- **App routes** a client-side router and `layouts/`, for an app whose pages the browser switches between without loading a new document, inside a layout they share. Phase 4c.
- **Deploying from the CLI** `weft deploy`, which publishes an app. Phase 6b.
- **Site features** an `<Image>` component, actions, environment values and a development overlay. Phase 6b.
- **Page budgets** a budget per page (JavaScript bytes, total bytes, image size) that `weft check` holds a build to. Phase 6b.
- **A running app through weft mcp** what a running app has on screen (input, surface, theme, each component's width class), through `weft mcp`. Phase 6b.
- **A client on another origin** the generated client calling an API on another origin than the pages: `setBase` takes a path prefix or a URL of the pages' own origin. Phase W2, widened.
- **Naming a join table** an explicit `join=<table_name>` option, for a model with more than one `many_to_many` relation to the same target table. Phase W3, widened.
- **An avatar** a picture on a user. Phase W4.
- **Changing an email** changing a user's email, the address they sign in with, by the user or by an administrator. Phase W4.
- **S3 storage** files kept in S3 (`STORAGE=s3`), with signed URLs and image resizing. Phase W6, widened.
- **A shared event bus** one event bus across several server instances. Phase W6, widened.
- **Jobs** a `jobs` module, for work on a schedule. Phase W7.
- **Translated fields** an `i18n` module, so a record's fields can hold more than one language. Phase W7.
- **An OpenAPI document** the `docs` module, an OpenAPI document at `/api/openapi.json`. Phase W7.
- **Cross-origin calls** CORS in the middleware, for an API called from pages on another origin. Phase W7.
- **A script-src policy** a `Content-Security-Policy` with `script-src`, naming the page build's inline scripts by their hashes. Phase W7.
- **More landing blocks** `Carousel`, `Marquee`, `FooterColumns`, `PageCard`, `PageColumns`, `PageList`, `PageLogos` and `PricingTable`. Phase 7.
- **The browser's rules and Go's agree** `Form` and Go's validation differ on a few values, such as a `0` with `required` or `min` (see [Types from Go](guides/types-from-go.md#where-the-browser-and-go-differ)); the server's answer lands on the field. The designs give this no phase.
- **An unknown nested field always named** when a JSON body has both a field of the wrong type and, inside a nested object, a field the route does not take, the unknown field is reported only when it comes before the wrong-typed value; otherwise the answer names the wrong type. The Warp design gives this no phase.
- **A wrong type named with its index** a wrong-typed value is named without a list's index, and a map's by the map's own key: `{"lines":[{"qty":1},{"qty":"x"}]}` gives `lines.qty: Send a whole number.`, where validation would say `lines.1.qty`. The Warp design gives this no phase.
- **One field named the same on every build** a body with two problems names one field, which may differ by build: `{"n8":300,"when":5}` names `when` on the default build and `n8` under `GOEXPERIMENT=jsonv2`. The Warp design gives this no phase.

## What works today

**Commands.** The commands that make, run, build and upgrade an app, `weft scaffold`, `weft gen`, `weft routes`, `weft db`, `weft catalog`, which prints the component catalogue, and `weft check` and `weft mcp` ([Working with an agent](guides/agents.md)): see the [CLI reference](reference/cli.md).

**Pages.** An app made with `weft create` is pages rendered at build, with islands, and a Go API; a page for a record made after the build is a [run-time page](guides/pages-and-islands.md#pages-for-records-made-after-the-build), and a layout is a component the pages share. Content collections work: see [Markdown content](guides/markdown.md).

**Types from Go.** `weft gen` and `weft routes` ([Types from Go](guides/types-from-go.md)).

**Data.** `warp/data` across SQLite, PostgreSQL and MySQL, with `belongs_to`, `has_many` and `many_to_many` relations, `data.SoftRecord`, `db.Migrate` and `weft db` ([Data](guides/data.md)).

**Login and permissions.** Four roles, sessions, invitations, sign-up, password reset and API keys, sending mail and, in Vue, who is signed in ([Login](guides/login.md), [Accounts](guides/accounts.md), [Mail](guides/mail.md)).

**Scaffolding and app blocks.** `weft scaffold`, the app template, `DataTable` (server-side paging, sorting, debounced search and filtering over the list shape) and `EntityDialog` (creating and editing records from a form schema, dates, times and files included) ([weft scaffold](reference/scaffold.md), [Components](/weft/components)).

**Attachments and live data.** `storage` (local files on `*data.File` fields, served under `/api/files/`, with `FileUpload` bound in `EntityDialog`), `events` (`events.On` and `Emit`) and `live` (server-sent events at `/api/live`, read in Vue with `useLive`, `useLiveSeries` and `DataTable`'s `live` prop) ([Files](guides/files.md), [Live data](guides/live.md)).

**Middleware.** The [middleware](guides/middleware.md) module.

**The agent kit.** The lint rules (`@weft/eslint-plugin`), `weft check` and `weft mcp` ([Working with an agent](guides/agents.md)).

**Landing blocks.** `Hero`, `FeatureGrid`, `Pricing`, `Testimonials`, `Faq` and `Cta` ([Components](/weft/components)).
