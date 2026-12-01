<script setup vapor lang="ts">
import { ref } from 'vue'
import LineChart from '../../../src/charts/LineChart.vue'
import type { ChartSeries } from '../../../src/charts/chart.ts'

const props = withDefaults(defineProps<{ series?: ChartSeries[]; one?: boolean }>(), { series: undefined })
const months = ['Jan', 'Feb', 'Mar', 'Apr']
const data = ref<ChartSeries[]>(
  props.series ?? [
    { name: 'Online', points: months.map((x, i) => ({ x, y: [12, 18, 9, 15][i]! })) },
    ...(props.one ? [] : [{ name: 'Store', points: months.map((x, i) => ({ x, y: [4, 6, 7, 5][i]! })) }]),
  ],
)
/** Add a month to every series, in place, as live data does. */
function grow(x: string, ys: number[]) {
  data.value.forEach((s, i) => s.points.push({ x, y: ys[i]! }))
}
/** Drop the oldest month and add one, as a sliding window of live data does. */
function slide(x: string, ys: number[]) {
  data.value.forEach((s, i) => {
    s.points.shift()
    s.points.push({ x, y: ys[i]! })
  })
}
defineExpose({ grow, slide })
</script>

<template>
  <LineChart :series="data" label="Sales by month" />
</template>
