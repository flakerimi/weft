<script setup vapor lang="ts">
// The parts of one whole: a ring cut into a slice per part, from the top,
// clockwise (up to six colours, --weft-chart-1 to -6), with each part named
// beside it with its value and its share, and an optional line in the
// middle. An svg image named by `label`, which takes focus: the arrow keys,
// a pointer, or a press on touch mark a part and say it, on its slice or on
// its name beside the ring (a slice can be too thin to press); a hidden
// table carries the data. It redraws in place as its parts change.
import { computed, ref, useTemplateRef, watch } from 'vue'
import { useWeft } from '../adaptive/context.ts'
import { useWidth } from '../adaptive/useWidth.ts'
import { useId } from '../headless/useId.ts'
import { CHART_LABELS, seriesColor, yText, type ChartLabels } from './chart.ts'
// The chart colours, --weft-chart-1 to -6, which the theme every page inlines
// leaves out: the page build and the dev server read this as the site's theme's.
import '@weft/themes/chart.css'
import '../styles/base.css'
import '../styles/chart.css'

const props = defineProps<{
  /** The parts: `{ label, value }`. A value that is not a positive finite number has no slice, and keeps its row in the table. */
  items: { label: string; value: number }[]
  /** What the chart shows, said as its name and the caption of its table: "Orders by channel". */
  label: string
  /** A line in the middle of the ring, such as the total: "1,240 orders". */
  total?: string
  /** A value as text, beside each part, in the tooltip and in the table; defaults to the number for the locale. */
  format?: (value: number) => string
  /** The words it says; give some or all to translate them. */
  labels?: Partial<ChartLabels>
}>()

const weft = useWeft()
const root = useTemplateRef<HTMLElement>('root')
const width = useWidth(root)
const widthId = width.id
const t = computed<ChartLabels>(() => ({ ...CHART_LABELS, ...props.labels }))
const hintId = useId()

// The ring: its middle, its radius, and a point on it at a share of the way round from the top.
const [C, R] = [50, 42]
/** The least share a slice is drawn as: half a degree. */
const MIN = 1 / 720
const round = (n: number) => Math.round(n * 100) / 100
const on = (share: number) => {
  const a = (share * 360 - 90) * (Math.PI / 180)
  return `${round(C + R * Math.cos(a))} ${round(C + R * Math.sin(a))}`
}

/** Each part with what it reads as, and its slice when it has one. */
const parts = computed(() => {
  // A fixed fallback locale, so the server and the browser format alike.
  const locale = weft.locale.value ?? 'en-US'
  const share = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 1 })
  const drawn = (v: number) => Number.isFinite(v) && v > 0
  const sum = props.items.reduce((n, item) => n + (drawn(item.value) ? item.value : 0), 0)
  // What each part is drawn as: its share, or half a degree when it is less,
  // the room for those taken from the larger parts in proportion, so the
  // slices fill the ring exactly and none lies on another.
  const shares = props.items.map((item) => (drawn(item.value) && sum ? item.value / sum : 0))
  const small = shares.filter((p) => p > 0 && p < MIN).length * MIN
  const large = shares.reduce((n, p) => n + (p >= MIN ? p : 0), 0)
  const shown = shares.map((p) => (p <= 0 ? 0 : p < MIN ? MIN : large ? (p * (1 - small)) / large : p))
  let from = 0
  return props.items.map((item, i) => {
    if (!drawn(item.value) || !sum) return { label: item.label, series: seriesColor(i), value: '', share: '', d: '' }
    const part = shares[i]!
    const to = from + shown[i]!
    // An arc that starts and ends on one point draws nothing, and one that
    // all but closes the ring rounds to that: past half the ring a slice is
    // two arcs through its middle, each under a half circle.
    const arc = (end: number) => `A${R} ${R} 0 0 1 ${on(end)}`
    const d = shown[i]! > 0.5 ? `M${on(from)}${arc(from + (to - from) / 2)}${arc(to)}` : `M${on(from)}${arc(to)}`
    from = to
    // A share the percent rounds to none or to all is not that: it says so.
    let text = share.format(part)
    if (text === share.format(0)) text = `<${share.format(0.001)}`
    else if (part < 1 && text === share.format(1)) text = `>${share.format(0.999)}`
    return { label: item.label, series: seriesColor(i), value: yText(item.value, locale, props.format), share: text, d }
  })
})
/** The parts with a slice, by their place among all the parts. */
const drawn = computed(() => parts.value.flatMap((p, i) => (p.d ? [i] : [])))
const empty = computed(() => !drawn.value.length)

/** The part marked, by its place among those drawn; and what the live region says of it. */
const active = ref<number | null>(null)
const said = ref('')
const show = (k: number | null) => {
  active.value = k
  const p = k === null ? undefined : parts.value[drawn.value[k]!]
  // Said when the user moves to a part, not as live data changes under it.
  said.value = p ? `${p.label}: ${p.value}, ${p.share}` : ''
}
// Parts that go keep the mark on one that is still there.
watch(
  () => drawn.value.length,
  (n) => {
    if (active.value !== null && active.value >= n) active.value = n ? n - 1 : null
  },
)
function onKey(e: KeyboardEvent) {
  const n = drawn.value.length
  const k = active.value
  if (!n || (e.key === 'Escape' && k === null)) return
  // Round the ring: after the last part comes the first.
  const steps: Record<string, number | null> = {
    ArrowRight: k === null ? 0 : (k + 1) % n,
    ArrowDown: k === null ? 0 : (k + 1) % n,
    ArrowLeft: k === null ? n - 1 : (k - 1 + n) % n,
    ArrowUp: k === null ? n - 1 : (k - 1 + n) % n,
    Home: 0,
    End: n - 1,
    Escape: null,
  }
  const next = steps[e.key]
  if (next === undefined) return
  e.preventDefault()
  show(next)
}
/**
 * A pointer over a slice, or over a part's name beside the ring, marks the
 * part; only a press says it, so a mouse crossing the ring is quiet. A part
 * with no slice has nothing to mark.
 */
function over(i: number, e: PointerEvent) {
  const k = drawn.value.indexOf(i)
  if (k < 0) return
  if (e.type === 'pointerdown') show(k)
  else active.value = k
}
/**
 * A press on a part's name, which is no control, takes focus from the ring
 * when the ring had it: the blur that follows must keep the part the press
 * chose. Set by the press, and spent by that blur or by the ring's next focus.
 */
let namePressed = false
function pressName(i: number, e: PointerEvent) {
  if (drawn.value.indexOf(i) >= 0) namePressed = true
  over(i, e)
}
function onBlur() {
  if (!namePressed) show(null)
  namePressed = false
}
const leave = (e: PointerEvent) => {
  if (e.pointerType !== 'touch') active.value = null
}
const isActive = (i: number) => active.value !== null && drawn.value[active.value] === i
</script>

<template>
  <div ref="root" class="weft-chart weft-donut" :data-width="width" :data-weft-w="widthId">
    <div class="weft-donut__ring" @pointerleave="leave">
      <svg class="weft-chart__svg" role="img" :aria-label="label" :aria-describedby="empty ? undefined : hintId" tabindex="0" viewBox="0 0 100 100" @keydown="onKey" @focus="namePressed = false" @blur="onBlur">
        <template v-for="(p, i) in parts" :key="i">
          <path
            v-if="p.d"
            class="weft-donut__slice"
            :data-series="p.series"
            :data-active="isActive(i) ? '' : undefined"
            :d="p.d"
            @pointerenter="over(i, $event)"
            @pointerdown="over(i, $event)"
          />
        </template>
      </svg>
      <p v-if="empty" class="weft-chart__empty">{{ t.empty }}</p>
      <p v-else-if="total" class="weft-donut__total">{{ total }}</p>
    </div>
    <ul v-if="!empty" class="weft-donut__legend" aria-hidden="true" @pointerleave="leave">
      <li v-for="(p, i) in parts" :key="i" :data-series="p.series" :data-active="isActive(i) ? '' : undefined" @pointerenter="over(i, $event)" @pointerdown="pressName(i, $event)">
        <span class="weft-chart__swatch" /><span class="weft-donut__name">{{ p.label }}</span><b>{{ p.value }}</b><span class="weft-donut__share">{{ p.share }}</span>
      </li>
    </ul>
    <div v-if="!empty" class="weft-chart__data weft-visually-hidden">
      <table>
        <caption>{{ label }}</caption>
        <tbody>
          <tr v-for="(p, i) in parts" :key="i"><th scope="row">{{ p.label }}</th><td>{{ p.value }}</td><td>{{ p.share }}</td></tr>
        </tbody>
      </table>
    </div>
    <p v-if="!empty" :id="hintId" class="weft-visually-hidden">{{ t.keys }}</p>
    <p class="weft-chart__said weft-visually-hidden" aria-live="polite">{{ said }}</p>
  </div>
</template>
