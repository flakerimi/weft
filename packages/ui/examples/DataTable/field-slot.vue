<script setup vapor lang="ts">
import { DataTable, Select, useDateFields, type EntityFieldConfig, type EntitySchema, type TableColumn } from '@weft/ui'

interface Item {
  id: number
  name: string
  ends_at: string | null
  tag_ids: number[]
}

type ItemInput = Omit<Item, 'id'>

// The DatePicker and InputTime for the dialog's datetime.
useDateFields()

const schema: EntitySchema = {
  name: { kind: 'string', required: true },
  ends_at: { kind: 'string', format: 'datetime', nullable: true },
  tag_ids: { kind: 'list' },
}

// A list has no control of its own: the #tag_ids-field slot gives it one.
const fields: EntityFieldConfig[] = [{ name: 'name' }, { name: 'ends_at', label: 'Ends' }, { name: 'tag_ids', label: 'Tags' }]

const tags = [
  { label: 'Lighting', value: 1 },
  { label: 'Kitchen', value: 2 },
]

const columns: TableColumn<Item>[] = [
  { key: 'name', label: 'Name', sortable: true, rowHeader: true },
  { key: 'tag_ids', label: 'Tags', format: (v) => (v as number[]).map((id) => tags.find((t) => t.value === id)?.label).join(', ') },
]

let items: Item[] = [{ id: 1, name: 'Kettle', ends_at: null, tag_ids: [2] }]

const resource = {
  list: async () => ({ items, total: items.length }),
  create: async (b: ItemInput) => ((items = [...items, { id: items.length + 1, ...b }]), items.at(-1)!),
  update: async (id: number, b: Partial<ItemInput>) => ((items = items.map((r) => (r.id === id ? { ...r, ...b } : r))), items.find((r) => r.id === id)!),
  remove: async (id: number) => (items = items.filter((r) => r.id !== id)),
}
</script>

<template>
  <DataTable :resource="resource" :schema="schema" :fields="fields" :columns="columns" name="product" caption="Products">
    <template #tag_ids-field="{ state }">
      <Select v-model="state.tag_ids" :items="tags" multiple placeholder="Tags" />
    </template>
  </DataTable>
</template>
