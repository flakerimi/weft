<script setup vapor lang="ts">
// On the front page, inside its screen's Guard: what the orders add up to,
// from GET /api/orders/stats, read again whenever an order is made, changed
// or deleted (the orders topic of /api/live). The Guard draws it only for
// someone signed in who may read orders, so it reads, and listens, from the
// moment it is mounted, and never for a visitor on the way to sign in.
//
// The route gives each of the last 14 days. The figures at the top are the
// last seven of them against the seven before, so each says how it is going,
// not only how much there is.
import { computed, onMounted, ref } from 'vue'
import { entityProblem, sessionEnded, useLive, type ChartSeries } from '@weft/ui'
import { api, ApiError, type OrderInput, type Stats } from '../.weft-types/api.ts'

const stats = ref<Stats | null>(null)
const problem = ref('')
const adding = ref(false)

// One read at a time: a change that comes during a read asks for one more.
let reading = false
let again = false
async function load() {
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

onMounted(load)
useLive('orders', () => void load(), { onReset: () => void load() })

const money = (v: number) => v.toLocaleString(undefined, { style: 'currency', currency: 'USD', maximumFractionDigits: 0 })
const title = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

/** The last seven days, and how each figure moved against the seven before: a percentage, or nothing where there was nothing to compare with. */
const week = computed(() => {
  const days = stats.value?.by_day ?? []
  const sum = (from: number, to: number, of: 'revenue' | 'orders') => days.slice(from, to).reduce((n, d) => n + d[of], 0)
  const moved = (now: number, before: number) => (before === 0 ? undefined : Math.round(((now - before) / before) * 100))
  const each = (revenue: number, orders: number) => (orders === 0 ? 0 : revenue / orders)
  const revenue = sum(7, 14, 'revenue')
  const orders = sum(7, 14, 'orders')
  const revenueBefore = sum(0, 7, 'revenue')
  const ordersBefore = sum(0, 7, 'orders')
  return {
    revenue,
    orders,
    average: each(revenue, orders),
    revenueMoved: moved(revenue, revenueBefore),
    ordersMoved: moved(orders, ordersBefore),
    averageMoved: moved(each(revenue, orders), each(revenueBefore, ordersBefore)),
  }
})
const byDay = computed<ChartSeries[]>(() => [
  { name: 'Revenue', points: (stats.value?.by_day ?? []).map((d) => ({ x: new Date(`${d.day}T00:00:00Z`), y: d.revenue })) },
])
const states = computed(() => (stats.value?.by_status ?? []).map((s) => ({ ...s, label: title(s.status) })))
const statesSaid = computed(() => states.value.map((s) => `${s.orders} ${s.label.toLowerCase()}`).join(', '))

// Eight customers, when there are none, and twenty-eight orders of theirs
// over the last fortnight, more of them lately, so a new app has something
// to draw: the oldest shipped, the newest still to be paid. The customers
// come first, since an order belongs to one.
async function addSamples() {
  adding.value = true
  // Each with whom to write to there, at a name no one can register.
  const samples = [
    ['Northline Cycles', 'mara@northlinecycles.example'],
    ['Brightside Books', 'theo@brightsidebooks.example'],
    ['Harbor & Co', 'ines@harborco.example'],
    ['Juniper Tea', 'sol@junipertea.example'],
    ['Atlas Print', 'ruth@atlasprint.example'],
    ['Lumen Studio', 'kai@lumenstudio.example'],
    ['Fern & Field', 'nora@fernfield.example'],
    ['Kiln Street', 'omar@kilnstreet.example'],
  ] as const
  const perDay = [1, 1, 2, 1, 2, 2, 3, 2, 2, 3, 2, 3, 3, 1]
  try {
    const { items: customers } = await api.customers.list({ sort: 'name', per_page: samples.length })
    if (customers.length === 0) {
      for (const [name, email] of samples) customers.push(await api.customers.create({ name, email }))
    }
    let n = 0
    for (const [i, count] of perDay.entries()) {
      const ago = perDay.length - 1 - i
      const day = new Date(Date.now() - ago * 86_400_000).toISOString().slice(0, 10)
      for (let k = 0; k < count; k++, n++) {
        const status: OrderInput['status'] = ago > 4 ? 'shipped' : ago > 1 || k === 0 ? 'paid' : 'pending'
        await api.orders.create({ customer_id: customers[n % customers.length]!.id, total: 38 + ((n * 67) % 380), status, placed: `${day}T00:00:00Z` })
      }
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
  <Stack :gap="4">
    <Alert v-if="problem" tone="danger" :title="problem" />
    <Grid :cols="{ narrow: 1, regular: 3, wide: 3 }">
      <StatCard label="Revenue, 7 days" :value="stats ? money(week.revenue) : undefined" :delta="week.revenueMoved" description="vs the 7 before" :loading="!stats" />
      <StatCard label="Orders, 7 days" :value="stats ? week.orders : undefined" :delta="week.ordersMoved" description="vs the 7 before" :loading="!stats" />
      <StatCard label="Average order" :value="stats ? money(week.average) : undefined" :delta="week.averageMoved" description="vs the 7 before" :loading="!stats" />
    </Grid>
    <EmptyState v-if="stats && stats.orders === 0" title="No orders yet" description="Make a customer, then an order of theirs, or add a few of each to see the dashboard at work.">
      <template #actions><Button label="Add sample orders" perm="orders:create" :loading="adding" @click="addSamples" /></template>
    </EmptyState>
    <div v-else-if="stats" class="dash-pair">
      <Card>
        <template #header>Revenue by day</template>
        <AreaChart :series="byDay" label="Revenue by day, the last 14 days" :y-format="money" />
      </Card>
      <Card>
        <template #header>Orders by state</template>
        <div class="dash-states">
          <p class="dash-states__all"><b>{{ stats.orders.toLocaleString() }}</b> <span class="dash-meta">in all, {{ money(stats.revenue) }}</span></p>
          <div class="dash-states__bar" role="img" :aria-label="statesSaid">
            <i v-for="state in states" :key="state.status" :data-state="state.status" :style="{ flexGrow: state.orders }" />
          </div>
          <dl>
            <div v-for="state in states" :key="state.status">
              <dt class="dash-state" :data-state="state.status"><i />{{ state.label }}</dt>
              <dd>{{ state.orders.toLocaleString() }}</dd>
              <dd class="dash-meta">{{ money(state.revenue) }}</dd>
            </div>
          </dl>
        </div>
      </Card>
    </div>
  </Stack>
</template>
