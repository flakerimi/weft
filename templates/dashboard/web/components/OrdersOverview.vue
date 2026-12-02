<script setup vapor lang="ts">
// An island on the front page: what the orders add up to, from
// GET /api/orders/stats, read again whenever an order is made, changed or
// deleted (the orders topic of /api/live). A visitor who is not signed in is
// sent to sign in and back.
import { computed, onMounted, ref } from 'vue'
import { entityProblem, requireSession, sessionEnded, useLive, type ChartSeries } from '@weft/ui'
import { api, ApiError, type OrderInput, type Stats } from '../.weft-types/api.ts'

const stats = ref<Stats | null>(null)
const problem = ref('')
const allowed = ref(false)
const adding = ref(false)

// One read at a time: a change that comes during a read asks for one more.
let reading = false
let again = false
async function load() {
  if (!allowed.value) return
  if (reading) {
    again = true
    return
  }
  reading = true
  try {
    stats.value = await api.orders.stats()
    problem.value = ''
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) void sessionEnded()
    else problem.value = entityProblem(e, new Set()).message
  } finally {
    reading = false
    if (again) {
      again = false
      void load()
    }
  }
}

onMounted(async () => {
  allowed.value = (await requireSession({ perm: 'orders:read' })) !== null
  await load()
})
useLive('orders', () => void load(), { onReset: () => void load() })

const money = (v: number) => v.toLocaleString(undefined, { style: 'currency', currency: 'USD', maximumFractionDigits: 0 })
const title = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

const byDay = computed<ChartSeries[]>(() => [
  { name: 'Revenue', points: (stats.value?.by_day ?? []).map((d) => ({ x: new Date(`${d.day}T00:00:00Z`), y: d.revenue })) },
])
const byStatus = computed(() => (stats.value?.by_status ?? []).map((s) => ({ label: title(s.status), value: s.orders })))

// Twelve orders over the last ten days, so a new app has something to draw.
async function addSamples() {
  adding.value = true
  const customers = ['Northline', 'Brightside', 'Lumen', 'Harbor & Co', 'Atlas', 'Juniper']
  const statuses: OrderInput['status'][] = ['pending', 'paid', 'shipped']
  try {
    for (let i = 0; i < 12; i++) {
      const day = new Date(Date.now() - (i % 10) * 86_400_000).toISOString().slice(0, 10)
      await api.orders.create({ customer: customers[i % customers.length]!, total: 40 + ((i * 37) % 260), status: statuses[i % statuses.length]!, placed: `${day}T00:00:00Z` })
    }
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) void sessionEnded()
    else problem.value = entityProblem(e, new Set()).message
  } finally {
    adding.value = false
    void load()
  }
}
</script>

<template>
  <Guard perm="orders:read">
    <Stack :gap="6">
      <Alert v-if="problem" tone="danger" :title="problem" />
      <Grid :cols="{ narrow: 1, regular: 3, wide: 3 }">
        <StatCard label="Orders" icon="receipt" :value="stats?.orders" :loading="!stats" />
        <StatCard label="Revenue" icon="banknote" :value="stats ? money(stats.revenue) : undefined" :loading="!stats" />
        <StatCard label="Waiting to be paid" icon="clock" :value="stats?.open" :loading="!stats" />
      </Grid>
      <EmptyState v-if="stats && stats.orders === 0" title="No orders yet" description="Make one on the Orders page, or add a few to see the dashboard at work.">
        <template #actions><Button label="Add sample orders" perm="orders:create" :loading="adding" @click="addSamples" /></template>
      </EmptyState>
      <Grid v-else-if="stats" :cols="{ narrow: 1, regular: 1, wide: 2 }">
        <Card>
          <template #header>Revenue by day</template>
          <BarChart :series="byDay" label="Revenue by day, the last 14 days" :y-format="money" />
        </Card>
        <Card>
          <template #header>Orders by status</template>
          <DonutChart :items="byStatus" label="Orders by status" :total="`${stats.orders.toLocaleString()} orders`" />
        </Card>
      </Grid>
    </Stack>
    <template #loading><Skeleton height="16rem" /></template>
  </Guard>
</template>
