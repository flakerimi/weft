<script setup vapor lang="ts">
import { ref } from 'vue'
import BarChart from '../../../src/charts/BarChart.vue'
import type { ChartSeries } from '../../../src/charts/chart.ts'

const props = withDefaults(defineProps<{ series?: ChartSeries[]; stacked?: boolean; horizontal?: boolean }>(), { series: undefined })
const data = ref<ChartSeries[]>(props.series ?? [{ name: 'Orders', points: [{ x: 'Jan', y: 10 }, { x: 'Feb', y: 20 }] }])
/** Add a category to every series, in place, as live data does. */
function grow(x: string, ys: number[]) {
  data.value.forEach((s, i) => s.points.push({ x, y: ys[i]! }))
}
defineExpose({ grow })
</script>

<template>
  <BarChart :series="data" label="Orders by month" :stacked="stacked" :horizontal="horizontal" />
</template>
