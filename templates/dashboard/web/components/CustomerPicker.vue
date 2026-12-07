<script setup vapor lang="ts">
// The order dialog mounts this field each time it opens. Ask for the choices
// then, so customers just added on the dashboard or in another tab appear.
import { onMounted, ref } from 'vue'
import { entityProblem, sessionEnded } from '@weft/ui'
import { api, ApiError, type Ref as CustomerRef } from '../.weft-types/api.ts'

const props = defineProps<{ current?: CustomerRef | null }>()
const customer = defineModel<number | null>()
const items = ref<{ label: string; value: number }[]>([])
const more = ref(false)
const selected = ref(props.current ? { label: props.current.name, value: props.current.id } : null)

async function choices(q: string) {
  const page = await api.customers.list({ q, sort: 'name', per_page: 50 })
  return { items: page.items.map((c) => ({ label: c.name, value: c.id })), total: page.total }
}

async function search(q: string) {
  return (await choices(q)).items
}
const loading = ref(true)
const problem = ref('')

onMounted(async () => {
  try {
    const page = await choices('')
    items.value = page.items
    more.value = page.total > page.items.length
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) void sessionEnded()
    else problem.value = entityProblem(e, new Set()).message
  } finally {
    loading.value = false
  }
})

function choose(value: unknown) {
  if (typeof value === 'number') customer.value = value
  else if (value && typeof value === 'object' && 'value' in value && typeof value.value === 'number' && 'label' in value && typeof value.label === 'string') {
    selected.value = { label: value.label, value: value.value }
    customer.value = value.value
  }
}
</script>

<template>
  <Combobox v-if="more" :model-value="selected" by="value" trigger="button" :load="search" placeholder="Choose a customer" search-placeholder="Search customers" @update:model-value="choose" />
  <Select v-else :model-value="customer" :items="items" :loading="loading" :disabled="loading || !items.length" placeholder="Choose a customer" @update:model-value="choose" />
  <Alert v-if="problem" role="alert" tone="danger" :title="problem" />
  <p v-else-if="!loading && !items.length" role="status">There are no customers yet. Make one on the Customers page first.</p>
</template>
