<script setup vapor lang="ts">
// Amounts over time, filled down to zero: an area per series under its line
// (up to six colours, --weft-chart-1 to -6), overlapping, or `stacked`, each
// on the ones before it so the top is the total. Otherwise LineChart's: an
// svg image named by `label` that takes focus, a tooltip under a pointer, a
// press or the arrow keys (each series' own value, said too), a hidden table
// of the data, and in-place redraws as its series change.
import { computed } from 'vue'
import { useWeft } from '../adaptive/context.ts'
import ChartFrame from './parts/ChartFrame.vue'
import { areaPath, cartesian, linePath, pointPath, seriesColor, type ChartLabels, type ChartSeries, type ChartX } from './chart.ts'
// The chart colours, --weft-chart-1 to -6, which the theme every page inlines
// leaves out: the page build and the dev server read this as the site's theme's.
import '@weft/themes/chart.css'
import '../styles/base.css'
import '../styles/chart.css'

const props = defineProps<{
  /** The areas: `{ name, points: [{ x, y }] }`, the first at the bottom when stacked. An x is a number, a Date or a category. */
  series: ChartSeries[]
  /** What the chart shows, said as its name and the caption of its table: "Accounts by plan". */
  label: string
  /** Each series on the ones before it, so the top line is the total; a series without a value at an x adds nothing there, and has a gap. */
  stacked?: boolean
  /** An x as text, on the axis, in the tooltip and in the table; a Date defaults to its UTC day ("Nov 30"). */
  xFormat?: (x: ChartX) => string
  /** A value as text, in the tooltip and the table, and each y tick; defaults to the number for the locale. */
  yFormat?: (y: number) => string
  /** The words it says; give some or all to translate them. */
  labels?: Partial<ChartLabels>
}>()

const weft = useWeft()
// A fixed fallback locale, so the server and the browser format alike.
const model = computed(() =>
  cartesian(props.series, { locale: weft.locale.value ?? 'en-US', xFormat: props.xFormat, yFormat: props.yFormat, stacked: props.stacked, zero: true }),
)
// Every area first, then every line over them, so no fill hides a line.
const marks = computed(() => {
  const { at, tops, bottoms, values } = model.value
  // A series with no value at an x has a gap there, stacked or not: its
  // area and its line stop, and never fall to zero or run along the band below.
  const top = (s: number) => tops.map((row, k) => (values[k]![s] === undefined ? undefined : row[s]))
  const areas = props.series.map((_, s) => ({
    key: `a${s}`,
    kind: 'area' as const,
    series: seriesColor(s),
    d: at.length ? areaPath(at, top(s), bottoms.map((row) => row[s]!)) : '',
  }))
  const lines = props.series.map((_, s) => ({
    key: `l${s}`,
    kind: 'line' as const,
    series: seriesColor(s),
    d: linePath(at, top(s)),
  }))
  const points = props.series.map((_, s) => ({
    key: `p${s}`,
    kind: 'point' as const,
    series: seriesColor(s),
    d: pointPath(at, top(s)),
  }))
  return [...areas, ...lines, ...points]
})
</script>

<template>
  <ChartFrame :label="label" :model="model" :marks="marks" :labels="labels" />
</template>
