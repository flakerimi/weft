<script setup vapor lang="ts">
// An island on /orders: the orders from the server, searched, sorted,
// filtered and paged there, through DataTable, which makes, changes and
// deletes them in its dialog with the rules the server has. weft scaffold
// wrote it; it is yours to change.
import { sessionEnded, useDateFields, wireTimeText, type DataTableFilter, type EntityFieldConfig, type TableColumn } from '@weft/ui'
import { api, ApiError, schema, type Order } from '../.weft-types/api.ts'

// The session can end while the list is open (signed out in another tab):
// the next page, sort or search is a 401, so the session is asked again
// and the visitor sent to sign in and back.
function listFailed(e: unknown) {
  if (e instanceof ApiError && e.status === 401) void sessionEnded()
}

// The dialog's date and time controls: a DatePicker, and an InputTime beside it.
useDateFields()

// A total is money, said as the cards over the table say it.
const money = (v: unknown) => (v == null ? '' : (v as number).toLocaleString(undefined, { style: 'currency', currency: 'USD', maximumFractionDigits: 0 }))
// What a status looks like: waiting, done, on its way.
const tones = { pending: 'warning', paid: 'success', shipped: 'primary' } as const

const columns: TableColumn<Order>[] = [
  { key: 'customer', label: 'Customer', sortable: true, rowHeader: true },
  { key: 'total', label: 'Total', sortable: true, align: 'end', format: money },
  { key: 'status', label: 'Status', sortable: true },
  { key: 'placed', label: 'Placed', sortable: true, format: (v) => wireTimeText(v, 'date') },
]
const filterDefs: DataTableFilter[] = [
  { key: 'status', label: 'Status', items: [{ label: 'Pending', value: 'pending' }, { label: 'Paid', value: 'paid' }, { label: 'Shipped', value: 'shipped' }] },
]
const fields: EntityFieldConfig[] = [
  { name: 'customer', label: 'Customer' },
  { name: 'total', label: 'Total' },
  { name: 'status', label: 'Status' },
  { name: 'placed', label: 'Placed' },
]
</script>

<template>
  <Guard perm="orders:read">
    <DataTable
      :resource="api.orders"
      :schema="schema.OrderInput"
      :columns="columns"
      perm="orders"
      live="orders"
      :filter-defs="filterDefs"
      :fields="fields"
      name="order"
      label-key="customer"
      caption="Orders"
      empty-title="No orders"
      empty-description="Make one with New order, or change the search."
      @error="listFailed"
    >
      <template #customer-cell="{ row }">
        <Link :to="`/orders/${row.id}`">{{ row.customer }}</Link>
      </template>
      <template #status-cell="{ row }">
        <Badge v-if="row.status" :label="row.status" variant="soft" :tone="tones[row.status as keyof typeof tones] ?? 'neutral'" />
      </template>
    </DataTable>
    <template #loading><Skeleton height="12rem" /></template>
  </Guard>
</template>
