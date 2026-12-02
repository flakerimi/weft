<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import AppFrame from '../../components/AppFrame.vue'
import OrdersTable from '../../components/OrdersTable.vue'

useHead({ title: 'Orders', description: 'The orders the app keeps.' })
</script>

<template>
  <AppFrame current="/orders">
    <Page title="Orders">
      <Section>
        <Island when="load" :component="OrdersTable" />
      </Section>
    </Page>
  </AppFrame>
</template>
