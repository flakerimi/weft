<script setup vapor lang="ts">
// The front page's screen, and its one island: the frame, and inside it
// what the orders add up to, over the orders themselves. Guard shows them to
// someone signed in who may read orders, and sends anyone else to sign in:
// nothing is read, and no live stream opened, before that is known.
import { onMounted, ref } from 'vue'
import AppFrame from './AppFrame.vue'
import OrdersOverview from './OrdersOverview.vue'
import OrdersTable from './OrdersTable.vue'

// The days the figures are for, as GET /api/orders/stats counts them (UTC).
// Written once the page is in the browser: the server drew this page when
// the app was built, and would name that fortnight.
const days = ref('')
onMounted(() => {
  const day = (ago: number) => new Date(Date.now() - ago * 86_400_000).toLocaleDateString(undefined, { day: 'numeric', month: 'short', timeZone: 'UTC' })
  days.value = `${day(13)} to ${day(0)}`
})
</script>

<template>
  <AppFrame current="/">
    <Page>
      <template #header>
        <h1 class="weft-page__title dash-title">The last 14 days <span v-if="days">{{ days }}</span></h1>
      </template>
      <template #actions><Button to="/orders" label="All orders" variant="outline" tone="neutral" size="sm" /></template>
      <Guard perm="orders:read">
        <Section>
          <OrdersOverview />
        </Section>
        <Section title="Newest orders">
          <OrdersTable />
        </Section>
        <template #loading><Skeleton height="24rem" /></template>
      </Guard>
    </Page>
  </AppFrame>
</template>
