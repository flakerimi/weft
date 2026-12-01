---
group: charts
purpose: Amounts by category as bars from zero, grouped or stacked, upright or lying.
use: To compare amounts across a few categories (orders by month, tickets by team, revenue by plan), one series or a few, from an array or live data.
avoid: For a trend over an ordered x, use LineChart; for parts of one whole, DonutChart; for exact values to read off, Table.
adapts:
  input: On touch a press shows a category's values and a scroll takes them away; with a pointer they follow it and go when it leaves. The plot keeps vertical scrolling for the page (touch-action pan-y).
  surface: Nothing changes in behaviour; its labels follow the surface's type scale.
  width: It fills its container. Standing, when its own box is narrow (under 640 px) the plot is 180 px tall rather than 240 and every other category label goes; lying (`horizontal`), every category keeps its row and its name at any width, which is why long names and many categories lie. CSS does it from `data-width`, so the server's markup serves every width.
---
`series` is `{ name, points: [{ x, y }] }[]`. Each x is a category with a
band of its own, in the order it first comes across the series (numbers
and dates by their value); a bar fills 70% of its band, from zero up to
its value, or down when it is negative. With two series or more the bars
of a category sit side by side and a legend names them; `stacked` sets
each series on the one before it, so a bar's whole length is the total;
positive values stack up from zero and negative ones down from it, never
one inside the other.
A series with no value at a category has no bar there. The value axis has
at most six round ticks and always holds zero. Each series has its
colour, `--weft-chart-1` to `-6` from the theme, in order; a seventh takes
the first again, so fold the rest into "Other".

`horizontal` lays the bars on their side: a row per category with its
name beside it, the values along the x axis, and the plot as tall as its
rows. Use it for long names, or more categories than fit side by side: a
name takes at most two fifths of the chart, on two lines, and is cut after
them (the table keeps it whole).

`label` names the chart: it is the svg's accessible name (`role="img"`)
and the caption of the table of its data, a visually hidden `<table>` with
a row per category and a column per series. `x-format` writes a category
on the axis, in the tooltip and in the table (a Date defaults to its day
in UTC); `y-format` writes a value and the ticks (the ticks default to the
short form, "20K").

The chart takes focus. **Arrow Left** and **Right** (lying, **Up** and
**Down**) move from category to category, **Home** and **End** go to the
first and the last, **Escape** closes the tooltip, and what it shows
("Feb: Online 18, Store 6") is said in a live region when the keys or a
press move to it; `labels.keys` is the hint that the arrow keys move
between points. A pointer shows the category under it.

Its data can change in place: it redraws without remounting. In an app,
`useLiveSeries(topic, pick)` gives points from `/api/live` to count into
bars; the gallery has no server, so the live example counts on a timer.
Nothing is animated but the tooltip's move, which stands still under
reduced motion. With no values it says "No data" (`labels.empty`).
