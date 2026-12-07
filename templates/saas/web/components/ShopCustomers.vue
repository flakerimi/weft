<script setup vapor lang="ts">
import { type TableColumn } from '@weft/ui'
import { api, schema, type Customer } from '../.weft-types/api.ts'
const columns: TableColumn<Customer>[] = [{ key: 'name', label: 'Customer', rowHeader: true, sortable: true }]
</script>
<template>
  <DataTable :fetch="api.workspace.customers" :create="api.workspace.createCustomer"
    :schema="schema.CustomerDetails" :columns="columns" default-sort="name" name="customer" label-key="name"
    caption="Customers" empty-title="No customers yet" empty-description="Add a customer to take their first order." />
</template>
