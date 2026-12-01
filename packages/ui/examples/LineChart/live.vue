<script setup vapor lang="ts">
// A point a second. In an app the points come from the server:
//   const { points } = useLiveSeries('orders', (e) => (e.data as { total: number }).total)
// The gallery has no /api/live, so a timer stands in, in the same { t, v } shape.
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { LineChart } from '@weft/ui'

const points = ref([40, 44, 41, 47, 52, 49, 55, 58].map((v, t) => ({ t, v })))
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  timer = setInterval(() => {
    const last = points.value.at(-1)!
    points.value = [...points.value, { t: last.t + 1, v: Math.max(0, last.v + Math.round(Math.random() * 10 - 5)) }].slice(-30)
  }, 1000)
})
onUnmounted(() => clearInterval(timer))
const series = computed(() => [{ name: 'Orders', points: points.value.map((p) => ({ x: p.t, y: p.v })) }])
</script>

<template>
  <LineChart :series="series" label="Orders per second" :x-format="(t) => `${t}s`" />
</template>
