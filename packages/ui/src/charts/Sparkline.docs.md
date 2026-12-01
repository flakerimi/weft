---
group: charts
purpose: A small line of how one figure went, with no axes, beside the figure.
use: Next to a key figure (sign-ups this week, a server's load, a price), where the shape of its recent values matters more than any one of them.
avoid: For values to read off or compare, use LineChart, with axes and a legend; for the figure itself, StatCard.
adapts:
  input: On touch a press shows the nearest value and a scroll takes it away; with a pointer it follows and goes when the pointer leaves. The plot keeps vertical scrolling for the page (touch-action pan-y).
  surface: Nothing changes in behaviour; its tooltip follows the surface's type scale.
  width: It fills its container's width, 40 px tall unless the container sizes it; nothing else changes, so the server's markup serves every width.
---
`values` are the figure's values, oldest first, drawn left to right with
the lowest at the bottom and the highest at the top (no zero line: it
shows the shape, not the size), in the theme's first chart colour,
`--weft-chart-1`. Equal values draw a level line across the middle.
`area` fills under the line.

`label` says what the values are: it is the svg's accessible name
(`role="img"`) and the caption of a visually hidden table of the values,
numbered from 1. The chart takes focus: **Arrow Left** and **Right** move
a tooltip of the value from point to point, **Home** and **End** go to the
first and the last, **Escape** closes it, and a live region says where it
is ("3 of 12: 18"; translate with `labels.point`). A pointer, or a press
on touch, shows the nearest value. Values are written for the locale (a
WeftProvider's, else `en-US`).

Give it the array a timer or a live stream grows and it redraws in place.
In an app, `useLiveSeries(topic, pick)` gives the values from `/api/live`
(`points.map((p) => p.v)`); the gallery has no server, so the live example
adds a value on a timer.
Nothing is animated but the tooltip's move, which stands still under
reduced motion. With no values it says "No data" (`labels.empty`). A point is said when the keys or a press move to it, not as live data slides; `labels.keys` is the hint that the arrow keys move between points.
