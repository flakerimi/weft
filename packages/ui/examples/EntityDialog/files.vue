<script setup vapor lang="ts">
import { ref } from 'vue'
import { Button, EntityDialog, useFileFields, type EntitySchema } from '@weft/ui'

useFileFields()

const open = ref(false)
const schema: EntitySchema = {
  name: { kind: 'string', required: true },
  cover: { kind: 'object', format: 'image', accept: 'image/png,image/jpeg', max: 5_242_880, nullable: true },
}
const create = async (b: { name: string }) => ({ id: 1, ...b })
</script>

<template>
  <Button label="New product" icon="plus" @click="open = true" />
  <EntityDialog v-model:open="open" name="product" :schema="schema" :create="create" />
</template>
