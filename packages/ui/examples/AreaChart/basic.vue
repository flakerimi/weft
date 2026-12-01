<script setup vapor lang="ts">
import { AreaChart } from '@weft/ui'

const weeks = ['W1', 'W2', 'W3', 'W4', 'W5', 'W6']
const series = [
  { name: 'Paid', points: weeks.map((x, i) => ({ x, y: [42, 48, 51, 58, 63, 71][i]! })) },
  { name: 'Trial', points: weeks.map((x, i) => ({ x, y: [18, 24, 20, 27, 25, 30][i]! })) },
]
</script>

<template>
  <AreaChart :series="series" label="Active accounts by week" stacked />
</template>
