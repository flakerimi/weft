<script setup vapor lang="ts">
// The screen of /customers/<id>, and its one island: the frame, the
// customer the address names (the name for a title, the address in small
// print under it), and the orders that belong to them, in the same table
// the orders' page draws, held to this customer. It reads the id from the
// address in the browser: the page is built once, for every customer.
import { onMounted, ref } from 'vue'
import { entityProblem, requireSession, sessionEnded, useParams } from '@weft/ui'
import { api, ApiError, type Customer } from '../.weft-types/api.ts'
import AppFrame from './AppFrame.vue'
import OrdersTable from './OrdersTable.vue'

const customer = ref<Customer | null>(null)
const missing = ref(false)
const problem = ref('')

// Only an id as the server writes one: digits with no leading zero.
function idOf(raw: string | undefined): number | null {
  if (!raw || !/^[1-9][0-9]*$/.test(raw)) return null
  const id = Number(raw)
  return Number.isSafeInteger(id) ? id : null
}

onMounted(async () => {
  try {
    if (!(await requireSession({ perm: 'customers:read' }))) return
    const id = idOf(useParams('/customers/:id').id)
    if (id === null) missing.value = true
    else customer.value = await api.customers.show(id)
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) missing.value = true
    else if (e instanceof ApiError && e.status === 401) void sessionEnded()
    // Said as the components say it: no answer, a non-Warp answer, or a bug.
    else problem.value = entityProblem(e, new Set()).message
  }
})
</script>

<template>
  <AppFrame current="/customers">
    <Page>
      <template #header>
        <h1 class="weft-page__title">{{ customer ? customer.name : 'Customer' }}</h1>
        <p v-if="customer?.email" class="weft-page__description dash-meta">{{ customer.email }}</p>
      </template>
      <template #actions><Button to="/customers" label="All customers" variant="outline" tone="neutral" size="sm" /></template>
      <Guard perm="customers:read">
        <EmptyState v-if="missing" title="No customer has that id." />
        <Alert v-else-if="problem" tone="danger" :title="problem" />
        <Section v-else-if="customer" title="Their orders">
          <OrdersTable :customer="customer.id" />
        </Section>
        <Skeleton v-else height="12rem" />
        <template #loading><Skeleton height="12rem" /></template>
      </Guard>
    </Page>
  </AppFrame>
</template>
