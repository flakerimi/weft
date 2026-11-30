<script setup vapor lang="ts">
// The frame a chart with an x and a y axis is drawn in (LineChart,
// AreaChart): a legend when there are two series or more, the y labels
// beside the plot and the x labels under it, the plot's svg (an image named
// by the label, which takes focus) with its grid and the marks the chart
// gives, a tooltip of the nearest x (under a pointer, a press on touch, or
// the arrow keys), the "No data" state, and the hidden table of the data.
//
// Everything is placed in percent of the plot (chart.ts), so the server's
// markup is the browser's at any width; useWidth gives the box its width
// class, and only CSS changes between widths (the plot's height, half the x
// labels when narrow).
import { computed, ref, useTemplateRef, watch } from 'vue'
import { useWidth } from '../../adaptive/useWidth.ts'
import { CHART_LABELS, nearest, seriesColor as colour, type Cartesian, type ChartLabels } from '../chart.ts'

const props = defineProps<{
  label: string
  model: Cartesian
  /** What the chart draws in the plot: each mark's path, its colour (1 to 6), and whether it is a line or an area. */
  marks: { key: string; kind: 'line' | 'area'; series: number; d: string }[]
  labels?: Partial<ChartLabels>
}>()

const root = useTemplateRef<HTMLElement>('root')
const width = useWidth(root)
const widthId = width.id
const t = computed<ChartLabels>(() => ({ ...CHART_LABELS, ...props.labels }))
const pct = (n: number) => `${Math.round(n * 100) / 100}%`

const grid = computed(() => props.model.yTicks.map((tick) => `M0 ${Math.round(tick.at * 100) / 100}H100`).join(''))
/** The marks with something to draw: a series with no points has none. */
const drawn = computed(() => props.marks.filter((m) => m.d))
const yLabels = computed(() => props.model.yTicks.map((tick) => tick.text).reverse())

/** The x the tooltip is at, by its place in the model's keys; null when none is. */
const active = ref<number | null>(null)
const count = computed(() => props.model.keys.length)
// Data that shrinks keeps the tooltip on a point that is still there.
watch(count, (n) => {
  if (active.value !== null && active.value >= n) active.value = n ? n - 1 : null
})

const tip = computed(() => {
  const k = active.value
  const m = props.model
  if (k === null || k >= m.keys.length) return null
  const row = m.rows[k]!
  const items = m.columns.flatMap((name, s) =>
    m.values[k]![s] === undefined ? [] : [{ name, series: colour(s), value: row.values[s]!, top: m.tops[k]![s]! }],
  )
  return { x: row.x, at: m.at[k]!, items }
})
const said = computed(() => (tip.value ? `${tip.value.x}: ${tip.value.items.map((i) => `${i.name} ${i.value}`).join(', ')}` : ''))

function point(e: PointerEvent) {
  const box = (e.currentTarget as HTMLElement).getBoundingClientRect()
  if (!box.width) return
  const k = nearest(props.model.at, ((e.clientX - box.left) / box.width) * 100)
  active.value = k < 0 ? null : k
}
// A mouse that leaves takes the tooltip with it; a finger lifting leaves it where it pressed.
function leave(e: PointerEvent) {
  if (e.pointerType !== 'touch') active.value = null
}

function onKey(e: KeyboardEvent) {
  const n = count.value
  if (!n) return
  const k = active.value
  let next: number | null
  switch (e.key) {
    case 'ArrowRight':
      next = k === null ? 0 : Math.min(n - 1, k + 1)
      break
    case 'ArrowLeft':
      next = k === null ? n - 1 : Math.max(0, k - 1)
      break
    case 'Home':
      next = 0
      break
    case 'End':
      next = n - 1
      break
    case 'Escape':
      if (k === null) return
      next = null
      break
    default:
      return
  }
  e.preventDefault()
  active.value = next
}
</script>

<template>
  <div ref="root" class="weft-chart" :data-width="width" :data-weft-w="widthId">
    <ul v-if="model.columns.length > 1" class="weft-chart__legend" aria-hidden="true">
      <li v-for="(name, s) in model.columns" :key="s" :data-series="colour(s)"><span class="weft-chart__swatch" />{{ name }}</li>
    </ul>
    <div class="weft-chart__body">
      <div class="weft-chart__y" aria-hidden="true">
        <span v-for="(text, i) in yLabels" :key="i">{{ text }}</span>
      </div>
      <div class="weft-chart__plot" @pointermove="point" @pointerdown="point" @pointerleave="leave" @pointercancel="active = null">
        <svg
          class="weft-chart__svg"
          role="img"
          :aria-label="label"
          tabindex="0"
          viewBox="0 0 100 100"
          preserveAspectRatio="none"
          @keydown="onKey"
          @blur="active = null"
        >
          <path v-if="!model.empty" class="weft-chart__grid" :d="grid" />
          <path v-for="m in drawn" :key="m.key" :class="`weft-chart__${m.kind}`" :data-series="m.series" :d="m.d" />
        </svg>
        <p v-if="model.empty" class="weft-chart__empty">{{ t.empty }}</p>
        <template v-if="tip">
          <span class="weft-chart__cross" :style="{ left: pct(tip.at) }" />
          <span v-for="item in tip.items" :key="item.name" class="weft-chart__dot" :data-series="item.series" :style="{ left: pct(tip.at), top: pct(item.top) }" />
          <div class="weft-chart__tip" :data-side="tip.at > 50 ? 'start' : 'end'" :style="{ left: pct(tip.at) }" aria-hidden="true">
            <p class="weft-chart__tip-x">{{ tip.x }}</p>
            <ul>
              <li v-for="item in tip.items" :key="item.name" :data-series="item.series"><span>{{ item.name }}</span><b>{{ item.value }}</b></li>
            </ul>
          </div>
        </template>
      </div>
      <div class="weft-chart__x" aria-hidden="true">
        <span v-for="(tick, i) in model.xTicks" :key="i" :data-edge="tick.edge" :data-wide="tick.narrow ? undefined : ''" :style="{ left: pct(tick.at) }">{{ tick.text }}</span>
      </div>
    </div>
    <table v-if="!model.empty" class="weft-visually-hidden">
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
    <p class="weft-chart__said weft-visually-hidden" aria-live="polite">{{ said }}</p>
  </div>
</template>
