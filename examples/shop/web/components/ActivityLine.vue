<script setup vapor lang="ts">
// The line ProductsActivity draws: a point for each product made, changed or
// deleted, counted as its event comes from /api/live. useLiveSeries keeps the
// newest sixty; the page holds one stream, which the table's live shares.
import { computed } from 'vue'
import { useLiveSeries } from '@weft/ui'

let changes = 0
const { points } = useLiveSeries('products', () => ++changes, { max: 60 })
const values = computed(() => points.value.map((p) => p.v))
</script>

<template>
  <Sparkline :values="values" label="Changes to the products since this page opened" area />
</template>
