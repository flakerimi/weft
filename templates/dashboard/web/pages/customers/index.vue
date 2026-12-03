<script setup vapor lang="ts">
// The customers. The page is its screen, one island: the frame's sidebar
// toggle and its menu on a narrow screen run in the browser, and an island
// takes no slot, so the frame and what is inside it hydrate together.
import { useHead } from '@weft/ui'
import CustomersScreen from '../../components/CustomersScreen.vue'

useHead({ title: 'Customers', description: 'Whom the orders belong to.' })
</script>

<template>
  <Island when="load" :component="CustomersScreen" />
</template>
