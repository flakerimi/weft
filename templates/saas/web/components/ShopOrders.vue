<script setup vapor lang="ts">
import { onMounted, ref, useTemplateRef } from 'vue'
import { entityProblem, sessionEnded, type EntityFieldConfig, type TableColumn } from '@weft/ui'
import { api, ApiError, schema, type Order, type Overview, type StatusChange } from '../.weft-types/api.ts'

const overview = ref<Overview>()
const problem = ref('')
const table = useTemplateRef<{ refresh(): Promise<void> }>('orders')
const busy = ref(false)
const money = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD' })
const columns: TableColumn<Order>[] = [
  { key: 'id', label: 'Order', rowHeader: true },
  { key: 'customer_id', label: 'Customer' },
  { key: 'total_cents', label: 'Total', align: 'end', sortable: true, format: (v) => money.format(Number(v) / 100) },
  { key: 'status', label: 'Status' },
]
const fields: EntityFieldConfig[] = [
  { name: 'customer_id', label: 'Customer', control: 'select', items: [] },
  { name: 'total_cents', label: 'Total (USD)' },
  { name: 'status', label: 'Status' },
]
const states = [
  { label: 'Waiting for payment', value: 'waiting' }, { label: 'Paid', value: 'paid' },
  { label: 'Packed', value: 'packed' }, { label: 'Shipped', value: 'shipped' },
]
const next: Record<string, { label: string; status: StatusChange['status'] }> = {
  waiting: { label: 'Mark paid', status: 'paid' },
  paid: { label: 'Mark packed', status: 'packed' },
  packed: { label: 'Mark shipped', status: 'shipped' },
}
function failed(e: unknown) {
  if (e instanceof ApiError && e.status === 401) void sessionEnded()
  else problem.value = entityProblem(e, new Set()).message
}
async function refresh() {
  try {
    overview.value = await api.workspace.overview()
    problem.value = ''
  } catch (e) { failed(e) }
}
onMounted(refresh)
async function customers(q: string) {
  const page = await api.workspace.customers({ q, sort: 'name', per_page: 50 })
  return page.items.map((c) => ({ label: c.name, value: c.id }))
}
async function advance(order: Order) {
  const change = next[order.status]
  if (!change || busy.value) return
  busy.value = true
  try {
    await api.workspace.updateOrder(order.id, { status: change.status })
    await Promise.all([refresh(), table.value?.refresh()])
  } catch (e) { failed(e) } finally { busy.value = false }
}
</script>
<template>
  <Stack :gap="6">
    <Alert v-if="problem" tone="danger" :title="problem" />
    <Grid :cols="{ narrow: 2, regular: 4, wide: 4 }">
      <StatCard label="Orders" :value="overview?.orders" :loading="!overview" />
      <StatCard label="Awaiting payment" :value="overview?.waiting" :loading="!overview" />
      <StatCard label="To pack" :value="overview?.paid" :loading="!overview" />
      <StatCard label="To ship" :value="overview?.packed" :loading="!overview" />
    </Grid>
    <EmptyState v-if="overview?.customers === 0" title="Add your first customer" description="Their orders and fulfilment status will appear here.">
      <template #actions><Button to="/app/customers" label="Add a customer" /></template>
    </EmptyState>
    <Section v-else-if="overview" title="Orders">
      <DataTable ref="orders" :fetch="api.workspace.orders" :create="api.workspace.createOrder"
        :schema="schema.OrderDetails" :columns="columns" :fields="fields" :searchable="false"
        :filter-defs="[{ key: 'status', label: 'Status', items: states }]" default-sort="-id"
        name="order" caption="Orders" empty-title="No orders yet" empty-description="Create an order for one of your customers."
        @saved="refresh" @error="failed">
        <template #customer_id-field="{ state }">
          <Combobox trigger="button" :model-value="state.customer_id" value-key="value" :load="customers"
            placeholder="Choose a customer" search-placeholder="Search customers" @update:model-value="state.customer_id = $event as number" />
        </template>
        <template #total_cents-field="{ state }">
          <InputNumber :model-value="state.total_cents / 100" :min="0" :step="0.01" @update:model-value="state.total_cents = Math.round(($event ?? 0) * 100)" />
        </template>
        <template #customer_id-cell="{ row }">{{ row.customer?.name }}</template>
        <template #status-cell="{ row }">
          <Stack direction="row" align="center" :gap="3" wrap>
            <span>{{ states.find((s) => s.value === row.status)?.label }}</span>
            <Button v-if="next[row.status]" :label="next[row.status]!.label" :disabled="busy" size="sm" variant="outline" @click="advance(row)" />
          </Stack>
        </template>
      </DataTable>
    </Section>
  </Stack>
</template>
