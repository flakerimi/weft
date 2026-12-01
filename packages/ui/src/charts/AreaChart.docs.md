---
group: charts
purpose: Amounts over time filled to zero, overlapping or stacked into a total.
use: For a volume over time (traffic, storage, revenue), and with `stacked` for how its parts make up the total (accounts by plan, requests by status).
avoid: For a trend to compare without filling, or series that cross, use LineChart; for one figure's recent shape, Sparkline; for exact values to read off, Table.
adapts:
  input: On touch a press shows the values at the nearest x and a scroll takes them away; with a pointer they follow it and go when it leaves. The plot keeps vertical scrolling for the page (touch-action pan-y).
  surface: Nothing changes in behaviour; its labels follow the surface's type scale.
  width: It fills its container. When its own box is narrow (under 640 px) the plot is 180 px tall rather than 240, and every other x label goes; CSS does it from `data-width`, set by the page's pre-paint script, so the server's markup serves every width.
---
LineChart's frame and props, with each series filled from its line down
to zero, so its scale always starts at zero. Unstacked, the areas overlap,
each a light fill in its colour under a 2 px line; a missing value is
drawn as zero. `stacked` puts each series on the ones before it, the first
at the bottom, so the top line is the total and the scale holds the
totals; a series without a value at an x adds nothing there. The tooltip,
the table and what is said give each series' own value, and the tooltip's
points sit at the top of each band.

`series` is `{ name, points: [{ x, y }] }[]`: an x is a number or a Date,
placed by its value, or a category, placed evenly in the order it first
comes. Each series has its colour, `--weft-chart-1` to `-6` from the
theme, in order, and a legend names them when there are two or more.
`label` is the svg's accessible name and the caption of the hidden table
of its data. `x-format` and `y-format` write an x and a value; a Date
defaults to its day in UTC, the ticks to the short form ("20K").

The chart takes focus: **Arrow Left** and **Right** move the tooltip,
**Home** and **End** go to the first and last x, **Escape** closes it, and
a live region says what it shows. Its data can change in place, and it
redraws without remounting. In an app, `useLiveSeries(topic, pick)` gives
the points from `/api/live`; the gallery has no server, so the live example
adds a point on a timer, in the same `{ t, v }` shape.
Nothing is animated but the tooltip's move, which stands still under
reduced motion. With no points it says "No data" (`labels.empty`). Stacked, positive values rise from zero and negative ones fall from it. A series with no value at an x has a gap there, stacked or not, and each line is drawn on a halo in the ground's colour, so it reads over another series' fill.
