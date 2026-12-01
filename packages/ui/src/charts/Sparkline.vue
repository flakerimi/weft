<script setup vapor lang="ts">
// A small chart of how one figure went, with no axes: its values left to
// right, the lowest at the bottom and the highest at the top, as a line in
// the first chart colour (--weft-chart-1), filled under with `area`. An svg
// image named by `label`, which takes focus: the arrow keys, a pointer or a
// press on touch show a value ("3 of 12: 18", said too); a hidden table
// carries the values. It fills its container, 40 px tall unless sized, and
// redraws in place as its values change.
import { computed, useTemplateRef } from 'vue'
import { useWeft } from '../adaptive/context.ts'
import { useWidth } from '../adaptive/useWidth.ts'
import { useId } from '../headless/useId.ts'
import { areaPath, CHART_LABELS, linePath, pointPath, useChartCursor, yText, type ChartLabels } from './chart.ts'
// The chart colours, --weft-chart-1 to -6, which the theme every page inlines
// leaves out: the page build and the dev server read this as the site's theme's.
import '@weft/themes/chart.css'
import '../styles/base.css'
import '../styles/chart.css'
import '../styles/sparkline.css'

const props = defineProps<{
  /** The figure's values, oldest first. */
  values: number[]
  /** What the values are, said as its name and the caption of its table: "Sign-ups this week". */
  label: string
  /** Fill under the line. */
  area?: boolean
  /** The words it says; give some or all to translate them. */
  labels?: Partial<ChartLabels>
}>()

const root = useTemplateRef<HTMLElement>('root')
const width = useWidth(root)
const widthId = width.id
const weft = useWeft()
const t = computed<ChartLabels>(() => ({ ...CHART_LABELS, ...props.labels }))
const pct = (n: number) => `${Math.round(n * 100) / 100}%`

const at = computed(() => props.values.map((_, i, all) => (all.length === 1 ? 50 : (i / (all.length - 1)) * 100)))
// A value that is not a finite number is a gap: no point, the line broken, an empty cell.
const drawn = computed(() => props.values.flatMap((v, i) => (Number.isFinite(v) ? [i] : [])))
const tops = computed(() => {
  const finite = drawn.value.map((i) => props.values[i]!)
  const lo = Math.min(...finite)
  const hi = Math.max(...finite)
  return props.values.map((v) => (!Number.isFinite(v) ? undefined : hi === lo ? 50 : 100 - ((v - lo) / (hi - lo)) * 100))
})
const line = computed(() => linePath(at.value, tops.value))
const dots = computed(() => pointPath(at.value, tops.value))
const fill = computed(() => (props.area ? areaPath(at.value, tops.value, at.value.map(() => 100)) : ''))
// A fixed fallback locale, so the server and the browser format alike.
const texts = computed(() => props.values.map((v) => (Number.isFinite(v) ? yText(v, weft.locale.value ?? 'en-US') : '')))

// The tooltip steps between the values there are, by their place among them.
const { active, point, leave, onKey, clear, said } = useChartCursor(() => drawn.value.map((i) => at.value[i]!), () => saying.value)
const tip = computed(() => {
  const i = active.value === null ? undefined : drawn.value[active.value]
  return i === undefined ? null : { k: i, at: at.value[i]!, top: tops.value[i]! }
})
const hintId = useId()
const saying = computed(() => (tip.value ? `${t.value.point(tip.value.k + 1, props.values.length)}: ${texts.value[tip.value.k]}` : ''))
</script>

<template>
  <div ref="root" class="weft-chart weft-sparkline" :data-width="width" :data-weft-w="widthId">
    <div class="weft-chart__plot" @pointermove="point" @pointerdown="point" @pointerleave="leave" @pointercancel="clear">
      <svg class="weft-chart__svg" role="img" :aria-label="label" :aria-describedby="drawn.length ? hintId : undefined" tabindex="0" viewBox="0 0 100 100" preserveAspectRatio="none" @keydown="onKey" @blur="clear">
        <path v-if="fill" class="weft-chart__area" data-series="1" :d="fill" />
        <path v-if="line" class="weft-chart__line" data-series="1" :d="line" />
        <path v-if="dots" class="weft-chart__point" data-series="1" :d="dots" />
      </svg>
      <p v-if="!drawn.length" class="weft-chart__empty">{{ t.empty }}</p>
      <template v-if="tip">
        <span class="weft-chart__dot" data-series="1" :style="{ left: pct(tip.at), top: pct(tip.top) }" />
        <div class="weft-chart__tip" :data-side="tip.at > 50 ? 'start' : 'end'" :style="{ left: pct(tip.at) }" aria-hidden="true"><b>{{ texts[tip.k] }}</b></div>
      </template>
    </div>
    <div v-if="drawn.length" class="weft-chart__data weft-visually-hidden">
      <table>
        <caption>{{ label }}</caption>
        <tbody>
          <tr v-for="(text, k) in texts" :key="k"><th scope="row">{{ k + 1 }}</th><td>{{ text }}</td></tr>
        </tbody>
      </table>
    </div>
    <p v-if="drawn.length" :id="hintId" class="weft-visually-hidden">{{ t.keys }}</p>
    <p class="weft-chart__said weft-visually-hidden" aria-live="polite">{{ said }}</p>
  </div>
</template>
