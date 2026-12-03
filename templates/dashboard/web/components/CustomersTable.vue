<script setup vapor lang="ts">
// The customers from the server, searched, sorted and paged there, through
// DataTable, which makes, changes and deletes them in its dialog with the
// rules the server has. A customer's name leads to their page, where their
// orders are. One who still has orders cannot be deleted: the server says
// so, and the table shows what it says. weft scaffold wrote it; it is yours
// to change.
import { sessionEnded, type EntityFieldConfig, type TableColumn } from '@weft/ui'
import { api, ApiError, schema, type Customer } from '../.weft-types/api.ts'

// The session can end while the list is open (signed out in another tab):
// the next page, sort or search is a 401, so the session is asked again
// and the visitor sent to sign in and back.
function listFailed(e: unknown) {
  if (e instanceof ApiError && e.status === 401) void sessionEnded()
}

const columns: TableColumn<Customer>[] = [
  { key: 'name', label: 'Name', sortable: true, rowHeader: true },
  { key: 'email', label: 'Email', sortable: true },
]
const fields: EntityFieldConfig[] = [
  { name: 'name', label: 'Name' },
  { name: 'email', label: 'Email' },
]
</script>

<template>
  <Guard perm="customers:read">
    <DataTable
      :resource="api.customers"
      :schema="schema.CustomerInput"
      :columns="columns"
      perm="customers"
      live="customers"
      default-sort="name"
      :fields="fields"
      name="customer"
      caption="Customers"
      empty-title="No customers"
      empty-description="Make one with New customer, or change the search."
      @error="listFailed"
    >
      <template #name-cell="{ row }">
        <Link class="dash-name" :to="`/customers/${row.id}`">{{ row.name }}</Link>
      </template>
      <template #email-cell="{ row }">
        <span class="dash-meta">{{ row.email }}</span>
      </template>
    </DataTable>
    <template #loading><Skeleton height="12rem" /></template>
  </Guard>
</template>
