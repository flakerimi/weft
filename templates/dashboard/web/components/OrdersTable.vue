<script setup vapor lang="ts">
// The orders from the server, sorted, filtered and paged there, through
// DataTable, which makes, changes and deletes them in its dialog with the
// rules the server has. An order belongs to a customer: the table shows the
// customer's name, which the server sends with each order, and the dialog
// picks one of the customers. Given a `customer`, it lists that customer's
// orders only, and a new order is theirs. weft scaffold wrote the first of
// it; it is yours to change.
import { computed, onMounted, ref } from 'vue'
import { requireSession, sessionEnded, useDateFields, wireTimeText, type DataTableFilter, type DataTableLabels, type EntityFieldConfig, type TableColumn } from '@weft/ui'
import { api, ApiError, schema, type Order } from '../.weft-types/api.ts'

const props = defineProps<{
  /** A customer's id: only their orders are listed, and a new order starts as theirs. */
  customer?: number
}>()

// The session can end while the list is open (signed out in another tab):
// the next page, sort or filter is a 401, so the session is asked again
// and the visitor sent to sign in and back.
function listFailed(e: unknown) {
  if (e instanceof ApiError && e.status === 401) void sessionEnded()
}

// The customers an order may belong to, by name, from GET /api/customers/all.
const customers = ref<{ label: string; value: number }[]>([])
onMounted(async () => {
  // Asked only once the visitor is known to read the orders.
  if (!(await requireSession({ perm: 'orders:read' }))) return
  try {
    customers.value = (await api.customers.all()).map((c) => ({ label: c.name, value: c.id }))
  } catch (e) {
    listFailed(e)
  }
})

// The dialog's date and time controls: a DatePicker, and an InputTime beside it.
useDateFields()

// A total is money, said as the cards over the table say it.
const money = (v: unknown) => (v == null ? '' : (v as number).toLocaleString(undefined, { style: 'currency', currency: 'USD', maximumFractionDigits: 0 }))
// A status, said with a capital.
const said = (status: string) => status.charAt(0).toUpperCase() + status.slice(1)

const columns = computed<TableColumn<Order>[]>(() => [
  { key: 'id', label: 'Order', sortable: true, rowHeader: true },
  // On a customer's own page every order is theirs, so the column goes.
  ...(props.customer ? [] : [{ key: 'customer_id', label: 'Customer', sortable: true } satisfies TableColumn<Order>]),
  { key: 'total', label: 'Total', sortable: true, align: 'end', format: money },
  { key: 'status', label: 'Status', sortable: true },
  { key: 'placed', label: 'Placed', sortable: true, format: (v) => wireTimeText(v, 'date') },
])
const filterDefs: DataTableFilter[] = [
  { key: 'status', label: 'Status', items: [{ label: 'Pending', value: 'pending' }, { label: 'Paid', value: 'paid' }, { label: 'Shipped', value: 'shipped' }] },
]
const fields = computed<EntityFieldConfig[]>(() => [
  {
    name: 'customer_id',
    label: 'Customer',
    control: 'select',
    items: customers.value,
    placeholder: 'Choose a customer',
    description: customers.value.length ? undefined : 'There are no customers yet: make one on the Customers page first.',
    hidden: props.customer !== undefined,
  },
  { name: 'total', label: 'Total' },
  { name: 'status', label: 'Status' },
  { name: 'placed', label: 'Placed' },
])
// An order has a number, not a name: where the table speaks of one, it says
// "order 29" ("Edit order 29", "Delete order 29?"), not the number alone.
const labels: Partial<DataTableLabels> = {
  editTitle: (name, number) => `Edit ${name} ${number ?? ''}`.trim(),
  editRowAction: (number) => `Edit order ${number}`,
  deleteRowAction: (number) => `Delete order ${number}`,
  deleteTitle: (number) => `Delete order ${number}?`,
}
// A customer's page: their orders, and a new one theirs.
const only = props.customer === undefined ? undefined : { customer_id: String(props.customer) }
const start = props.customer === undefined ? undefined : { customer_id: props.customer }
</script>

<template>
  <Guard perm="orders:read">
    <DataTable
      :resource="api.orders"
      :schema="schema.OrderInput"
      :columns="columns"
      perm="orders"
      live="orders"
      :searchable="false"
      :filter-defs="filterDefs"
      :default-filters="only"
      :defaults="start"
      default-sort="-placed"
      :fields="fields"
      name="order"
      label-key="id"
      :labels="labels"
      caption="Orders"
      empty-title="No orders"
      empty-description="Make one with New order, or change the filter."
      @error="listFailed"
    >
      <template #id-cell="{ row }">
        <Link class="dash-name" :to="`/orders/${row.id}`">{{ row.id }}</Link>
      </template>
      <template #customer_id-cell="{ row }">
        <Link v-if="row.customer" class="dash-name" :to="`/customers/${row.customer.id}`">{{ row.customer.name }}</Link>
      </template>
      <template #status-cell="{ row }">
        <span v-if="row.status" class="dash-state" :data-state="row.status"><i />{{ said(row.status) }}</span>
      </template>
    </DataTable>
    <template #loading><Skeleton height="12rem" /></template>
  </Guard>
</template>
