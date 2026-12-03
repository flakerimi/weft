<script setup vapor lang="ts">
// The orders. The page is its screen, one island: the frame's sidebar toggle
// and its menu on a narrow screen run in the browser, and an island takes
// no slot, so the frame and what is inside it hydrate together.
import { useHead } from '@weft/ui'
import OrdersScreen from '../../components/OrdersScreen.vue'

useHead({ title: 'Orders', description: 'The orders the app keeps.' })
</script>

<template>
  <Island when="load" :component="OrdersScreen" />
</template>
