<script setup vapor lang="ts">
// The screen of /orders/<id>, and its one island: the frame, the order's
// number for a title, and the order inside it, which OrderView reads by the
// id in the address. The number too is read in the browser: the page is
// built once, for every order.
import { onMounted, ref } from 'vue'
import { useParams } from '@weft/ui'
import AppFrame from './AppFrame.vue'
import OrderView from './OrderView.vue'

const number = ref('')
onMounted(() => {
  const id = useParams('/orders/:id').id
  // Only a number as the server writes one is said back.
  if (id && /^[1-9][0-9]*$/.test(id)) number.value = id
})
</script>

<template>
  <AppFrame current="/orders">
    <Page :title="number ? `Order ${number}` : 'Order'">
      <template #actions><Button to="/orders" label="All orders" variant="outline" tone="neutral" size="sm" /></template>
      <Section>
        <OrderView />
      </Section>
    </Page>
  </AppFrame>
</template>
