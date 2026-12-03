---
group: layout
purpose: The main landmark of a page, with its title, description, actions and content.
use: Once per page, as the outermost layout component, so the page has one main, one h1 and the surface's width and spacing.
avoid: For a titled part inside a page, use Section; for a box of related content, use Card.
adapts:
  input: Nothing changes.
  surface: On landing the content is centred at up to 1200 px with wider gaps between sections; on app it fills the width with tighter gaps.
  width: Nothing changes in the component itself; the header's actions wrap under the title when they do not fit beside it.
---
The `title` renders as the page's `h1`. Give the `header` slot to replace the
title and description with your own markup, and the `actions` slot for
buttons beside them.

Inside an `AppShell`, which draws the page's `<main>` round it, it renders
a `<div>` and keeps its `h1`, so an app's page has one main. An island is
hydrated on its own, so a Page that an island draws is a `<main>` wherever
the island stands: put the shell and the page in the same island, or the
Page in neither.

Inside a WeftProvider marked `inset` (a preview of a page drawn inside
another, such as a gallery's stage) it renders a `<div>` rather than
`<main>`, and its title as an `h2`, so the page around keeps one main and
one h1.
