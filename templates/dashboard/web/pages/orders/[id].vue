<script lang="ts">
// The orders are made after the build, so this page is built once, as a
// shell, and served for every /orders/<id>; its island reads the id.
export const runtime = true
</script>

<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import AppFrame from '../../components/AppFrame.vue'
import OrderView from '../../components/OrderView.vue'

useHead({ title: 'Order', description: 'One order the app keeps.' })
</script>

<template>
  <AppFrame current="/orders">
    <Page title="Order">
      <Section>
        <Island when="load" :component="OrderView" />
      </Section>
    </Page>
  </AppFrame>
</template>
