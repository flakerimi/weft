<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import AppFrame from '../components/AppFrame.vue'
import OrdersOverview from '../components/OrdersOverview.vue'
import OrdersTable from '../components/OrdersTable.vue'

useHead({ title: 'Dashboard', description: 'What the orders add up to, and the orders themselves.' })
</script>

<template>
  <AppFrame current="/">
    <Page title="Dashboard" description="What the orders add up to, as they change.">
      <Section>
        <Island when="load" :component="OrdersOverview" />
      </Section>
      <Section title="Orders">
        <Island when="load" :component="OrdersTable" />
      </Section>
    </Page>
  </AppFrame>
</template>
