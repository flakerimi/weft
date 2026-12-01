<script setup vapor lang="ts">
// Amounts by category: a bar per value from zero, the series side by side
// in each category's band or, stacked, one on the other (up to six colours,
// --weft-chart-1 to -6), over round ticks, with a legend for two series or
// more. `horizontal` lays the bars on their side, a row per category, for
// long names or many categories. An svg image named by `label`, which takes
// focus: the arrow keys, a pointer, or a press on touch show a category's
// values, said to assistive technology too; a hidden table carries the data.
// It redraws in place as its series change, and fills its container's width.
import { computed, useTemplateRef } from 'vue'
import { useWeft } from '../adaptive/context.ts'
import { useWidth } from '../adaptive/useWidth.ts'
import { useId } from '../headless/useId.ts'
import ChartFrame from './parts/ChartFrame.vue'
import { barPath, cartesian, CHART_LABELS, seriesColor, useChartCursor, type ChartLabels, type ChartSeries, type ChartX } from './chart.ts'
// The chart colours, --weft-chart-1 to -6, which the theme every page inlines
// leaves out: the page build and the dev server read this as the site's theme's.
import '@weft/themes/chart.css'
import '../styles/base.css'
import '../styles/chart.css'

const props = defineProps<{
  /** The bars: `{ name, points: [{ x, y }] }`. Each x is a category with a band of its own, in the order it first comes (numbers and dates by their value). */
  series: ChartSeries[]
  /** What the chart shows, said as its name and the caption of its table: "Orders by month". */
  label: string
  /** The bars lie on their side, a row per category, the values along the x axis. */
  horizontal?: boolean
  /** Each series on the one before it, so a bar's whole length is the total. */
  stacked?: boolean
  /** A category as text, on the axis, in the tooltip and in the table; a Date defaults to its UTC day ("Nov 30"). */
  xFormat?: (x: ChartX) => string
  /** A value as text, in the tooltip and the table, and each tick; defaults to the number for the locale. */
  yFormat?: (y: number) => string
  /** The words it says; give some or all to translate them. */
  labels?: Partial<ChartLabels>
}>()

const weft = useWeft()
// A fixed fallback locale, so the server and the browser format alike.
const model = computed(() =>
  cartesian(props.series, { locale: weft.locale.value ?? 'en-US', xFormat: props.xFormat, yFormat: props.yFormat, stacked: props.stacked, zero: true, band: true }),
)

/** A bar takes this share of its band, the rest being the space between bands. */
const FILL = 0.7
/**
 * One path per series: its bar in each band it has a value in. `across` is
 * the band's own axis in percent (x when the bars stand, y when they lie),
 * and a value runs from its bottom (zero, or the series under it) to its top.
 */
const marks = computed(() => {
  const { at, tops, bottoms, values } = model.value
  const n = at.length
  const band = n ? 100 / n : 0
  const each = props.stacked ? band * FILL : (band * FILL) / Math.max(1, props.series.length)
  return props.series.map((_, s) => {
    let d = ''
    for (let k = 0; k < n; k++) {
      if (values[k]![s] === undefined) continue
      const a0 = at[k]! - (band * FILL) / 2 + (props.stacked ? 0 : s * each)
      const [top, bottom] = [tops[k]![s]!, bottoms[k]![s]!]
      // Lying down, a value's place from the top is its place from the right.
      d += props.horizontal ? barPath(Math.min(100 - top, 100 - bottom), Math.max(100 - top, 100 - bottom), a0, a0 + each) : barPath(a0, a0 + each, top, bottom)
    }
    return { key: `b${s}`, kind: 'bar' as const, series: seriesColor(s), d }
  })
})

// Lying down the chart draws its own frame: the categories beside the rows, the values under them.
const root = useTemplateRef<HTMLElement>('root')
const width = useWidth(root)
const widthId = width.id
const t = computed<ChartLabels>(() => ({ ...CHART_LABELS, ...props.labels }))
const pct = (n: number) => `${Math.round(n * 100) / 100}%`
const hintId = useId()
const grid = computed(() => model.value.yTicks.map((tick) => `M${Math.round((100 - tick.at) * 100) / 100} 0V100`).join(''))
const tip = computed(() => {
  const k = active.value
  const m = model.value
  if (k === null || k >= m.keys.length) return null
  const row = m.rows[k]!
  const items = m.columns.flatMap((name, s) => (m.values[k]![s] === undefined ? [] : [{ name, series: seriesColor(s), value: row.values[s]! }]))
  return { x: row.x, at: m.at[k]!, items }
})
const saying = computed(() => (tip.value ? `${tip.value.x}: ${tip.value.items.map((i) => `${i.name} ${i.value}`).join(', ')}` : ''))
const { active, point, leave, onKey, clear, said } = useChartCursor(() => model.value.at, () => saying.value, true)
</script>

<template>
  <ChartFrame v-if="!horizontal" :label="label" :model="model" :marks="marks" :labels="labels" bars />
  <div v-else ref="root" class="weft-chart weft-bars" :data-width="width" :data-weft-w="widthId" data-bars>
    <ul v-if="model.columns.length > 1" class="weft-chart__legend" aria-hidden="true">
      <li v-for="(name, s) in model.columns" :key="s" :data-series="seriesColor(s)"><span class="weft-chart__swatch" />{{ name }}</li>
    </ul>
    <div class="weft-chart__body">
      <div class="weft-bars__names" aria-hidden="true">
        <span v-for="(row, k) in model.rows" :key="k">{{ row.x }}</span>
      </div>
      <div class="weft-chart__plot" :style="{ blockSize: `${Math.max(2, model.rows.length) * 2.4}em` }" @pointermove="point" @pointerdown="point" @pointerleave="leave" @pointercancel="clear">
        <svg
          class="weft-chart__svg"
          role="img"
          :aria-label="label"
          :aria-describedby="model.empty ? undefined : hintId"
          tabindex="0"
          viewBox="0 0 100 100"
          preserveAspectRatio="none"
          @keydown="onKey"
          @blur="clear"
        >
          <path v-if="!model.empty" class="weft-chart__grid" :d="grid" />
          <template v-for="m in marks" :key="m.key">
            <path v-if="m.d" class="weft-chart__bar" :data-series="m.series" :d="m.d" />
          </template>
        </svg>
        <p v-if="model.empty" class="weft-chart__empty">{{ t.empty }}</p>
        <div v-if="tip" class="weft-chart__tip" data-side="end" :style="{ top: pct(tip.at), left: '50%' }" aria-hidden="true">
          <p class="weft-chart__tip-x">{{ tip.x }}</p>
          <ul>
            <li v-for="(item, i) in tip.items" :key="i" :data-series="item.series"><span>{{ item.name }}</span><b>{{ item.value }}</b></li>
          </ul>
        </div>
      </div>
      <div class="weft-chart__x weft-bars__ticks" aria-hidden="true">
        <span
          v-for="(tick, i) in model.yTicks"
          :key="i"
          :data-edge="tick.at === 100 ? 'start' : tick.at === 0 ? 'end' : undefined"
          :style="{ left: pct(100 - tick.at) }"
        >{{ tick.text }}</span>
      </div>
    </div>
    <div v-if="!model.empty" class="weft-chart__data weft-visually-hidden">
      <table>
        <caption>{{ label }}</caption>
        <thead>
          <tr><td /><th v-for="(name, s) in model.columns" :key="s" scope="col">{{ name }}</th></tr>
        </thead>
        <tbody>
          <tr v-for="(row, k) in model.rows" :key="k">
            <th scope="row">{{ row.x }}</th>
            <td v-for="(value, s) in row.values" :key="s">{{ value }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <p v-if="!model.empty" :id="hintId" class="weft-visually-hidden">{{ t.keys }}</p>
    <p class="weft-chart__said weft-visually-hidden" aria-live="polite">{{ said }}</p>
  </div>
</template>
