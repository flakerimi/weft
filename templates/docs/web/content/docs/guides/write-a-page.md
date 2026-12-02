---
title: Write a page
description: Frontmatter, headings, code, tables and images.
order: 1
---

A page is a Markdown file under `web/content/docs/`. Its name is its address: `guides/write-a-page.md` is `/docs/guides/write-a-page`. Names are lowercase letters, digits, `-` and `_`.

## Frontmatter

Every page starts with three fields:

| Field | What it is |
| --- | --- |
| `title` | The page's heading, and its name in the sidebar |
| `description` | The line under the heading, and what a search engine shows |
| `order` | Where it stands among the pages of its folder; lower is earlier |

## Headings

Start at `##`: the title is the page's only first-level heading. The second and third levels are listed under "On this page".

### Like this one

A third-level heading sits under its second-level one in that list.

## Code

A fenced block is highlighted when the site is built, for the language it names:

```go
func main() {
	fmt.Println("highlighted at build time")
}
```

A language the highlighter does not know stops the build, so a typing mistake is found early.

## Images

Put the picture beside the page and link it, as `![The dashboard](./dashboard.png)`. The build copies it under a name made from its bytes, so browsers keep it for good.

## Links

Link another page by its file, as [Organise](organise.md), or one of its headings, as [the sidebar](organise.md#the-sidebar). The build turns them into addresses and stops when one leads nowhere.
