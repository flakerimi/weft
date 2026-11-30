<script setup vapor lang="ts">
// A reading a second. useLiveSeries('requests', pick) will give these points
// from /api/live; until it is in @weft/ui, a timer stands in, in the same { t, v } shape.
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { AreaChart } from '@weft/ui'

const points = ref([120, 132, 128, 141, 150, 146, 158, 163].map((v, t) => ({ t, v })))
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  timer = setInterval(() => {
    const last = points.value.at(-1)!
    points.value = [...points.value, { t: last.t + 1, v: Math.max(0, last.v + Math.round(Math.random() * 20 - 10)) }].slice(-30)
  }, 1000)
})
onUnmounted(() => clearInterval(timer))
const series = computed(() => [{ name: 'Requests', points: points.value.map((p) => ({ x: p.t, y: p.v })) }])
</script>

<template>
  <AreaChart :series="series" label="Requests per second" :x-format="(t) => `${t}s`" />
</template>
