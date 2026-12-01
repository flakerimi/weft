---
group: charts
purpose: The parts of one whole as a ring, each named with its value and share.
use: To show how one total divides among a few parts (orders by channel, storage by kind, accounts by plan), from an array or live data.
avoid: To compare amounts that are not parts of a whole, use BarChart; for a trend, LineChart; past six parts, fold the smallest into "Other" or use a Table.
adapts:
  input: On touch a press on a slice, or on the part's name beside the ring (44 px tall there), marks the part and says it; with a pointer the part under it is marked, and the mark goes when the pointer leaves.
  surface: Nothing changes in behaviour; its labels follow the surface's type scale.
  width: The ring sits beside its parts; when its own box is narrow (under 640 px) the parts go under it. CSS does it from `data-width`, so the server's markup serves every width.
---
`items` is `{ label, value }[]`. Each part is a slice of the ring, from
the top, clockwise, in the order given, sized by its share of the sum; a
part under one percent is still drawn (at least half a degree wide, the
room taken from the larger parts, so no slice lies on another) and
named, its share read as "<0.1%" when it rounds to nothing, and the rest
as ">99.9%". Each has its colour by
its place, `--weft-chart-1` to `-6` from the theme; a seventh takes the
first again, so fold the rest into "Other". A value that is not a positive
finite number has no slice and keeps its row. Beside the ring each part is
named with its value and its share ("Online 310 62%"); `total` puts a line
in the middle, such as the sum.

`label` names the chart: it is the svg's accessible name (`role="img"`)
and the caption of the table of its data, a visually hidden `<table>` with
a row per part: its name, its value and its share. `format` writes a value
beside each part, in the table and in what is said; the share is a percent
for the locale, with at most one decimal.

The chart takes focus. The **arrow keys** move from part to part round the
ring, **Home** and **End** go to the first and the last, and **Escape**
clears the mark. The part marked stands out, the others step back, and it
is said in a live region ("Online: 310, 62%") when the keys or a press
move to it, on its slice or on its name beside the ring, which is how a
slice too thin to press is chosen; `labels.keys` is the hint that the arrow keys move between
points.

Its parts can change in place: it redraws without remounting. Nothing is
animated but the mark, which does not fade under reduced motion. With no
parts, or none above zero, it says "No data" (`labels.empty`).
