<script setup vapor lang="ts">
// An island on the run-time page /orders/[id]: reads the id from the address,
// asks api.orders.show, and shows the order, or that there is none with that
// id. weft scaffold wrote it; it is yours to change.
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

const shown = (v: unknown) => (v == null ? '' : String(v))
const number = (v: number | null | undefined) => (v == null ? '' : v.toLocaleString())
const moment = (v: string | null | undefined) => (v == null ? '' : new Date(v).toLocaleString())
</script>

<template>
  <Guard perm="orders:read">
    <Stack :gap="4">
      <Skeleton v-if="loading" height="8rem" />
      <EmptyState v-else-if="missing" title="No order has that id." />
      <Alert v-else-if="problem" tone="danger" :title="problem" />
      <Card v-else-if="record">
        <template #header>{{ record.customer }}</template>
        <Stack :gap="2">
          <span>Customer: {{ shown(record.customer) }}</span>
          <span>Total: {{ number(record.total) }}</span>
          <span>Status: {{ shown(record.status) }}</span>
          <span>Placed: {{ wireTimeText(record.placed, 'date') }}</span>
          <span>Made {{ moment(record.created_at) }}, changed {{ moment(record.updated_at) }}</span>
        </Stack>
      </Card>
      <Link to="/orders">Back to the orders</Link>
    </Stack>
    <template #loading><Skeleton height="8rem" /></template>
  </Guard>
</template>
