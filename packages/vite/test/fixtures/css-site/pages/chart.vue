<script setup vapor lang="ts">
import LineChart from '@weft/ui/charts/LineChart.vue'

const series = [{ name: 'Orders', points: [{ x: 'Mon', y: 3 }, { x: 'Tue', y: 5 }] }]
</script>

<template>
  <main><LineChart :series="series" label="Orders" /></main>
</template>
