<script setup vapor lang="ts">
// A live table and a live series in an island (live-island.test.ts and
// live-island-ssr.test.ts): the server draws them as they are before any
// event, opening nothing; hydration's first render draws the same; the
// page's one stream opens only once the island has mounted.
import { DataTable, useLive, useLiveSeries, type TableColumn, type TableFetch } from '@weft/ui'

interface Product {
  id: number
  name: string
}
const columns: TableColumn<Product>[] = [{ key: 'name', label: 'Name', rowHeader: true }]
const list: TableFetch<Product> = async () => {
  const res = await fetch('/api/products')
  return (await res.json()) as { items: Product[]; total: number }
}
const { connected } = useLive('products', () => {})
const { points } = useLiveSeries('sales.recorded', (e) => (e.data as { value: number }).value)
</script>

<template>
  <div class="live">
    <p class="state">{{ connected ? 'Live' : 'Waiting' }} {{ points.length }}</p>
    <DataTable :columns="columns" :fetch="list" name="product" caption="Products" :searchable="false" :per-page="5" live="products" />
  </div>
</template>
