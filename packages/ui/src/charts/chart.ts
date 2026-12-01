import { ref, watch, type Ref } from 'vue'

// What every chart shares: the data's shape, round ticks, where each x
// falls, the paths, and the table of the data each chart carries for
// assistive technology. Plain functions, so the charts draw the same on the
// server and in the browser, and so they can be tested without a component.
//
// A chart draws in a box 100 wide and 100 high (an svg viewBox stretched to
// its container, its lines kept at their width by non-scaling-stroke), and
// its labels, tooltip and points are HTML placed in percent of that box. So
// nothing is measured, the server's markup is the browser's at any width,
// and only CSS changes between widths.

/** An x value: a number, a Date (by its time), or a category (in the order it first comes). */
export type ChartX = number | string | Date

/** One series of a chart: its name, and its points. */
export interface ChartSeries {
  name: string
  points: { x: ChartX; y: number }[]
}

/** The words a chart says; give some or all to translate them. */
export interface ChartLabels {
  /** Drawn in place of the chart when it has no points. */
  empty: string
  /** A Sparkline's value by its place, said before it: "3 of 12". */
  point: (place: number, count: number) => string
  /** How to read the chart with the keys, said after its name. */
  keys: string
}

export const CHART_LABELS: ChartLabels = {
  empty: 'No data',
  point: (place, count) => `${place} of ${count}`,
  keys: 'Use the arrow keys to move between points.',
}

/** The colours a chart draws its series in, --weft-chart-1 to -6; a seventh series takes the first again. */
export const seriesColor = (i: number) => (i % 6) + 1

const round = (n: number) => Math.round(n * 100) / 100

/**
 * Round ticks from `lo` to `hi`: at most `most` of them (and at least two),
 * evenly spaced by 1, 2, 2.5 or 5 times a power of ten, the first at or below
 * `lo` and the last at or above `hi`. A single value is drawn from zero. An
 * end that is not a finite number is taken as the other end (or 0); a span too
 * wide or too narrow for round steps gives the two ends as they are.
 */
export function niceTicks(lo: number, hi: number, most = 6): number[] {
  if (!Number.isFinite(lo)) lo = Number.isFinite(hi) ? hi : 0
  if (!Number.isFinite(hi)) hi = lo
  if (lo === hi) {
    lo = Math.min(lo, 0)
    hi = Math.max(hi, 0)
    if (lo === hi) hi = 1
  }
  const rough = (hi - lo) / Math.max(1, most - 1)
  let mag = 10 ** Math.floor(Math.log10(rough))
  if (!Number.isFinite(rough) || !(mag > 0) || !Number.isFinite(mag)) return [lo, hi]
  for (;;) {
    for (const m of [1, 2, 2.5, 5]) {
      const step = m * mag
      const first = Math.floor(lo / step)
      const last = Math.ceil(hi / step)
      if (last - first + 1 <= most) {
        const places = Math.min(100, Math.max(0, 1 - Math.floor(Math.log10(step))))
        const ticks = Array.from({ length: last - first + 1 }, (_, i) => Number(((first + i) * step).toFixed(places)) + 0)
        return ticks.every(Number.isFinite) ? ticks : [lo, hi]
      }
    }
    mag *= 10
    if (!Number.isFinite(mag)) return [lo, hi]
  }
}

/** The indices of `most` of `n` items, spaced evenly, the first and the last always among them. */
export function pickTicks(n: number, most: number): number[] {
  if (n <= most) return Array.from({ length: n }, (_, i) => i)
  return Array.from({ length: most }, (_, i) => Math.round((i * (n - 1)) / (most - 1)))
}

/** The index of the position in `at` (sorted) nearest to `p`, the earlier on a tie; -1 when there is none. */
export function nearest(at: number[], p: number): number {
  let best = -1
  for (let i = 0; i < at.length; i++) if (best === -1 || Math.abs(at[i]! - p) < Math.abs(at[best]! - p)) best = i
  return best
}

/** A line through each point, as an svg path, starting again after a missing value. */
export function linePath(xs: number[], ys: (number | undefined)[]): string {
  let d = ''
  let pen = false
  xs.forEach((x, i) => {
    const y = ys[i]
    if (y === undefined) return void (pen = false)
    d += `${pen ? 'L' : 'M'}${round(x)} ${round(y)}`
    pen = true
  })
  return d
}

/** A bar: the rectangle between two x and two y, in the order given or not. */
export const barPath = (x0: number, x1: number, y0: number, y1: number) => `M${round(x0)} ${round(y0)}H${round(x1)}V${round(y1)}H${round(x0)}Z`

/**
 * A mark for each point with no neighbour (a series of one, or a value alone
 * between gaps), which a line through the points cannot draw: a zero-length
 * segment, which a round cap draws as a dot.
 */
export function pointPath(xs: number[], ys: (number | undefined)[]): string {
  return xs
    .map((x, i) => {
      const y = ys[i]
      if (y === undefined || ys[i - 1] !== undefined || ys[i + 1] !== undefined) return ''
      return `M${round(x)} ${round(y)}L${round(x)} ${round(y)}`
    })
    .join('')
}

/** An area from `top` down to `bottom` at each x, closed; where `top` has no value it stops, and starts again after. */
export function areaPath(xs: number[], top: (number | undefined)[], bottom: number[]): string {
  let d = ''
  let run: number[] = []
  const close = () => {
    if (run.length > 1) d += `${linePath(run.map((i) => xs[i]!), run.map((i) => top[i]))}${run.map((i) => `L${round(xs[i]!)} ${round(bottom[i]!)}`).reverse().join('')}Z`
    run = []
  }
  xs.forEach((_, i) => (top[i] === undefined ? close() : run.push(i)))
  close()
  return d
}

export interface CartesianOptions {
  /** A BCP 47 locale for the numbers and dates. */
  locale: string
  xFormat?: (x: ChartX) => string
  yFormat?: (y: number) => string
  /** Each series sits on the ones before it. */
  stacked?: boolean
  /** The scale reaches zero, as an area's must. */
  zero?: boolean
  /** At most this many y ticks (6). */
  ticks?: number
  /** Each x has a band of its own, its mark at the band's middle, as a bar's is: no x sits on an edge. */
  band?: boolean
}

/** A chart with an x and a y axis, worked out from its series: what LineChart and AreaChart draw. */
export interface Cartesian {
  /** Each x, in order. */
  keys: ChartX[]
  /** Where each x falls, in percent from the left. */
  at: number[]
  /** values[k][s]: series s's value at keys[k], or undefined where it has none. */
  values: (number | undefined)[][]
  /** tops[k][s]: where that value is drawn, in percent from the top; stacked, the top of its band. */
  tops: (number | undefined)[][]
  /** bottoms[k][s]: the bottom of series s's band at keys[k] (the zero line, or the series below when stacked). */
  bottoms: number[][]
  /** The y ticks, from the lowest: their text and where each falls, in percent from the top. */
  yTicks: { at: number; text: string }[]
  /** The x labels: at most seven, one in two kept when narrow (`narrow`), the first and the last pinned to the edges. */
  xTicks: { at: number; text: string; narrow: boolean; edge?: 'start' | 'end' }[]
  /** The series' names, the table's columns. */
  columns: string[]
  /** The table: a row per x, its text and each series' value as text ('' where it has none). */
  rows: { x: string; values: string[] }[]
  /** No points at all. */
  empty: boolean
}

const numberFormat = (locale: string, compact = false) =>
  new Intl.NumberFormat(locale, compact ? { notation: 'compact', maximumFractionDigits: 1 } : { maximumFractionDigits: 2 })

/**
 * The text of an x: as `format` says, else a Date as its day in UTC ("Nov
 * 30", the same on the server and in any browser), or as its hour and minute
 * in UTC when its times are under a day apart and span under two days
 * (`intraday`), where every tick of one day would read the same; a number for the locale, a category as it
 * is.
 */
export function xText(x: ChartX, locale: string, format?: (x: ChartX) => string, intraday = false): string {
  if (format) return format(x)
  if (x instanceof Date && intraday) return new Intl.DateTimeFormat(locale, { hour: 'numeric', minute: '2-digit', timeZone: 'UTC' }).format(x)
  if (x instanceof Date) return new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric', timeZone: 'UTC' }).format(x)
  return typeof x === 'number' ? numberFormat(locale).format(x) : x
}

/** A y value's text: as `format` says, else the number for the locale. */
export const yText = (y: number, locale: string, format?: (y: number) => string) => (format ? format(y) : numberFormat(locale).format(y))

/** An x a chart can place: a valid Date, a finite number, or a category. */
const placeable = (x: ChartX) => (x instanceof Date ? !Number.isNaN(x.getTime()) : typeof x === 'number' ? Number.isFinite(x) : typeof x === 'string')

/**
 * One order of the categories of several series that keeps every series' own
 * order at once: a category comes after all those any series puts before it
 * (so Mon, Wed and Tue, Thu and Mon, Tue, Wed, Thu read Mon, Tue, Wed, Thu),
 * and among those free to come next, the one first seen comes first. Series
 * that disagree (one says Mon then Tue, another Tue then Mon) cannot all be
 * kept: from there on the categories come as first seen.
 */
function mergeOrders(lists: ChartX[][], id: (x: ChartX) => string): ChartX[] {
  const first = new Map<string, ChartX>() // each category, in the order first seen
  const after = new Map<string, Set<string>>() // the categories that follow it directly in some series
  const waits = new Map<string, number>() // how many must come before it
  for (const list of lists) {
    let prev: string | undefined
    for (const x of list) {
      const k = id(x)
      if (!first.has(k)) {
        first.set(k, x)
        after.set(k, new Set())
        waits.set(k, 0)
      }
      if (prev !== undefined && prev !== k && !after.get(prev)!.has(k)) {
        after.get(prev)!.add(k)
        waits.set(k, waits.get(k)! + 1)
      }
      prev = k
    }
  }
  const order: ChartX[] = []
  const left = new Set(first.keys())
  while (left.size) {
    // The first seen of those nothing left must precede; in a cycle, simply the first seen.
    let next: string | undefined
    for (const k of left) {
      if (waits.get(k) === 0) {
        next = k
        break
      }
    }
    next ??= left.values().next().value as string
    left.delete(next)
    order.push(first.get(next)!)
    for (const k of after.get(next)!) waits.set(k, waits.get(k)! - 1)
  }
  return order
}

/**
 * A chart's model. A point whose x cannot be placed (an invalid Date, NaN,
 * ±Infinity) is left out; a y that is not a finite number is a gap at its x:
 * no value, the line broken there, an empty cell in the table.
 */
export function cartesian(series: ChartSeries[], opts: CartesianOptions): Cartesian {
  series = series.map((s) => ({ ...s, points: s.points.filter((p) => placeable(p.x)) }))
  const all = series.flatMap((s) => s.points)
  const kind = all.length && all.every((p) => p.x instanceof Date) ? 'time' : all.every((p) => typeof p.x === 'number') ? 'number' : 'category'
  // A category is its type and its text, so the number 1 and the text "1" are two.
  const id = (x: ChartX) => (kind === 'category' ? `${typeof x}:${String(x)}` : x instanceof Date ? x.getTime() : (x as number))
  let keys: ChartX[]
  if (kind === 'category') keys = mergeOrders(series.map((s) => s.points.map((p) => p.x)), id as (x: ChartX) => string)
  else {
    const index = new Map<string | number, ChartX>()
    for (const p of all) if (!index.has(id(p.x))) index.set(id(p.x), p.x)
    keys = [...index.values()].sort((a, b) => (id(a) as number) - (id(b) as number))
  }
  const ids = keys.map(id)
  const n = keys.length
  let at: number[]
  if (opts.band) at = keys.map((_, i) => ((i + 0.5) / n) * 100)
  else if (kind === 'category') at = keys.map((_, i) => (n === 1 ? 50 : (i / (n - 1)) * 100))
  else {
    const [lo, hi] = [ids[0] as number, ids[n - 1] as number]
    at = ids.map((v) => (hi === lo ? 50 : (((v as number) - lo) / (hi - lo)) * 100))
  }

  const slot = new Map(ids.map((v, k) => [v, k]))
  const values = keys.map(() => series.map((): number | undefined => undefined))
  series.forEach((s, j) => s.points.forEach((p) => (values[slot.get(id(p.x))!]![j] = Number.isFinite(p.y) ? p.y : undefined)))

  // Stacked, each band runs from the running total before it to the total
  // with it, the positive values up from zero and the negative ones down from
  // it, each with a total of its own: a negative is never drawn inside a
  // positive.
  const heights = values.map((row) => {
    let [up, down] = [0, 0]
    return row.map((v) => {
      if (!opts.stacked) return { from: 0, to: v }
      const add = v ?? 0
      const from = add < 0 ? down : up
      if (add < 0) down += add
      else up += add
      return { from, to: from + add }
    })
  })
  const seen = heights.flat().flatMap((h) => (h.to === undefined ? [] : [h.to, h.from]))
  const raw = values.flat().filter((v): v is number => v !== undefined)
  // Not one value to draw: the empty chart, its series still named.
  if (!raw.length && n) return { ...cartesian([], opts), columns: series.map((s) => s.name) }
  const span = opts.stacked || opts.zero ? [...seen, 0] : raw
  const ticks = niceTicks(span.length ? Math.min(...span) : 0, span.length ? Math.max(...span) : 1, opts.ticks ?? 6)
  const [lo, hi] = [ticks[0]!, ticks[ticks.length - 1]!]
  const y = (v: number) => 100 - ((v - lo) / (hi - lo)) * 100
  const zero = y(Math.min(Math.max(0, lo), hi))
  const compact = numberFormat(opts.locale, true)

  // Hours, for times under a day apart that span under two days: a point a
  // day keeps its day, and longer spans would repeat their hours.
  const times = ids as number[]
  const intraday =
    kind === 'time' && n > 1 && times[n - 1]! - times[0]! < 2 * 86_400_000 && times.some((v, k) => k > 0 && v - times[k - 1]! < 86_400_000)
  const xs = keys.map((x) => xText(x, opts.locale, opts.xFormat, intraday))
  const picked = pickTicks(n, 7)
  return {
    keys,
    at,
    values,
    tops: heights.map((row) => row.map((h) => (h.to === undefined ? undefined : y(h.to)))),
    bottoms: heights.map((row) => row.map((h) => (opts.stacked ? y(h.from) : zero))),
    yTicks: ticks.map((t) => ({ at: y(t), text: opts.yFormat ? opts.yFormat(t) : compact.format(t) })),
    xTicks: picked.map((k, j) => ({
      at: at[k]!,
      text: xs[k]!,
      narrow: j % 2 === 0,
      ...(at[k] === 0 ? { edge: 'start' as const } : at[k] === 100 ? { edge: 'end' as const } : {}),
    })),
    columns: series.map((s) => s.name),
    rows: values.map((row, k) => ({ x: xs[k]!, values: row.map((v) => (v === undefined ? '' : yText(v, opts.locale, opts.yFormat))) })),
    empty: n === 0,
  }
}

/** Where a chart's tooltip is, and the handlers that move it. */
export interface ChartCursor {
  /** The point the tooltip is at, by its place; null when it is closed. */
  active: Ref<number | null>
  /** pointermove and pointerdown on the plot: the point nearest the pointer. */
  point: (e: PointerEvent) => void
  /** pointerleave: a mouse that leaves takes the tooltip with it; a finger lifting leaves it where it pressed. */
  leave: (e: PointerEvent) => void
  /** keydown on the focused chart: the arrows step, Home and End jump, Escape closes. */
  onKey: (e: KeyboardEvent) => void
  /** pointercancel (a scroll took the touch) and blur: close it. */
  clear: () => void
  /**
   * What the live region says: the point as `say` words it, set when the
   * user moves to one with the keys or presses on one, and not when a mouse
   * crosses the plot or live data slides under the tooltip, which would be a
   * sentence a second.
   */
  said: Ref<string>
}

/** The tooltip's place among the points at `at()` (percent from the left), moved by a pointer, a press or the keys. */
export function useChartCursor(at: () => number[], say: () => string = () => '', vertical = false): ChartCursor {
  const active = ref<number | null>(null)
  const said = ref('')
  const tell = () => (said.value = active.value === null ? '' : say())
  // Data that shrinks keeps the tooltip on a point that is still there.
  watch(
    () => at().length,
    (n) => {
      if (active.value !== null && active.value >= n) active.value = n ? n - 1 : null
    },
  )
  const point = (e: PointerEvent) => {
    const box = (e.currentTarget as HTMLElement).getBoundingClientRect()
    if (vertical ? !box.height : !box.width) return
    // Down the plot for bars that lie on their side, across it otherwise.
    const k = nearest(at(), vertical ? ((e.clientY - box.top) / box.height) * 100 : ((e.clientX - box.left) / box.width) * 100)
    active.value = k < 0 ? null : k
    if (e.type === 'pointerdown') tell()
  }
  const leave = (e: PointerEvent) => {
    if (e.pointerType !== 'touch') active.value = null
  }
  const onKey = (e: KeyboardEvent) => {
    const n = at().length
    const k = active.value
    if (!n || (e.key === 'Escape' && k === null)) return
    const forward = k === null ? 0 : Math.min(n - 1, k + 1)
    const back = k === null ? n - 1 : Math.max(0, k - 1)
    // Rows read down, so there the down and up arrows step; elsewhere they are the page's.
    const steps: Record<string, number | null> = vertical
      ? { ArrowDown: forward, ArrowUp: back, Home: 0, End: n - 1, Escape: null }
      : { ArrowRight: forward, ArrowLeft: back, Home: 0, End: n - 1, Escape: null }
    const next = steps[e.key]
    if (next === undefined) return
    e.preventDefault()
    active.value = next
    tell()
  }
  const clear = () => {
    active.value = null
    said.value = ''
  }
  return { active, point, leave, onKey, clear, said }
}
