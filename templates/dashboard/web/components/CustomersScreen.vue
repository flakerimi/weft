<script setup vapor lang="ts">
// The screen of /customers, and its one island: the frame, and the
// customers' table inside it.
import AppFrame from './AppFrame.vue'
import CustomersTable from './CustomersTable.vue'
</script>

<template>
  <AppFrame current="/customers">
    <Page title="Customers" description="Whom the orders belong to.">
      <Section>
        <CustomersTable />
      </Section>
    </Page>
  </AppFrame>
</template>
