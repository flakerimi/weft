<script lang="ts">
// The customers are made after the build, so this page is built once, as a
// shell, and served for every /customers/<id>; its island reads the id.
export const runtime = true
</script>

<script setup vapor lang="ts">
// One customer, and their orders. The page is its screen, one island: the
// frame and what is inside it hydrate together.
import { useHead } from '@weft/ui'
import CustomerScreen from '../../components/CustomerScreen.vue'

// The id in the address is the page's prop. The screen reads it from the
// address, in the browser: the build draws this page once, for every id.
defineProps<{ id: string }>()

useHead({ title: 'Customer', description: 'One customer, and the orders that belong to them.' })
</script>

<template>
  <Island when="load" :component="CustomerScreen" />
</template>
