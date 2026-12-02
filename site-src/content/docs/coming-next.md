---
title: Coming next
description: What the design plans and the code does not have yet, by phase.
order: 42
---

Weft is at 1.0. What is listed here comes in 1.2 and 1.3, as additions: nothing an app uses today changes for them. Check here whether something you want is built yet: this is what Weft's design plans and the code does not have, so you know what not to look for. Each item names its phase: a number is a phase of the Weft design (`docs/superpowers/specs/2026-11-20-weft-design.md`), and W2 to W7 are phases of the Warp design (`docs/superpowers/specs/2026-11-23-warp-design.md`), which replaces the Weft design's phases 4b and 5. A first pass through W2 to W4, one slice end to end, is built (`docs/superpowers/specs/2026-11-25-warp-slice-design.md`); what it left out is listed under each. Nothing listed here works today.

## Commands

| Command | What it will do | Phase |
| --- | --- | --- |
| `weft deploy` | Publish an app | 6b |

The commands that make, run, build and upgrade an app, `weft scaffold`, `weft gen`, `weft routes`, `weft db`, `weft catalog`, which prints the component catalogue, and `weft check` and `weft mcp` ([Working with an agent](guides/agents.md)) work today: see the [CLI reference](reference/cli.md).

## App routes

A client-side router and `layouts/`, for an app whose pages the browser switches between without loading a new document, inside a layout they share. Phase 4c. Today an app made with `weft create` is pages rendered at build, with islands, and a Go API; a page for a record made after the build is a [run-time page](guides/pages-and-islands.md#pages-for-records-made-after-the-build), and a layout is a component the pages share.

## Types from Go

`weft gen` and `weft routes` work today ([Types from Go](guides/types-from-go.md)). Not yet, phase W2 widened:

- the generated client calling an API on another origin than the pages: `setBase` takes a path prefix or a URL of the pages' own origin.

## Data

`warp/data` works today across SQLite, PostgreSQL and MySQL, with `belongs_to`, `has_many` and `many_to_many` relations, `data.SoftRecord`, `db.Migrate` and `weft db` ([Data](guides/data.md)). Not yet, phase W3 widened:

- an explicit `join=<table_name>` option when a model has more than one `many_to_many` relation to the same target table.

## Login and permissions

The login works today, with four roles, sessions, invitations, sign-up, password reset and API keys, and so do sending mail and, in Vue, who is signed in ([Login](guides/login.md), [Accounts](guides/accounts.md), [Mail](guides/mail.md)). Not yet:

- an avatar on a user (W4);
- changing a user's email (W4).

## Scaffolding and app blocks

`weft scaffold`, the app template, `DataTable` (server-side paging, sorting, debounced search and filtering over the list shape) and `EntityDialog` (creating and editing records from a form schema, dates, times and files included) work today ([weft scaffold](reference/scaffold.md), [Components](/components)).

## The browser's rules and Go's

`Form` and Go's validation differ on a few values, such as a `0` with `required` or `min` (see [Types from Go](guides/types-from-go.md#where-the-browser-and-go-differ)). The server's answer lands on the field. The designs give this no phase.

## Attachments and live data

`storage` (local files on `*data.File` fields, served under `/api/files/`, with `FileUpload` bound in `EntityDialog`), `events` (`events.On` and `Emit`) and `live` (server-sent events at `/api/live`, read in Vue with `useLive`, `useLiveSeries` and `DataTable`'s `live` prop) work today ([Files](guides/files.md), [Live data](guides/live.md)). Not yet, phase W6 widened:

- S3 storage (`STORAGE=s3`), signed URLs and image resizing;
- a shared event bus across several server instances.

## More modules

Phase W7: `jobs`, for work on a schedule; `i18n`, for translated fields; and `docs`, an OpenAPI document at `/api/openapi.json`. The [middleware](guides/middleware.md) module works today; not yet, also W7:

- CORS, for an API called from pages on another origin;
- a `Content-Security-Policy` with `script-src`, naming the page build's inline scripts by their hashes (in 0.6.0).

## Errors

- When a JSON body has both a field of the wrong type and, inside a nested object, a field the route does not take, the unknown field is reported only when it comes before the wrong-typed value; otherwise the answer names the wrong type.
- A wrong-typed value is named without a list's index, and a map's by the map's own key: `{"lines":[{"qty":1},{"qty":"x"}]}` gives `lines.qty: Send a whole number.`, where validation would say `lines.1.qty`.
- A body with two problems names one field, which may differ by build: `{"n8":300,"when":5}` names `when` on the default build and `n8` under `GOEXPERIMENT=jsonv2`.

The Warp design gives these no phase.

## The agent kit

The lint rules (`@weft/eslint-plugin`), `weft check` and `weft mcp` work today ([Working with an agent](guides/agents.md)). Not yet, phase 6b:

- a budget per page (JavaScript bytes, total bytes, image size) that `weft check` holds a build to;
- what a running app has on screen (input, surface, theme, each component's width class) through `weft mcp`.

## Site features

An `<Image>` component, actions, environment values, a development overlay and `weft deploy`. Phase 6b. Content collections, the first of these, already work: see [Markdown content](guides/markdown.md).

## More landing blocks

`Hero`, `FeatureGrid`, `Pricing`, `Testimonials`, `Faq` and `Cta` work today ([Components](/weft/components)). Not yet, phase 7: `Carousel`, `Marquee`, `FooterColumns`, `PageCard`, `PageColumns`, `PageList`, `PageLogos` and `PricingTable`.
