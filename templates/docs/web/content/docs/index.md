---
title: Start here
description: What these docs are, and how they are made.
order: 1
---

These docs are Markdown files. Each file in `web/content/docs/` is a page: this one is `index.md`, and the address of a page is its path under `/docs`.

## Change this page

Open `web/content/docs/index.md` and write. With `weft dev` running, the page in your browser follows what you save.

## Add a page

Make a file beside this one, with a title and a description at its top:

```md
---
title: Install
description: How to install it.
order: 2
---

Download it, then run it.
```

It is in the sidebar at once, in the place its `order` gives it. [Write a page](guides/write-a-page.md) has the rest.

## Build it

```sh
weft build
```

writes every page as HTML into one binary, with nothing left to run in the browser. A broken link, a missing image or a page without a title stops the build with one sentence that names the file.
