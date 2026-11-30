<script setup vapor lang="ts">
import { DataTable, Select } from '@weft/ui'

const resource = {
  list: async () => ({ items: [], total: 0 }),
  create: async (b: { tag_ids: number[] }) => ({ id: 1, ...b }),
}
</script>

<template>
  <DataTable :resource="resource" :schema="{ tag_ids: { kind: 'list' } }" :fields="[{ name: 'tag_ids', label: 'Tags' }]" :columns="[]" :per-page="5" :searchable="false">
    <template #tag_ids-field="{ state }">
      <Select v-model="state.tag_ids" :items="[{ label: 'Red', value: 1 }]" multiple />
    </template>
  </DataTable>
</template>
