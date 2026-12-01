<script setup vapor lang="ts">
import { BarChart } from '@weft/ui'

const months = ['Aug', 'Sep', 'Oct', 'Nov']
const online = [150, 240, 220, 310]
const store = [110, 100, 140, 130]
const series = [
  { name: 'Online', points: months.map((x, i) => ({ x, y: online[i]! })) },
  { name: 'In store', points: months.map((x, i) => ({ x, y: store[i]! })) },
]
</script>

<template>
  <BarChart :series="series" label="Orders by month" />
</template>
