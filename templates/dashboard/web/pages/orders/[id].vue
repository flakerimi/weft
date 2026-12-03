<script lang="ts">
// The orders are made after the build, so this page is built once, as a
// shell, and served for every /orders/<id>; its island reads the id.
export const runtime = true
</script>

<script setup vapor lang="ts">
// One order. The page is its screen, one island: the frame and what is
// inside it hydrate together.
import { useHead } from '@weft/ui'
import OrderScreen from '../../components/OrderScreen.vue'

// The id in the address is the page's prop. OrderView reads it from the
// address, in the browser: the build draws this page once, for every id.
defineProps<{ id: string }>()

useHead({ title: 'Order', description: 'One order the app keeps.' })
</script>

<template>
  <Island when="load" :component="OrderScreen" />
</template>
