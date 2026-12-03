<script setup vapor lang="ts">
// The screen of /orders, and its one island: the frame, and the orders'
// table inside it.
import AppFrame from './AppFrame.vue'
import OrdersTable from './OrdersTable.vue'
</script>

<template>
  <AppFrame current="/orders">
    <Page title="Orders">
      <Section>
        <OrdersTable />
      </Section>
    </Page>
  </AppFrame>
</template>
