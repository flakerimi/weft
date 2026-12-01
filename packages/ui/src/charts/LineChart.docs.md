---
group: charts
purpose: Values over time or an ordered x, a line per series, with a tooltip.
use: For a trend a person follows (orders per day, response time, sign-ups by month), one series or a few to compare, from an array or live data.
avoid: For volumes, or parts that make up a total, use AreaChart (stacked); for one figure's recent shape, Sparkline; for exact values to read off, Table.
adapts:
  input: On touch a press shows the values at the nearest x and a scroll takes them away; with a pointer they follow it and go when it leaves. The plot keeps vertical scrolling for the page (touch-action pan-y).
  surface: Nothing changes in behaviour; its labels follow the surface's type scale.
  width: It fills its container. When its own box is narrow (under 640 px) the plot is 180 px tall rather than 240, and every other x label goes; CSS does it from `data-width`, set by the page's pre-paint script, so the server's markup serves every width.
---
`series` is `{ name, points: [{ x, y }] }[]`. An x is a number or a Date,
placed by its value, or a category (a string), placed evenly in the order
it first comes; a series without a value at some x breaks its line there.
The y axis has at most six round ticks (steps of 1, 2, 2.5 or 5 times a
power of ten) and starts at zero only when the data does. Each series has
its colour, `--weft-chart-1` to `-6` from the theme, in order; a seventh
takes the first again, so fold the rest into "Other". With two series or
more a legend names them; one series is named by `label`.

`label` names the chart: it is the svg's accessible name (`role="img"`)
and the caption of the table of its data, a visually hidden `<table>` with
a row per x and a column per series. `x-format` writes an x on the axis,
in the tooltip and in the table (a Date defaults to its day in UTC, "Nov
30", the same on the server and in every browser); `y-format` writes a
value and the y ticks (the ticks default to the short form, "20K").

The chart takes focus. **Arrow Left** and **Right** move the tooltip from
x to x, **Home** and **End** go to the first and the last, **Escape**
closes it, and what it shows ("Feb: Online 18, Store 6") is said in a live
region. A pointer shows the nearest x, a press on touch too.

Its data can change in place: give it the array a timer or a live stream
grows, and it redraws without remounting, its tooltip kept on its x.
`useLiveSeries`, which turns `/api/live` events into points, is not in
`@weft/ui` yet (it comes with live data, phase W6: see Coming next); the
live example stands in for it with a timer that adds a point, in the
`{ t, v }` shape its `points` will have. The tooltip moves under the
theme's control duration, and stands still under reduced motion; nothing
else is animated. With no points it says "No data" (`labels.empty`). A point is said when the keys or a press move to it, not as live data slides; `labels.keys` is the hint that the arrow keys move between points. Categories keep each series' own order; dates under a day apart that span under two days are labelled by their hour in UTC, else by their day.
