<script setup vapor lang="ts">
// The front page's screen, and its one island: the frame, and inside it
// what the orders add up to, over the orders themselves. Guard shows them to
// someone signed in who may read orders, and sends anyone else to sign in:
// nothing is read, and no live stream opened, before that is known.
import AppFrame from './AppFrame.vue'
import OrdersOverview from './OrdersOverview.vue'
import OrdersTable from './OrdersTable.vue'
</script>

<template>
  <AppFrame current="/">
    <Page title="Dashboard" description="What the orders add up to, as they change.">
      <Guard perm="orders:read">
        <Section>
          <OrdersOverview />
        </Section>
        <Section title="Orders">
          <OrdersTable />
        </Section>
        <template #loading><Skeleton height="24rem" /></template>
      </Guard>
    </Page>
  </AppFrame>
</template>
