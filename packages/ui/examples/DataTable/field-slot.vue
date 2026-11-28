<script setup vapor lang="ts">
import { DataTable, Select } from '@weft/ui'

const list = async () => ({ items: [], total: 0 })
const create = async (b: { tag_ids: number[] }) => ({ id: 1, ...b })
</script>

<template>
  <!-- A list is drawn only through its #<key>-field slot. -->
  <DataTable :fetch="list" :create="create" :schema="{ tag_ids: { kind: 'list' } }" :fields="[{ name: 'tag_ids', label: 'Tags' }]" :columns="[]">
    <template #tag_ids-field="{ state }">
      <Select v-model="state.tag_ids" :items="[{ label: 'Lighting', value: 1 }]" multiple />
    </template>
  </DataTable>
</template>
