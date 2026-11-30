<script setup vapor lang="ts">
import { ref } from 'vue'
import AreaChart from '../../../src/charts/AreaChart.vue'
import type { ChartSeries } from '../../../src/charts/chart.ts'

const props = withDefaults(defineProps<{ series?: ChartSeries[]; stacked?: boolean }>(), { series: undefined })
const data = ref<ChartSeries[]>(
  props.series ?? [
    { name: 'Paid', points: [{ x: 'Q1', y: 40 }, { x: 'Q2', y: 60 }, { x: 'Q3', y: 50 }] },
    { name: 'Free', points: [{ x: 'Q1', y: 20 }, { x: 'Q2', y: 30 }, { x: 'Q3', y: 45 }] },
  ],
)
function grow(x: string, ys: number[]) {
  data.value.forEach((s, i) => s.points.push({ x, y: ys[i]! }))
}
defineExpose({ grow })
</script>

<template>
  <AreaChart :series="data" label="Accounts by quarter" :stacked="stacked" />
</template>
