# Align the three landing heroes

Use the homepage as the reference for the position and scale of the loom and the origin of the foreground preview, so that `/`, `/weft` and `/warp` keep their pictures in the same place.

## Global Constraints

- Retain each page's text, links, preview and approved artwork.
- The layout works before JavaScript runs: plain CSS, no script measures or moves anything.
- Text may wrap and may grow the page; the picture stays where the home page has it.
- Styles use only `--weft-*` tokens, each with a fallback, and adapt from inside: width queries the site already has, no device checks.

## Review Focus

- Registration: the loom's box and the preview's origin on `/weft` and `/warp` equal the home page's at desktop, tablet and phone widths, 320 to 1920 px and each breakpoint's edges, in the `weft`, `synthwave` and `editor` themes (`TestLandingHeroRegistration`).
- The existing hero readability and overflow checks still pass.
- Where `/warp`'s code column starts, against the home page's frames.
