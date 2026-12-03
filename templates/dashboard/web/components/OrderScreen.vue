<script setup vapor lang="ts">
// The screen of /orders/<id>, and its one island: the frame, and one order
// inside it, which OrderView reads by the id in the address.
import AppFrame from './AppFrame.vue'
import OrderView from './OrderView.vue'
</script>

<template>
  <AppFrame current="/orders">
    <Page title="Order">
      <Section>
        <OrderView />
      </Section>
    </Page>
  </AppFrame>
</template>
