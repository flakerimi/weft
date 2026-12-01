<script setup vapor lang="ts">
import { LineChart } from '@weft/ui'

const months = ['Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov']
const online = [120, 190, 150, 240, 220, 310]
const store = [90, 80, 110, 100, 140, 130]
const series = [
  { name: 'Online', points: months.map((x, i) => ({ x, y: online[i]! })) },
  { name: 'In store', points: months.map((x, i) => ({ x, y: store[i]! })) },
]
</script>

<template>
  <LineChart :series="series" label="Orders by month" />
</template>
