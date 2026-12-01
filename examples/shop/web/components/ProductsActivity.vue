<script setup vapor lang="ts">
// An island on /products: the changes to the products since the page
// opened, drawn as they happen. The Guard shows the chart only to an account
// with products:read, once the session is known, so ActivityLine, which
// listens to the server, starts only then.
import ActivityLine from './ActivityLine.vue'
</script>

<template>
  <Guard perm="products:read">
    <ActivityLine />
  </Guard>
</template>
