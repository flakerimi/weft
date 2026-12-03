<script setup vapor lang="ts">
// On the run-time page /orders/[id], under the title its screen gives it:
// reads the id from the address, asks api.orders.show, and shows the order,
// or that there is none with that id. The order's customer comes with it, by
// name, and leads to the customer's page. weft scaffold wrote the first of
// it; it is yours to change.
import { onMounted, ref } from 'vue'
import { entityProblem, requireSession, sessionEnded, useParams, wireTimeText } from '@weft/ui'
import { api, ApiError, type Order } from '../.weft-types/api.ts'

const record = ref<Order | null>(null)
const missing = ref(false)
const problem = ref('')
const loading = ref(true)

// Only an id as the server writes one: digits with no leading zero, so
// /orders/0x2a is not record 42.
function idOf(raw: string | undefined): number | null {
  if (!raw || !/^[1-9][0-9]*$/.test(raw)) return null
  const id = Number(raw)
  return Number.isSafeInteger(id) ? id : null
}

onMounted(async () => {
  try {
    if (!(await requireSession({ perm: 'orders:read' }))) return
    const id = idOf(useParams('/orders/:id').id)
    if (id === null) missing.value = true
    else record.value = await api.orders.show(id)
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) missing.value = true
    else if (e instanceof ApiError && e.status === 401) void sessionEnded()
    // Said as the components say it: no answer, a non-Warp answer, or a bug.
    else problem.value = entityProblem(e, new Set()).message
  } finally {
    loading.value = false
  }
})

const money = (v: number | null | undefined) => (v == null ? '' : v.toLocaleString(undefined, { style: 'currency', currency: 'USD' }))
const said = (status: string) => status.charAt(0).toUpperCase() + status.slice(1)
const moment = (v: string | null | undefined) => (v == null ? '' : new Date(v).toLocaleString())
</script>

<template>
  <Guard perm="orders:read">
    <Skeleton v-if="loading" height="12rem" />
    <EmptyState v-else-if="missing" title="No order has that id." />
    <Alert v-else-if="problem" tone="danger" :title="problem" />
    <Card v-else-if="record">
      <dl class="dash-facts">
        <div>
          <dt>Customer</dt>
          <dd>
            <Link v-if="record.customer" class="dash-name" :to="`/customers/${record.customer.id}`">{{ record.customer.name }}</Link>
          </dd>
        </div>
        <div>
          <dt>Total</dt>
          <dd>{{ money(record.total) }}</dd>
        </div>
        <div>
          <dt>Status</dt>
          <dd>
            <span class="dash-state" :data-state="record.status"><i />{{ said(record.status) }}</span>
          </dd>
        </div>
        <div>
          <dt>Placed</dt>
          <dd>{{ wireTimeText(record.placed, 'date') }}</dd>
        </div>
      </dl>
      <template #footer>
        <span class="dash-meta">Made {{ moment(record.created_at) }}, changed {{ moment(record.updated_at) }}</span>
      </template>
    </Card>
    <template #loading><Skeleton height="12rem" /></template>
  </Guard>
</template>
