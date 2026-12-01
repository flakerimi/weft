<script setup vapor lang="ts">
// Tickets counted by team as they come. In an app the counts come from the server:
//   useLive('tickets', (e) => count((e.data as { team: string }).team))
// The gallery has no /api/live, so a timer stands in.
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { BarChart } from '@weft/ui'

const teams = ['Billing', 'Shipping', 'Accounts', 'Returns']
const counts = ref([12, 7, 9, 4])
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  timer = setInterval(() => {
    const i = Math.floor(Math.random() * teams.length)
    counts.value = counts.value.map((n, k) => (k === i ? n + 1 : n))
  }, 1000)
})
onUnmounted(() => clearInterval(timer))
const series = computed(() => [{ name: 'Open tickets', points: teams.map((x, i) => ({ x, y: counts.value[i]! })) }])
</script>

<template>
  <BarChart :series="series" label="Open tickets by team" horizontal />
</template>
