<script setup vapor lang="ts">
import { Island } from '@weft/ui'
import Live from '../components/Live.vue'
</script>

<template>
  <main><Island when="load" :component="Live" /></main>
</template>
