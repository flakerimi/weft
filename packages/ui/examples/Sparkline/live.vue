<script setup vapor lang="ts">
// A reading a second. In an app the values come from the server:
//   const { points } = useLiveSeries('load', (e) => (e.data as { percent: number }).percent)
//   and :values="points.map((p) => p.v)"
// The gallery has no /api/live, so a timer stands in.
import { onMounted, onUnmounted, ref } from 'vue'
import { Sparkline } from '@weft/ui'

const load = ref([42, 47, 44, 51, 58, 55, 49, 53])
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  timer = setInterval(() => {
    const last = load.value.at(-1)!
    load.value = [...load.value, Math.min(100, Math.max(0, last + Math.round(Math.random() * 12 - 6)))].slice(-40)
  }, 1000)
})
onUnmounted(() => clearInterval(timer))
</script>

<template>
  <Sparkline :values="load" label="Server load, percent" area />
</template>
