---
title: Organise
description: Folders, the sidebar and the order of pages.
order: 2
---

The folders of `web/content/docs/` are the sections of the docs.

## The sidebar

A page at the top of `web/content/docs/` stands alone in the sidebar. A folder is a group: its pages are listed under its name, in the order of their `order`, then by file name.

A group is named after its folder, `getting-started` as "Getting started". To name one differently, add it to `SECTIONS` in `web/pages/docs/[...slug].vue`:

```ts
const SECTIONS: Record<string, string> = {
  guides: 'Guides',
  api: 'API reference',
}
```

## A folder's own page

`index.md` is its folder's page: `web/content/docs/index.md` is `/docs`, and `web/content/docs/guides/index.md` would be `/docs/guides`.

## Before and after

Each page ends with links to the pages before and after it, in the sidebar's order. Nothing sets them: they follow the files.

## More collections

`web/content.config.ts` declares the collections. A second one, such as a blog, is a second folder of `web/content/` with a page of its own under `web/pages/`. [Weft's guide to Markdown](https://weft.base.al/docs/guides/markdown) describes all of it.
