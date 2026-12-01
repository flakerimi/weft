<script setup vapor lang="ts">
// Values over time, or over any ordered x: a line per series (up to six
// colours, --weft-chart-1 to -6), over round y ticks, with a legend for two
// series or more. An svg image named by `label`, which takes focus: the
// arrow keys, a pointer, or a press on touch show the values at the nearest
// x, said to assistive technology too; a hidden table carries the data. It
// redraws in place as its series change (live data), and fills its
// container's width, its height set by its width class.
import { computed } from 'vue'
import { useWeft } from '../adaptive/context.ts'
import ChartFrame from './parts/ChartFrame.vue'
import { cartesian, linePath, pointPath, seriesColor, type ChartLabels, type ChartSeries, type ChartX } from './chart.ts'
// The chart colours, --weft-chart-1 to -6, which the theme every page inlines
// leaves out: the page build and the dev server read this as the site's theme's.
import '@weft/themes/chart.css'
import '../styles/base.css'
import '../styles/chart.css'

const props = defineProps<{
  /** The lines: `{ name, points: [{ x, y }] }`. An x is a number, a Date or a category. */
  series: ChartSeries[]
  /** What the chart shows, said as its name and the caption of its table: "Orders per day". */
  label: string
  /** An x as text, on the axis, in the tooltip and in the table; a Date defaults to its UTC day ("Nov 30"). */
  xFormat?: (x: ChartX) => string
  /** A value as text, in the tooltip and the table, and each y tick; defaults to the number for the locale. */
  yFormat?: (y: number) => string
  /** The words it says; give some or all to translate them. */
  labels?: Partial<ChartLabels>
}>()

const weft = useWeft()
// A fixed fallback locale, so the server and the browser format alike.
const model = computed(() => cartesian(props.series, { locale: weft.locale.value ?? 'en-US', xFormat: props.xFormat, yFormat: props.yFormat }))
const marks = computed(() =>
  props.series.flatMap((_, s) => {
    const tops = model.value.tops.map((row) => row[s])
    return [
      { key: `l${s}`, kind: 'line' as const, series: seriesColor(s), d: linePath(model.value.at, tops) },
      { key: `p${s}`, kind: 'point' as const, series: seriesColor(s), d: pointPath(model.value.at, tops) },
    ]
  }),
)
</script>

<template>
  <ChartFrame :label="label" :model="model" :marks="marks" :labels="labels" />
</template>
